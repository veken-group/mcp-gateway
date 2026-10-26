package protection

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func assertCircuitRejected(t *testing.T, err error) {
	t.Helper()
	var limited *Error
	if !errors.As(err, &limited) || limited.Kind != "circuit_open" {
		t.Fatalf("expected circuit rejection, got %v", err)
	}
}
func TestBreakerOpensAfterFiveFailuresAndRecovers(t *testing.T) {
	b := NewBreakers()
	now := time.Unix(1000, 0)
	b.now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		done, err := b.Begin(1)
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		done(Failed)
		done(Failed)
		if i < 4 {
			if err := b.Check(1); err != nil {
				t.Fatalf("opened too early: %v", err)
			}
		}
	}
	assertCircuitRejected(t, b.Check(1))
	if _, err := b.Begin(1); err == nil {
		t.Fatal("open circuit admitted")
	}
	// Different upstream Servers do not share fault counters.
	other, err := b.Begin(2)
	if err != nil {
		t.Fatal(err)
	}
	other(Successful)
	now = now.Add(29 * time.Second)
	assertCircuitRejected(t, b.Check(1))
	now = now.Add(time.Second)
	done, err := b.Begin(1)
	if err != nil {
		t.Fatal(err)
	}
	assertCircuitRejected(t, b.Check(1))
	if _, err := b.Begin(1); err == nil {
		t.Fatal("second probe admitted")
	}
	done(Successful)
	if err := b.Check(1); err != nil {
		t.Fatal(err)
	}
	if b.circuits[1].failures != 0 {
		t.Fatal("streak not reset")
	}
}
func TestBreakerFailedProbeRestartsCooldownAndNeutralDoesNotRestore(t *testing.T) {
	b := NewBreakers()
	now := time.Unix(1000, 0)
	b.now = func() time.Time { return now }
	for range 5 {
		done, _ := b.Begin(1)
		done(Failed)
	}
	now = now.Add(CircuitCooldown)
	probe, err := b.Begin(1)
	if err != nil {
		t.Fatal(err)
	}
	probe(Failed)
	now = now.Add(CircuitCooldown - time.Millisecond)
	assertCircuitRejected(t, b.Check(1))
	now = now.Add(time.Millisecond)
	probe, err = b.Begin(1)
	if err != nil {
		t.Fatal(err)
	}
	probe(Neutral)
	if b.circuits[1].openUntil.IsZero() {
		t.Fatal("neutral probe marked recovered")
	}
	// Cancellation/business errors release the probe, without closing the circuit.
	next, err := b.Begin(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Begin(1); err == nil {
		t.Fatal("neutral outcome enabled concurrent probes")
	}
	next(Successful)
}
func TestBreakerLateSuccessCannotCloseNewlyOpenedCircuit(t *testing.T) {
	b := NewBreakers()
	late, _ := b.Begin(1)
	for range 5 {
		done, _ := b.Begin(1)
		done(Failed)
	}
	late(Successful)
	assertCircuitRejected(t, b.Check(1))
}
func TestBreakerSuccessResetsStreakAndNeutralIsIgnored(t *testing.T) {
	b := NewBreakers()
	for range 4 {
		done, _ := b.Begin(1)
		done(Failed)
	}
	ignored, _ := b.Begin(1)
	ignored(Neutral)
	if b.circuits[1].failures != 4 {
		t.Fatal("neutral changed streak")
	}
	success, _ := b.Begin(1)
	success(Successful)
	for range 4 {
		done, err := b.Begin(1)
		if err != nil {
			t.Fatal(err)
		}
		done(Failed)
	}
	if err := b.Check(1); err != nil {
		t.Fatal("success failed to reset streak")
	}
}
func TestBreakerConcurrentProbeIsExclusive(t *testing.T) {
	b := NewBreakers()
	now := time.Unix(1000, 0)
	b.now = func() time.Time { return now }
	for range 5 {
		done, _ := b.Begin(1)
		done(Failed)
	}
	now = now.Add(CircuitCooldown)
	var admitted atomic.Int32
	var wg sync.WaitGroup
	var finish func(Outcome) Transition
	for range 40 {
		wg.Go(func() {
			done, err := b.Begin(1)
			if err == nil {
				admitted.Add(1)
				finish = done
			}
		})
	}
	wg.Wait()
	if admitted.Load() != 1 {
		t.Fatalf("admitted %d probes", admitted.Load())
	}
	finish(Successful)
}

func TestBreakerCallbacksDoNotBlockAdmissionAndPreserveOrder(t *testing.T) {
	b := NewBreakers()
	entered := make(chan string, 1)
	resume := make(chan struct{})
	var resumeOnce sync.Once
	release := func() { resumeOnce.Do(func() { close(resume) }) }
	defer release()
	var events []uint
	b.OnTransition = func(id uint, kind Transition, _ string) {
		// Reading circuit state from a callback must not deadlock.
		status, _ := b.Snapshot(id)
		events = append(events, id)
		if id == 1 {
			entered <- status
			<-resume
		}
	}
	finished := make(chan struct{})
	go func() {
		for range CircuitFailureThreshold {
			done, _ := b.Begin(1)
			done(Failed)
		}
		close(finished)
	}()
	select {
	case status := <-entered:
		if status != "open" {
			t.Fatalf("callback saw %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("callback could not read circuit state")
	}
	other := make(chan struct{})
	go func() {
		for range CircuitFailureThreshold {
			done, err := b.Begin(2)
			if err != nil {
				return
			}
			done(Failed)
		}
		close(other)
	}()
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("slow callback blocked another upstream")
	}
	release()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("queued transitions were not drained")
	}
	if len(events) != 2 || events[0] != 1 || events[1] != 2 {
		t.Fatalf("transition order: %v", events)
	}
}
