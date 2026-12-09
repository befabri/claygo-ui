// Package progress counts the steps a goroutine completes so another can
// wait for the one it provoked instead of polling for its effect.
package progress

import (
	"context"
	"sync"
)

// Counter counts steps. The zero value is ready to use.
type Counter struct {
	mu    sync.Mutex
	count uint64
	next  chan struct{}
}

// Add records one more step and wakes every waiter.
func (c *Counter) Add() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.count++
	if c.next != nil {
		close(c.next)
		c.next = nil
	}
}

// Count is the number of steps so far.
func (c *Counter) Count() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}

// Wait blocks until more than after steps have been counted and returns
// the count then; a caller reads Count before provoking the step it waits
// for, so a step that lands first is not missed.
func (c *Counter) Wait(ctx context.Context, after uint64) (uint64, error) {
	for {
		c.mu.Lock()
		if c.count > after {
			count := c.count
			c.mu.Unlock()
			return count, nil
		}
		if c.next == nil {
			c.next = make(chan struct{})
		}
		next := c.next
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-next:
		}
	}
}
