package protection

import (
	"context"
	"errors"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"sync"
	"testing"
	"time"
)

func scope(key string, concurrency, queued int) Scope {
	p := model.DefaultCallProtection()
	p.MaxConcurrent = concurrency
	p.MaxQueued = queued
	p.QueueTimeoutMs = 1000
	return Scope{Key: key, Policy: p}
}
func waitQueued(t *testing.T, l *Limiter, n int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		got := len(l.waiters)
		l.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("queue never reached %d", n)
}
func TestAtomicScopesAndSharedUpstream(t *testing.T) {
	l := New()
	ctx := context.Background()
	up := scope("upstream", 2, 10)
	virt := scope("virtual", 1, 10)
	release, err := l.Acquire(ctx, []Scope{up, virt})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	got := make(chan func(), 1)
	go func() {
		r, e := l.Acquire(ctx, []Scope{up, virt})
		if e == nil {
			got <- r
		}
	}()
	waitQueued(t, l, 1)
	l.mu.Lock()
	active := l.states[up.Key].active
	l.mu.Unlock()
	if active != 1 {
		t.Fatalf("waiting virtual call held upstream permit: %d", active)
	}
	// Unified traffic can use the spare upstream slot while virtual is full.
	unified, e := l.Acquire(ctx, []Scope{up})
	if e != nil {
		t.Fatal(e)
	}
	unified()
	// An independent upstream is never blocked by this queue.
	other, e := l.Acquire(ctx, []Scope{scope("other", 1, 0)})
	if e != nil {
		t.Fatal(e)
	}
	other()
	release()
	select {
	case r := <-got:
		r()
	case <-time.After(time.Second):
		t.Fatal("waiter not woken")
	}
	waitQueued(t, l, 0)
}
func TestQueueFullTimeoutAndCancellation(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "timeout", true: "cancel"}[cancelled], func(t *testing.T) {
			l := New()
			s := scope("server", 1, 1)
			s.Policy.QueueTimeoutMs = 40
			release, _ := l.Acquire(context.Background(), []Scope{s})
			defer release()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := l.Acquire(ctx, []Scope{s}); done <- err }()
			waitQueued(t, l, 1)
			_, err := l.Acquire(context.Background(), []Scope{s})
			var limited *Error
			if !errors.As(err, &limited) || limited.Kind != "queue_full" {
				t.Fatalf("full: %v", err)
			}
			if cancelled {
				cancel()
			}
			err = <-done
			if cancelled {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			} else if !errors.As(err, &limited) || limited.Kind != "queue_timeout" {
				t.Fatalf("timeout: %v", err)
			}
			waitQueued(t, l, 0)
			release()
			r, err := l.Acquire(context.Background(), []Scope{s})
			if err != nil {
				t.Fatal(err)
			}
			r()
			r()
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.states[s.Key].active != 0 || l.states[s.Key].queued != 0 {
				t.Fatal("leaked counters")
			}
		})
	}
}
func TestTwoLayerRateTokensAreAtomic(t *testing.T) {
	l := New()
	a, b := scope("a", 10, 0), scope("b", 10, 0)
	a.Policy.RequestsPerSecond = 2
	b.Policy.RequestsPerSecond = 1
	r, err := l.Acquire(context.Background(), []Scope{a, b})
	if err != nil {
		t.Fatal(err)
	}
	r()
	_, err = l.Acquire(context.Background(), []Scope{a, b})
	var e *Error
	if !errors.As(err, &e) || e.Kind != "rate_limited" {
		t.Fatal(err)
	}
	l.mu.Lock()
	remaining := l.states[a.Key].tokens
	l.mu.Unlock()
	if remaining < 1 {
		t.Fatal("upstream token consumed by denied virtual request")
	}
	// Unified entry shares upstream bucket; one remaining token can still be used.
	r, err = l.Acquire(context.Background(), []Scope{a})
	if err != nil {
		t.Fatal(err)
	}
	r()
	_, err = l.Acquire(context.Background(), []Scope{a})
	if !errors.As(err, &e) {
		t.Fatal("missing upstream limit")
	}
}
func TestConcurrentAdmissionNeverOversubscribes(t *testing.T) {
	l := New()
	s := scope("server", 3, 100)
	var wg sync.WaitGroup
	for range 60 {
		wg.Go(func() {
			r, e := l.Acquire(context.Background(), []Scope{s})
			if e != nil {
				t.Error(e)
				return
			}
			defer r()
			l.mu.Lock()
			n := l.states[s.Key].active
			l.mu.Unlock()
			if n > 3 {
				t.Errorf("active=%d", n)
			}
		})
	}
	wg.Wait()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.states[s.Key].active != 0 || len(l.waiters) != 0 {
		t.Fatal("leaked permits")
	}
}

func TestToolLoadTracksAdmissionAcrossScopesAndCleansUp(t *testing.T) {
	l := New()
	scopes := []Scope{scope("server:7", 1, 2), scope("virtual:11", 1, 2)}
	first, err := l.AcquireTool(context.Background(), scopes, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan func(), 1)
	go func() {
		release, e := l.AcquireTool(context.Background(), scopes, "beta")
		if e == nil {
			got <- release
		}
	}()
	waitQueued(t, l, 1)
	for _, s := range scopes {
		a, q := l.ToolSnapshot(s.Key, "alpha")
		if a != 1 || q != 0 {
			t.Fatalf("active tool: %d/%d", a, q)
		}
		a, q = l.ToolSnapshot(s.Key, "beta")
		if a != 0 || q != 1 {
			t.Fatalf("queued tool: %d/%d", a, q)
		}
		a, q = l.ToolSnapshot(s.Key, "unrelated")
		if a != 0 || q != 0 {
			t.Fatalf("unrelated tool inherited load: %d/%d", a, q)
		}
	}
	first()
	first()
	var second func()
	select {
	case second = <-got:
	case <-time.After(time.Second):
		t.Fatal("queued tool never granted")
	}
	for _, s := range scopes {
		a, q := l.ToolSnapshot(s.Key, "beta")
		if a != 1 || q != 0 {
			t.Fatalf("grant transition: %d/%d", a, q)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error, 1)
	go func() { _, e := l.AcquireTool(ctx, scopes, "cancelled"); failed <- e }()
	waitQueued(t, l, 1)
	cancel()
	select {
	case e := <-failed:
		if !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel did not release queue")
	}
	second()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.tools) != 0 {
		t.Fatalf("idle tool counters leaked: %+v", l.tools)
	}
}
