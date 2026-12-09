package progress

import (
	"context"
	"errors"
	"testing"
)

func TestWaitReturnsForStepsBeforeAndAfterTheCall(t *testing.T) {
	var counter Counter
	before := counter.Count()
	counter.Add()
	if got, err := counter.Wait(t.Context(), before); err != nil || got != 1 {
		t.Fatalf("Wait after a step = %d, %v", got, err)
	}
	waited := make(chan uint64, 1)
	go func() {
		got, err := counter.Wait(t.Context(), 1)
		if err != nil {
			t.Error(err)
		}
		waited <- got
	}()
	counter.Add()
	if got := <-waited; got != 2 {
		t.Fatalf("Wait woken by a step = %d, want 2", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := counter.Wait(ctx, counter.Count()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait on an ended context = %v", err)
	}
}
