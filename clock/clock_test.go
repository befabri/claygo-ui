package clock

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestManualFiresTimersInDeadlineOrderAsTimeMoves(t *testing.T) {
	start := time.Unix(1000, 0)
	m := NewManual(start)
	var order []string
	late := m.AfterFunc(300*time.Millisecond, func() { order = append(order, "late") })
	early := m.NewTimer(100 * time.Millisecond)
	m.AfterFunc(100*time.Millisecond, func() { order = append(order, "early-func") })
	if m.Pending() != 3 {
		t.Fatalf("pending = %d", m.Pending())
	}
	m.Advance(50 * time.Millisecond)
	select {
	case <-early.C():
		t.Fatal("the early timer fired before its deadline")
	default:
	}
	m.Advance(50 * time.Millisecond)
	select {
	case at := <-early.C():
		if !at.Equal(start.Add(100 * time.Millisecond)) {
			t.Fatalf("early fired at %v", at)
		}
	default:
		t.Fatal("the early timer did not fire at its deadline")
	}
	if len(order) != 1 || order[0] != "early-func" {
		t.Fatalf("order after 100 ms = %v", order)
	}
	m.Set(start.Add(time.Second))
	if len(order) != 2 || order[1] != "late" {
		t.Fatalf("order after 1 s = %v", order)
	}
	if !m.Now().Equal(start.Add(time.Second)) || m.Pending() != 0 || late.Stop() {
		t.Fatalf("now %v pending %d", m.Now(), m.Pending())
	}
}

func TestManualNowReadsTheDeadlineInsideACallback(t *testing.T) {
	start := time.Unix(0, 0)
	m := NewManual(start)
	var seen time.Time
	m.AfterFunc(time.Second, func() { seen = m.Now() })
	m.Advance(time.Minute)
	if !seen.Equal(start.Add(time.Second)) {
		t.Fatalf("Now inside the callback = %v, want the deadline", seen)
	}
}

func TestManualStopAndResetFollowTimeTimer(t *testing.T) {
	m := NewManual(time.Unix(0, 0))
	timer := m.NewTimer(time.Second)
	if !timer.Stop() || timer.Stop() {
		t.Fatal("Stop must report true once for a pending timer")
	}
	m.Advance(2 * time.Second)
	select {
	case <-timer.C():
		t.Fatal("a stopped timer fired")
	default:
	}
	if timer.Reset(time.Second) {
		t.Fatal("Reset of a stopped timer reported it pending")
	}
	if !timer.Reset(time.Minute) {
		t.Fatal("Reset of a pending timer reported it stopped")
	}
	m.Advance(time.Second)
	select {
	case <-timer.C():
		t.Fatal("the reset timer kept its old deadline")
	default:
	}
	m.Advance(time.Minute)
	select {
	case <-timer.C():
	default:
		t.Fatal("the reset timer did not fire at its new deadline")
	}
}

func TestManualCallbackMaySetAnotherTimerThatIsDueNow(t *testing.T) {
	m := NewManual(time.Unix(0, 0))
	fired := 0
	m.AfterFunc(time.Second, func() {
		fired++
		m.AfterFunc(time.Second, func() { fired++ })
	})
	m.Advance(5 * time.Second)
	if fired != 2 {
		t.Fatalf("fired = %d, want the chained timer too", fired)
	}
}

func TestManualIsSafeAcrossGoroutines(t *testing.T) {
	m := NewManual(time.Unix(0, 0))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 100 {
				timer := m.NewTimer(time.Duration(i) * time.Millisecond)
				if i%2 == 0 {
					timer.Stop()
				}
			}
		})
	}
	for range 50 {
		m.Advance(time.Millisecond)
	}
	wg.Wait()
	m.Advance(time.Second)
	if m.Pending() != 0 {
		t.Fatalf("pending = %d", m.Pending())
	}
}

func TestSystemDelegatesToTime(t *testing.T) {
	var c Clock = System{}
	before := time.Now()
	if c.Now().Before(before) {
		t.Fatal("System.Now went backwards")
	}
	timer := c.NewTimer(time.Millisecond)
	select {
	case <-timer.C():
	case <-time.After(time.Second):
		t.Fatal("the system timer did not fire")
	}
	if Until(c, before) > 0 || Since(c, before) < 0 {
		t.Fatal("Until and Since disagree with the clock")
	}
}

func TestWithTimeoutEndsOnTheClockWithDeadlineExceeded(t *testing.T) {
	m := NewManual(time.Unix(0, 0))
	ctx, cancel := WithTimeout(context.Background(), m, time.Second)
	defer cancel()
	if deadline, ok := ctx.Deadline(); !ok || !deadline.Equal(time.Unix(1, 0)) {
		t.Fatalf("deadline = %v %v", deadline, ok)
	}
	m.Advance(999 * time.Millisecond)
	select {
	case <-ctx.Done():
		t.Fatal("the context ended before its deadline")
	default:
	}
	m.Advance(time.Millisecond)
	select {
	case <-ctx.Done():
	default:
		t.Fatal("the context did not end at its deadline")
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("err = %v", ctx.Err())
	}

	ctx, cancel = WithTimeout(context.Background(), m, time.Second)
	cancel()
	if !errors.Is(ctx.Err(), context.Canceled) || m.Pending() != 0 {
		t.Fatalf("after cancel: err %v pending %d", ctx.Err(), m.Pending())
	}

	parent, end := context.WithCancel(context.Background())
	ctx, cancel = WithTimeout(parent, m, time.Second)
	defer cancel()
	end()
	<-ctx.Done()
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("after the parent ended: err %v", ctx.Err())
	}

	system, cancel := WithTimeout(context.Background(), System{}, time.Millisecond)
	defer cancel()
	<-system.Done()
	if !errors.Is(system.Err(), context.DeadlineExceeded) {
		t.Fatalf("system err = %v", system.Err())
	}
}

// WaitArmed returns once a timer set from another goroutine exists, counts
// a Reset as an arming, and ends with the context.
func TestManualWaitArmedFollowsEveryArming(t *testing.T) {
	m := NewManual(time.Unix(0, 0))
	before := m.Armed()
	timer := m.NewTimer(time.Second)
	if got, err := m.WaitArmed(t.Context(), before); err != nil || got != before+1 {
		t.Fatalf("WaitArmed after one arming = %d, %v; want %d", got, err, before+1)
	}
	waited := make(chan uint64, 1)
	go func() {
		got, err := m.WaitArmed(t.Context(), before+1)
		if err != nil {
			t.Error(err)
		}
		waited <- got
	}()
	timer.Reset(2 * time.Second)
	if got := <-waited; got != before+2 {
		t.Fatalf("WaitArmed after a reset = %d, want %d", got, before+2)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.WaitArmed(ctx, m.Armed()); !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitArmed on an ended context = %v", err)
	}
	m.Advance(2 * time.Second)
	if m.Armed() != before+2 {
		t.Fatal("firing a timer counted as an arming")
	}
}
