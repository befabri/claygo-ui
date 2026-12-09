// Package clock is the time source applications read and schedule by, so a
// test can move time by hand and fire every timer an application set.
package clock

import (
	"container/heap"
	"context"
	"sync"
	"time"
)

// Clock reads the time and schedules one-shot timers.
type Clock interface {
	Now() time.Time
	// NewTimer fires on C after d.
	NewTimer(d time.Duration) Timer
	// AfterFunc calls f after d; the returned timer's C is nil.
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is a one-shot timer with the semantics of time.Timer.
type Timer interface {
	C() <-chan time.Time
	// Stop reports whether the call stopped the timer before it fired.
	Stop() bool
	// Reset re-arms the timer for d from now and reports whether it was
	// still pending.
	Reset(d time.Duration) bool
}

// After is time.After on c.
func After(c Clock, d time.Duration) <-chan time.Time { return c.NewTimer(d).C() }

// Until is time.Until on c.
func Until(c Clock, t time.Time) time.Duration { return t.Sub(c.Now()) }

// Since is time.Since on c.
func Since(c Clock, t time.Time) time.Duration { return c.Now().Sub(t) }

// System is the wall clock.
type System struct{}

func (System) Now() time.Time                            { return time.Now() }
func (System) NewTimer(d time.Duration) Timer            { return systemTimer{time.NewTimer(d)} }
func (System) AfterFunc(d time.Duration, f func()) Timer { return systemTimer{time.AfterFunc(d, f)} }

type systemTimer struct{ timer *time.Timer }

func (t systemTimer) C() <-chan time.Time        { return t.timer.C }
func (t systemTimer) Stop() bool                 { return t.timer.Stop() }
func (t systemTimer) Reset(d time.Duration) bool { return t.timer.Reset(d) }

// Manual is a clock that moves only when asked. Set and Advance fire the
// timers that come due, in deadline order, on the calling goroutine: a
// channel timer receives its deadline, an AfterFunc runs inline with Now
// reading its deadline. Timers may be created and stopped from any
// goroutine, and WaitArmed tells a test when one has been.
type Manual struct {
	mu     sync.Mutex
	now    time.Time
	timers timerHeap
	// seq counts every arming; it orders equal deadlines and is what
	// WaitArmed waits on.
	seq   uint64
	armed chan struct{}
}

// NewManual returns a clock reading start.
func NewManual(start time.Time) *Manual { return &Manual{now: start} }

func (m *Manual) Now() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now
}

func (m *Manual) NewTimer(d time.Duration) Timer {
	return m.schedule(d, nil, make(chan time.Time, 1))
}

func (m *Manual) AfterFunc(d time.Duration, f func()) Timer {
	return m.schedule(d, f, nil)
}

func (m *Manual) schedule(d time.Duration, f func(), c chan time.Time) *manualTimer {
	m.mu.Lock()
	defer m.mu.Unlock()
	timer := &manualTimer{clock: m, f: f, c: c}
	m.arm(timer, d)
	return timer
}

// arm places timer at now+d and wakes WaitArmed; the caller holds the lock.
func (m *Manual) arm(timer *manualTimer, d time.Duration) {
	m.seq++
	timer.deadline, timer.seq, timer.pending = m.now.Add(max(d, 0)), m.seq, true
	heap.Push(&m.timers, timer)
	if m.armed != nil {
		close(m.armed)
		m.armed = nil
	}
}

// Armed counts the timers armed so far, by NewTimer, AfterFunc, or Reset.
func (m *Manual) Armed() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seq
}

// WaitArmed blocks until more than after timers have been armed and
// returns the count then. A test that drives a goroutine reads Armed
// before provoking it, waits here for the timer it sets, and only then
// moves the clock, so the timer cannot be armed after the time it needed
// has passed.
func (m *Manual) WaitArmed(ctx context.Context, after uint64) (uint64, error) {
	for {
		m.mu.Lock()
		if m.seq > after {
			seq := m.seq
			m.mu.Unlock()
			return seq, nil
		}
		if m.armed == nil {
			m.armed = make(chan struct{})
		}
		armed := m.armed
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-armed:
		}
	}
}

// Advance moves the clock forward by d, firing what comes due.
func (m *Manual) Advance(d time.Duration) { m.Set(m.Now().Add(d)) }

// Set moves the clock to now, firing every timer due by then in deadline
// order. Moving backwards fires nothing. A timer an AfterFunc sets that
// falls due before now fires in the same call.
func (m *Manual) Set(now time.Time) {
	for {
		m.mu.Lock()
		if len(m.timers) == 0 || m.timers[0].deadline.After(now) {
			if now.After(m.now) {
				m.now = now
			}
			m.mu.Unlock()
			return
		}
		timer := heap.Pop(&m.timers).(*manualTimer)
		timer.pending = false
		if timer.deadline.After(m.now) {
			m.now = timer.deadline
		}
		m.mu.Unlock()
		timer.fire()
	}
}

// Pending counts the timers still waiting to fire.
func (m *Manual) Pending() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.timers)
}

type manualTimer struct {
	clock    *Manual
	deadline time.Time
	seq      uint64
	index    int
	pending  bool
	f        func()
	c        chan time.Time
}

func (t *manualTimer) fire() {
	if t.f != nil {
		t.f()
		return
	}
	select {
	case t.c <- t.deadline:
	default:
	}
}

func (t *manualTimer) C() <-chan time.Time { return t.c }

func (t *manualTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if !t.pending {
		return false
	}
	heap.Remove(&t.clock.timers, t.index)
	t.pending = false
	return true
}

func (t *manualTimer) Reset(d time.Duration) bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	pending := t.pending
	if pending {
		heap.Remove(&t.clock.timers, t.index)
	}
	t.clock.arm(t, d)
	return pending
}

// timerHeap orders timers by deadline, then by creation.
type timerHeap []*manualTimer

func (h timerHeap) Len() int { return len(h) }
func (h timerHeap) Less(i, j int) bool {
	if !h[i].deadline.Equal(h[j].deadline) {
		return h[i].deadline.Before(h[j].deadline)
	}
	return h[i].seq < h[j].seq
}
func (h timerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}
func (h *timerHeap) Push(x any) {
	timer := x.(*manualTimer)
	timer.index = len(*h)
	*h = append(*h, timer)
}
func (h *timerHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	return last
}

// WithTimeout is context.WithTimeout on c: the context ends with
// context.DeadlineExceeded when c reaches the deadline, or with
// context.Canceled when cancel is called or the parent ends. Every clock
// takes the same path, so a manual clock exercises exactly the code the
// system clock runs.
func WithTimeout(parent context.Context, c Clock, d time.Duration) (context.Context, context.CancelFunc) {
	deadline := c.Now().Add(d)
	ctx := &timeoutContext{Context: parent, deadline: deadline, done: make(chan struct{})}
	// The timer may fire before AfterFunc returns; end takes the lock
	// before it stops the timer, so the field is set under it.
	ctx.mu.Lock()
	ctx.timer = c.AfterFunc(d, func() { ctx.end(context.DeadlineExceeded) })
	ctx.mu.Unlock()
	stop := context.AfterFunc(parent, func() { ctx.end(context.Canceled) })
	return ctx, func() {
		stop()
		ctx.end(context.Canceled)
	}
}

// timeoutContext ends on a clock's deadline; its Err is DeadlineExceeded
// then, as callers distinguishing a timeout from a cancellation expect.
type timeoutContext struct {
	context.Context
	deadline time.Time
	timer    Timer
	done     chan struct{}
	mu       sync.Mutex
	err      error
}

func (c *timeoutContext) end(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	if parentErr := c.Context.Err(); parentErr != nil {
		err = parentErr
	}
	c.err = err
	c.timer.Stop()
	close(c.done)
}

func (c *timeoutContext) Deadline() (time.Time, bool) {
	if parent, ok := c.Context.Deadline(); ok && parent.Before(c.deadline) {
		return parent, true
	}
	return c.deadline, true
}

func (c *timeoutContext) Done() <-chan struct{} { return c.done }

func (c *timeoutContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}
