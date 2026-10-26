package protection

import (
	"sync"
	"time"
)

const (
	CircuitFailureThreshold = 5
	CircuitCooldown         = 30 * time.Second
)

type Outcome uint8

const (
	Neutral Outcome = iota // Business errors, invalid arguments and cancellations do not change the failure streak.
	Successful
	Failed
)

type Transition string

const (
	CircuitOpened    Transition = "opened"
	CircuitRecovered Transition = "recovered"
)

type circuit struct {
	failures   int
	generation uint64
	openUntil  time.Time
	probe      bool
	active     int
	updated    time.Time
}

type transitionEvent struct {
	id       uint
	kind     Transition
	callID   string
	callback func(uint, Transition, string)
}

// Breakers shares one circuit per upstream Server across all entry points.
// Generations keep late results from requests predating an opening from closing it.
type Breakers struct {
	mu           sync.Mutex
	circuits     map[uint]*circuit
	now          func() time.Time
	sweeps       uint64
	OnTransition func(uint, Transition, string)
	transitions  []transitionEvent
	dispatching  bool
}

func NewBreakers() *Breakers { return &Breakers{circuits: map[uint]*circuit{}, now: time.Now} }
func circuitError() error {
	return &Error{Kind: "circuit_open", Message: "上游 Server 暂停接收调用，请稍后再试"}
}
func blocked(c *circuit, now time.Time) bool { return c != nil && (c.probe || now.Before(c.openUntil)) }

// Check rejects open circuits before entering the concurrency queue, without reserving a probe.
func (b *Breakers) Check(id uint) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if blocked(b.circuits[id], b.now()) {
		return circuitError()
	}
	return nil
}

// Begin must run after concurrency admission, immediately before connecting.
// Only one caller may probe an expired open circuit; others are rejected.
func (b *Breakers) Begin(id uint, callIDs ...string) (func(Outcome) Transition, error) {
	b.mu.Lock()
	defer func() { b.mu.Unlock(); b.dispatchTransitions() }()
	callID := ""
	if len(callIDs) > 0 {
		callID = callIDs[0]
	}
	now := b.now()
	b.sweeps++
	if b.sweeps%128 == 0 {
		for key, c := range b.circuits {
			if c.active == 0 && c.failures == 0 && c.openUntil.IsZero() && now.Sub(c.updated) > time.Minute {
				delete(b.circuits, key)
			}
		}
	}
	c := b.circuits[id]
	if blocked(c, now) {
		return nil, circuitError()
	}
	if c == nil {
		c = &circuit{}
		b.circuits[id] = c
	}
	probing := !c.openUntil.IsZero()
	if probing {
		c.probe = true
		b.notifyLocked(id, "probing", callID)
	}
	c.active++
	c.updated = now
	generation := c.generation
	var once sync.Once
	var transition Transition
	return func(outcome Outcome) Transition {
		once.Do(func() {
			b.mu.Lock()
			defer func() { b.mu.Unlock(); b.dispatchTransitions() }()
			defer func() {
				if transition != "" {
					b.notifyLocked(id, transition, callID)
				} else if probing && outcome == Neutral && generation == c.generation {
					b.notifyLocked(id, "waiting", callID)
				}
			}()
			c.active--
			c.updated = b.now()
			if generation != c.generation {
				return
			}
			if probing {
				c.probe = false
				switch outcome {
				case Successful:
					transition = CircuitRecovered
					c.failures = 0
					c.openUntil = time.Time{}
					c.generation++
				case Failed:
					transition = CircuitOpened
					c.openUntil = b.now().Add(CircuitCooldown)
					c.generation++
				case Neutral:
					// A neutral probe does not demonstrate recovery or a qualifying failure.
					// Remain half open and allow the next caller to perform one probe.
				}
				return
			}
			switch outcome {
			case Successful:
				c.failures = 0
			case Failed:
				c.failures++
				if c.failures >= CircuitFailureThreshold {
					transition = CircuitOpened
					c.openUntil = b.now().Add(CircuitCooldown)
					c.generation++
				}
			}
		})
		return transition
	}, nil
}

func (b *Breakers) Snapshot(id uint) (string, *time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.circuits[id]
	if c == nil || c.openUntil.IsZero() {
		return "closed", nil
	}
	if c.probe {
		return "probing", nil
	}
	if !b.now().Before(c.openUntil) {
		return "waiting", nil
	}
	at := c.openUntil.UTC()
	return "open", &at
}

// Queue under the state mutex, then drain in order without holding it across
// persistence callbacks. Slow storage must not block unrelated upstream calls.
func (b *Breakers) notifyLocked(id uint, kind Transition, callID string) {
	if b.OnTransition != nil {
		b.transitions = append(b.transitions, transitionEvent{id, kind, callID, b.OnTransition})
	}
}
func (b *Breakers) dispatchTransitions() {
	b.mu.Lock()
	if b.dispatching {
		b.mu.Unlock()
		return
	}
	b.dispatching = true
	defer func() { b.dispatching = false; b.mu.Unlock() }()
	for len(b.transitions) > 0 {
		event := b.transitions[0]
		b.transitions[0] = transitionEvent{}
		b.transitions = b.transitions[1:]
		b.mu.Unlock()
		func() {
			defer b.mu.Lock()
			event.callback(event.id, event.kind, event.callID)
		}()
	}
}
