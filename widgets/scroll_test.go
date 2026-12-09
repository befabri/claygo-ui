package widgets

import (
	"testing"
	"time"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
)

func TestScrollAreaPreservesTheViewportClippingAxes(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		clay := claygo.Initialize(claygo.CreateArenaWithCapacity(claygo.MinMemorySize()), claygo.Dimensions{Width: 150, Height: 100}, claygo.ErrorHandler{})
		state := input.New(clay)
		state.BeginFrame()
		clay.BeginLayout()
		ScrollArea(clay, state, ScrollAreaConfig{
			ID: "viewport", ContentID: "content",
			Viewport: claygo.Decl{
				Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(50)}},
				Clip:   claygo.ClipElementConfig{Horizontal: horizontal},
			},
			Content: claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(80)}}},
		}, func() {
			state.Register("overflow")
			claygo.BoxID(clay, "overflow", claygo.Decl{
				Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(30), Height: claygo.SizingFixed(80)}},
				Floating: claygo.FloatingElementConfig{
					AttachTo: claygo.AttachToParent, ClipTo: claygo.ClipToAttachedParent,
					Offset: claygo.Vector2{X: 80}, ClipScopes: state.ClipScopes(),
				},
			}, nil)
		})
		clay.EndLayout(0)
		state.EndFrame()
		move := func(y float32) {
			var event sdl.Event
			*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{Type: sdl.EVENT_MOUSE_MOTION, X: 90, Y: y}
			state.Handle(&event)
		}
		move(20)
		if got := state.Hovered("overflow"); got == horizontal {
			t.Fatalf("horizontal clip=%v: horizontal overflow hovered=%v", horizontal, got)
		}
		move(60)
		if state.Hovered("overflow") {
			t.Fatalf("horizontal clip=%v: vertical overflow remained interactive", horizontal)
		}
	}
}

func TestScrollMotionEasesTowardTheTargetAndSnaps(t *testing.T) {
	var scroll ScrollMotion
	now := time.Date(2026, time.September, 1, 9, 41, 0, 0, time.UTC)
	if got := scroll.advance(120, now); got != 120 || scroll.Animating() {
		t.Fatalf("first frame = %v animating=%v, want a snap to the target", got, scroll.Animating())
	}
	now = now.Add(16 * time.Millisecond)
	first := scroll.advance(400, now)
	if first <= 120 || first >= 400 || !scroll.Animating() {
		t.Fatalf("one frame later = %v animating=%v, want partway and still moving", first, scroll.Animating())
	}
	last := first
	for range 120 {
		now = now.Add(16 * time.Millisecond)
		value := scroll.advance(400, now)
		if value < last-0.01 {
			t.Fatalf("eased scroll moved backwards from %v to %v", last, value)
		}
		last = value
	}
	if last != 400 || scroll.Animating() {
		t.Fatalf("settled at %v animating=%v", last, scroll.Animating())
	}
	scroll.Snap(0)
	if scroll.Position() != 0 || scroll.Animating() {
		t.Fatalf("snap left %v animating=%v", scroll.Position(), scroll.Animating())
	}
}

func TestVisibleRowsKeepsASlackRowEachSide(t *testing.T) {
	for _, test := range []struct {
		offset, viewport, pitch float32
		total, first, end       int
	}{
		{0, 300, 142, 8, 0, 4},
		{300, 300, 142, 8, 1, 6},
		{900, 300, 142, 8, 5, 8},
		{0, 300, 142, 0, 0, 0},
		{0, 300, 0, 5, 0, 0},
		{5000, 300, 142, 8, 8, 8},
	} {
		first, end := VisibleRows(test.offset, test.viewport, test.pitch, test.total)
		if first != test.first || end != test.end {
			t.Errorf("VisibleRows(%v, %v, %v, %d) = %d, %d; want %d, %d", test.offset, test.viewport, test.pitch, test.total, first, end, test.first, test.end)
		}
	}
}
