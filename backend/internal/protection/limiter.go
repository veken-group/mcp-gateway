// Package protection implements process-local, atomic admission across multiple scopes.
package protection

import (
	"context"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"sync"
	"time"
)

type Error struct {
	Kind, Message string
	Cause         error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Cause }

type Scope struct {
	Key    string
	Policy model.CallProtectionPolicy
}
type state struct {
	active, queued int
	tokens         float64
	rate           int
	updated        time.Time
}
type waiter struct {
	scopes []Scope
	tool   string
}
type toolKey struct{ scope, name string }
type toolLoad struct{ active, queued int }
type Limiter struct {
	mu      sync.Mutex
	states  map[string]*state
	tools   map[toolKey]*toolLoad
	waiters []*waiter
	changed chan struct{}
	sweeps  uint64
}

func New() *Limiter {
	return &Limiter{states: map[string]*state{}, tools: map[toolKey]*toolLoad{}, changed: make(chan struct{})}
}
func (l *Limiter) signal() { close(l.changed); l.changed = make(chan struct{}) }
func (l *Limiter) prepare(scopes []Scope, now time.Time) {
	l.sweeps++
	// Only evict idle buckets once fully refilled, preserving frequency limits.
	if l.sweeps%128 == 0 {
		for k, s := range l.states {
			if s.active == 0 && s.queued == 0 && now.Sub(s.updated) > time.Minute {
				delete(l.states, k)
			}
		}
	}
	for _, scope := range scopes {
		s := l.states[scope.Key]
		if s == nil {
			s = &state{rate: scope.Policy.RequestsPerSecond, tokens: float64(scope.Policy.RequestsPerSecond), updated: now}
			l.states[scope.Key] = s
		}
		elapsed := now.Sub(s.updated).Seconds()
		s.tokens = min(float64(scope.Policy.RequestsPerSecond), s.tokens+elapsed*float64(s.rate))
		if s.rate == 0 && scope.Policy.RequestsPerSecond > 0 {
			s.tokens = float64(scope.Policy.RequestsPerSecond)
		}
		s.rate = scope.Policy.RequestsPerSecond
		s.updated = now
	}
}
func overlap(a, b []Scope) bool {
	for _, x := range a {
		for _, y := range b {
			if x.Key == y.Key {
				return true
			}
		}
	}
	return false
}
func (l *Limiter) ready(scopes []Scope, current *waiter) bool {
	for _, w := range l.waiters {
		if w == current {
			break
		}
		// A virtual queue must not block spare upstream capacity when its own
		// virtual scope is full. Preserve order only among runnable waiters.
		if overlap(w.scopes, scopes) && l.hasCapacity(w.scopes) {
			return false
		}
	}
	return l.hasCapacity(scopes)
}
func (l *Limiter) hasCapacity(scopes []Scope) bool {
	for _, scope := range scopes {
		if l.states[scope.Key].active >= scope.Policy.MaxConcurrent {
			return false
		}
	}
	return true
}
func (l *Limiter) grant(scopes []Scope, tool string) func() {
	l.changeTool(scopes, tool, 1, 0)
	for _, scope := range scopes {
		l.states[scope.Key].active++
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			for _, scope := range scopes {
				l.states[scope.Key].active--
			}
			l.changeTool(scopes, tool, -1, 0)
			l.signal()
		})
	}
}
func (l *Limiter) remove(w *waiter) {
	l.changeTool(w.scopes, w.tool, 0, -1)
	for i, v := range l.waiters {
		if v == w {
			l.waiters = append(l.waiters[:i], l.waiters[i+1:]...)
			break
		}
	}
	for _, scope := range w.scopes {
		l.states[scope.Key].queued--
	}
	l.signal()
}

// Acquire reserves all scopes together. Waiting never holds an execution permit.
// Rate tokens count admitted requests (including ones that subsequently time out in the queue).
func (l *Limiter) Acquire(ctx context.Context, scopes []Scope) (func(), error) {
	return l.AcquireTool(ctx, scopes, "")
}

// Tool names are resolved from the catalog before admission. These counters
// observe existing policies; they do not add a tool-level admission limit.
func (l *Limiter) AcquireTool(ctx context.Context, scopes []Scope, tool string) (func(), error) {
	l.mu.Lock()
	if err := ctx.Err(); err != nil {
		l.mu.Unlock()
		return nil, err
	}
	l.prepare(scopes, time.Now())
	for _, scope := range scopes {
		if scope.Policy.RequestsPerSecond > 0 && l.states[scope.Key].tokens < 1 {
			l.mu.Unlock()
			return nil, &Error{Kind: "rate_limited", Message: "请求过于频繁，请稍后再试"}
		}
	}
	ready := l.ready(scopes, nil)
	wait := time.Duration(1<<63 - 1)
	if !ready {
		for _, scope := range scopes {
			p := scope.Policy
			if l.states[scope.Key].queued >= p.MaxQueued || p.QueueTimeoutMs == 0 {
				l.mu.Unlock()
				return nil, &Error{Kind: "queue_full", Message: "调用繁忙，等待队列已满"}
			}
			wait = min(wait, time.Duration(p.QueueTimeoutMs)*time.Millisecond)
		}
	}
	for _, scope := range scopes {
		if scope.Policy.RequestsPerSecond > 0 {
			l.states[scope.Key].tokens--
		}
	}
	if ready {
		release := l.grant(scopes, tool)
		l.mu.Unlock()
		return release, nil
	}
	w := &waiter{scopes: scopes, tool: tool}
	l.changeTool(scopes, tool, 0, 1)
	l.waiters = append(l.waiters, w)
	for _, scope := range scopes {
		l.states[scope.Key].queued++
	}
	queueCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		if err := queueCtx.Err(); err != nil {
			l.remove(w)
			l.mu.Unlock()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &Error{Kind: "queue_timeout", Message: "等待工具执行名额超时，上游未执行", Cause: err}
		}
		if l.ready(scopes, w) {
			l.remove(w)
			release := l.grant(scopes, tool)
			l.mu.Unlock()
			return release, nil
		}
		changed := l.changed
		l.mu.Unlock()
		select {
		case <-queueCtx.Done():
		case <-changed:
		}
		l.mu.Lock()
	}
}

func (l *Limiter) Snapshot(key string) (active, queued int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.states[key]; s != nil {
		return s.active, s.queued
	}
	return 0, 0
}

// changeTool runs under the admission mutex, keeping queue/grant transitions atomic.
func (l *Limiter) changeTool(scopes []Scope, tool string, active, queued int) {
	if tool == "" {
		return
	}
	for _, scope := range scopes {
		key := toolKey{scope.Key, tool}
		value := l.tools[key]
		if value == nil {
			value = &toolLoad{}
			l.tools[key] = value
		}
		value.active += active
		value.queued += queued
		if value.active == 0 && value.queued == 0 {
			delete(l.tools, key)
		}
	}
}
func (l *Limiter) ToolSnapshot(scope, tool string) (active, queued int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if value := l.tools[toolKey{scope, tool}]; value != nil {
		return value.active, value.queued
	}
	return 0, 0
}
