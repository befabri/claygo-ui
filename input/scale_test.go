package input

import (
	"math"
	"testing"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

func TestCoordinateScaleAppliesToEveryPointerEvent(t *testing.T) {
	clay := claygo.Initialize(claygo.CreateArenaWithCapacity(claygo.MinMemorySize()), claygo.Dimensions{Width: 200, Height: 200}, claygo.ErrorHandler{})
	state := New(clay)
	state.SetCoordinateScale(1.5, 2.5)
	state.BeginFrame()
	clay.BeginLayout()
	state.Register("target")
	claygo.BoxID(clay, "target", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
		Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(100),
	}}}, nil)
	clay.EndLayout(0)
	state.EndFrame()

	for _, kind := range []sdl.EventType{sdl.EVENT_MOUSE_MOTION, sdl.EVENT_MOUSE_WHEEL, sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.EVENT_MOUSE_BUTTON_UP} {
		var event sdl.Event
		switch kind {
		case sdl.EVENT_MOUSE_MOTION:
			*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{Type: kind, X: 120, Y: 210}
		case sdl.EVENT_MOUSE_WHEEL:
			*(*sdl.MouseWheelEvent)(unsafe.Pointer(&event)) = sdl.MouseWheelEvent{Type: kind, MouseX: 120, MouseY: 210, Y: 1}
		default:
			*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{Type: kind, Button: uint8(sdl.BUTTON_LEFT), X: 120, Y: 210}
		}
		state.Handle(&event)
		if got := state.Pointer(); got != (claygo.Vector2{X: 80, Y: 84}) || !state.Hovered("target") {
			t.Fatalf("event %v: pointer=%+v hovered=%q", kind, got, state.hovered)
		}
	}
	if !state.StationaryClicked("target") {
		t.Fatal("stationary click lost its target under unequal scales")
	}
}

func TestCoordinateScalePreservesSurfacePositionOutsideTheWindow(t *testing.T) {
	state := New(nil)
	state.SetCoordinateScale(1.5, 2)
	if got := state.Pointer(); got != (claygo.Vector2{X: -1, Y: -1}) {
		t.Fatalf("scale changed an unknown pointer: %+v", got)
	}
	state.movePointer(-30, 40, true)
	state.SetCoordinateScale(3, 4)
	if got := state.Pointer(); got != (claygo.Vector2{X: -10, Y: 10}) {
		t.Fatalf("outside pointer did not rescale: %+v", got)
	}
	state.Handle(&sdl.Event{Type: sdl.EVENT_WINDOW_MOUSE_LEAVE})
	state.SetCoordinateScale(1, 1)
	if got := state.Pointer(); got != (claygo.Vector2{X: -1, Y: -1}) {
		t.Fatalf("scale restored a pointer after it left: %+v", got)
	}
}

func TestCoordinateScaleUsesTheOriginalSurfacePointAcrossRepeatedChanges(t *testing.T) {
	state := New(nil)
	want := claygo.Vector2{X: 173.123, Y: 97.345}
	state.movePointer(want.X, want.Y, false)
	for range 1000 {
		state.SetCoordinateScale(1.333, 1.777)
		state.SetCoordinateScale(1.157, 2.079)
		state.SetCoordinateScale(1, 1)
	}
	if got := state.Pointer(); got != want {
		t.Fatalf("stationary pointer drifted: %+v, want %+v", got, want)
	}
}

func TestCoordinateScaleSanitizesEachAxisIndependently(t *testing.T) {
	for _, invalid := range []float32{0, -1, float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.NaN())} {
		state := New(nil)
		state.movePointer(30, 40, false)
		state.SetCoordinateScale(invalid, 2)
		if got := state.Pointer(); got != (claygo.Vector2{X: 30, Y: 20}) {
			t.Fatalf("invalid x scale %v affected the valid axis: %+v", invalid, got)
		}
		state.SetCoordinateScale(3, invalid)
		if got := state.Pointer(); got != (claygo.Vector2{X: 10, Y: 40}) {
			t.Fatalf("invalid y scale %v affected the valid axis: %+v", invalid, got)
		}
	}
}
