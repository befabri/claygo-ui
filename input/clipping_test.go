package input

import (
	"testing"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

func TestRegistrationsRequireANonemptyIntersectionOfActiveClips(t *testing.T) {
	for _, test := range []struct {
		name       string
		first      claygo.BoundingBox
		second     claygo.BoundingBox
		missing    bool
		disabled   bool
		wantTarget bool
	}{
		{name: "overlap", first: claygo.BoundingBox{X: 20, Width: 40, Height: 40}, second: claygo.BoundingBox{X: 30, Width: 40, Height: 40}, wantTarget: true},
		{name: "disjoint", first: claygo.BoundingBox{X: 20, Width: 20, Height: 40}, second: claygo.BoundingBox{X: 60, Width: 20, Height: 40}},
		{name: "empty", first: claygo.BoundingBox{X: 20, Height: 40}, second: claygo.BoundingBox{Width: 100, Height: 40}},
		{name: "missing", missing: true},
		{name: "disabled missing", missing: true, disabled: true, wantTarget: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			clay := claygo.Initialize(claygo.CreateArenaWithCapacity(claygo.MinMemorySize()), claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
			state := New(clay)
			state.BeginFrame()
			clay.BeginLayout()
			if !test.missing {
				for i, box := range []claygo.BoundingBox{test.first, test.second} {
					claygo.BoxID(clay, []string{"first", "second"}[i], claygo.Decl{
						Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(box.Width), Height: claygo.SizingFixed(box.Height)}},
						Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot, Offset: claygo.Vector2{X: box.X, Y: box.Y}, PointerCaptureMode: claygo.PointerCaptureModePassthrough},
					}, nil)
				}
			}
			state.BeginClipAxes(claygo.GetElementID("first"), !test.disabled, !test.disabled)
			state.BeginClipAxes(claygo.GetElementID("second"), !test.disabled, !test.disabled)
			state.Register("target")
			claygo.BoxID(clay, "target", claygo.Decl{
				Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(100)}},
				Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot},
			}, nil)
			state.EndClip()
			state.EndClip()
			clay.EndLayout(0)
			state.EndFrame()
			if got := len(state.Interactive()) == 1; got != test.wantTarget {
				t.Fatalf("interactive=%v, want target=%v", state.Interactive(), test.wantTarget)
			}
			if got := state.movePointer(30, 20, false) == "target"; got != test.wantTarget {
				t.Fatalf("hit target=%v, want %v", got, test.wantTarget)
			}
		})
	}
}

func TestClipBoundaryConfinesBothPressAndRelease(t *testing.T) {
	for _, button := range []sdl.MouseButtonFlags{sdl.BUTTON_LEFT, sdl.BUTTON_RIGHT} {
		clay := claygo.Initialize(claygo.CreateArenaWithCapacity(claygo.MinMemorySize()), claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
		state := New(clay)
		state.BeginFrame()
		clay.BeginLayout()
		claygo.BoxID(clay, "clip", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(40)}}}, nil)
		state.RegisterClipped("target", "clip")
		claygo.BoxID(clay, "target", claygo.Decl{
			Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(80), Height: claygo.SizingFixed(80)}},
			Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot},
		}, nil)
		clay.EndLayout(0)
		state.EndFrame()
		mouse := func(kind sdl.EventType, x float32) {
			var event sdl.Event
			*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{Type: kind, Button: uint8(button), X: x, Y: 20}
			state.Handle(&event)
		}
		for _, pair := range [][2]float32{{20, 40}, {40, 20}} {
			mouse(sdl.EVENT_MOUSE_BUTTON_DOWN, pair[0])
			mouse(sdl.EVENT_MOUSE_BUTTON_UP, pair[1])
			if state.Clicked("target") || state.SecondaryClicked("target") {
				t.Fatalf("button %v clicked across the excluded right boundary: %v", button, pair)
			}
		}
		mouse(sdl.EVENT_MOUSE_BUTTON_DOWN, 0)
		mouse(sdl.EVENT_MOUSE_BUTTON_UP, 0)
		if !state.Clicked("target") && !state.SecondaryClicked("target") {
			t.Fatalf("button %v lost the included left boundary", button)
		}
	}
}
