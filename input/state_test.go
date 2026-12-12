package input

import (
	"testing"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

func TestNormalizedWheelDirection(t *testing.T) {
	x, y := normalizedWheel(1.5, -2.5, sdl.MOUSEWHEEL_NORMAL)
	if x != 1.5 || y != -2.5 {
		t.Fatalf("normal wheel = (%v, %v), want (1.5, -2.5)", x, y)
	}
	x, y = normalizedWheel(1.5, -2.5, sdl.MOUSEWHEEL_FLIPPED)
	if x != -1.5 || y != 2.5 {
		t.Fatalf("flipped wheel = (%v, %v), want (-1.5, 2.5)", x, y)
	}
}

func TestHandleAccumulatesWheelAndEndFrameResetsIt(t *testing.T) {
	state := &State{pointer: claygo.Vector2{X: -1, Y: -1}}
	wheelEvent := func(x, y, mouseX, mouseY float32, direction sdl.MouseWheelDirection) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseWheelEvent)(unsafe.Pointer(&event)) = sdl.MouseWheelEvent{
			Type: sdl.EVENT_MOUSE_WHEEL, X: x, Y: y, MouseX: mouseX, MouseY: mouseY, Direction: direction,
		}
		return event
	}
	first := wheelEvent(1, -2, 40, 50, sdl.MOUSEWHEEL_NORMAL)
	if quit, dirty := state.Handle(&first); quit || !dirty {
		t.Fatalf("first wheel = quit %v dirty %v", quit, dirty)
	}
	second := wheelEvent(0.5, -1, 41, 51, sdl.MOUSEWHEEL_FLIPPED)
	if quit, dirty := state.Handle(&second); quit || !dirty {
		t.Fatalf("second wheel = quit %v dirty %v", quit, dirty)
	}
	if got := state.ScrollDelta(); got.X != 0.5 || got.Y != -1 {
		t.Fatalf("accumulated wheel = %#v, want (0.5, -1)", got)
	}
	if got := state.Pointer(); got.X != 41 || got.Y != 51 {
		t.Fatalf("wheel pointer = %#v", got)
	}
	state.EndFrame()
	if got := state.ScrollDelta(); got != (claygo.Vector2{}) {
		t.Fatalf("wheel survived EndFrame: %#v", got)
	}
}

func TestCompositionPersistsAcrossUnrelatedFrames(t *testing.T) {
	state := &State{composition: "にゅ"}
	state.EndFrame()
	if got := state.Composition(); got != "にゅ" {
		t.Fatalf("composition after EndFrame = %q", got)
	}
	state.composition = ""
	state.EndFrame()
	if got := state.Composition(); got != "" {
		t.Fatalf("cleared composition returned as %q", got)
	}
}

func TestHandlePreservesTextAndModifiedKeyOrder(t *testing.T) {
	state := &State{}
	key := func(code sdl.Keycode, mod sdl.Keymod) sdl.Event {
		var event sdl.Event
		*(*sdl.KeyboardEvent)(unsafe.Pointer(&event)) = sdl.KeyboardEvent{
			Type: sdl.EVENT_KEY_DOWN, Key: code, Mod: mod, Repeat: true,
		}
		return event
	}
	text := func(value string) sdl.Event {
		type rawTextInputEvent struct {
			Type      sdl.EventType
			Reserved  uint32
			Timestamp uint64
			WindowID  sdl.WindowID
			Text      *byte
		}
		encoded := append([]byte(value), 0)
		var event sdl.Event
		*(*rawTextInputEvent)(unsafe.Pointer(&event)) = rawTextInputEvent{
			Type: sdl.EVENT_TEXT_INPUT, Text: &encoded[0],
		}
		// Handle must clone the C string before encoded goes out of scope.
		state.Handle(&event)
		return event
	}
	left := key(sdl.K_LEFT, sdl.KMOD_CTRL|sdl.KMOD_SHIFT)
	state.Handle(&left)
	_ = text("東京")
	backspace := key(sdl.K_BACKSPACE, sdl.KMOD_NONE)
	state.Handle(&backspace)

	state.Handle(&backspace)

	got := state.Events()
	if len(got) != 4 || got[0].Kind != FrameEventKey || got[0].Key != sdl.K_LEFT ||
		got[0].Mod != sdl.KMOD_CTRL|sdl.KMOD_SHIFT || !got[0].Repeat ||
		got[1].Kind != FrameEventText || got[1].Text != "東京" ||
		got[2].Kind != FrameEventKey || got[2].Key != sdl.K_BACKSPACE {
		t.Fatalf("ordered events = %#v", got)
	}
	if count := state.KeyPressCount(sdl.K_BACKSPACE); count != 2 {
		t.Fatalf("KeyPressCount(backspace) = %d, want both repeats", count)
	}

	// The input method committed the text after the chord, so a shortcut
	// that took the chord leaves it, and the backspaces.
	state.Consume(got[0])
	rest := state.Events()
	if len(rest) != 3 || rest[0].Text != "東京" || rest[1].Key != sdl.K_BACKSPACE {
		t.Fatalf("events after Consume = %#v", rest)
	}
	if state.KeyPressed(sdl.K_LEFT) || state.Text() != "東京" || state.KeyPressCount(sdl.K_BACKSPACE) != 2 {
		t.Fatalf("after Consume: left %v, text %q", state.KeyPressed(sdl.K_LEFT), state.Text())
	}
	if len(got) != 4 || got[0].Key != sdl.K_LEFT {
		t.Fatalf("Consume changed a slice already returned: %#v", got)
	}
	// A key that typed takes its text with it: the F of Ctrl+K F.
	f := key(sdl.K_F, sdl.KMOD_NONE)
	state.Handle(&f)
	_ = text("f")
	typed := state.Events()
	if text, typedToo := state.Consume(typed[len(typed)-2]); !typedToo || text.Text != "f" {
		t.Fatalf("consuming f took %q, %v; want the f it typed", text.Text, typedToo)
	}
	if state.Text() != "東京" || state.KeyPressed(sdl.K_F) {
		t.Fatalf("after consuming f: text %q, f %v", state.Text(), state.KeyPressed(sdl.K_F))
	}

	state.EndFrame()
	if len(state.Events()) != 0 {
		t.Fatalf("events survived EndFrame: %#v", state.Events())
	}
	state.Handle(&backspace)
	state.Consume(got[0])
	if !state.KeyPressed(sdl.K_BACKSPACE) {
		t.Fatal("an event of an earlier frame consumed one of this frame's")
	}
}

func TestMotionDuringDragMarksDirtyAndKeepsDragging(t *testing.T) {
	state := &State{pointer: claygo.Vector2{X: -1, Y: -1}}
	motion := func(x, y float32) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{
			Type: sdl.EVENT_MOUSE_MOTION, X: x, Y: y,
		}
		return event
	}
	event := motion(10, 10)
	if _, dirty := state.Handle(&event); dirty {
		t.Fatal("hover-neutral motion without a drag reported dirty")
	}
	state.down, state.armed = true, "scrollbar"
	event = motion(10, 40)
	if _, dirty := state.Handle(&event); !dirty {
		t.Fatal("motion during an active drag did not report dirty")
	}
	if !state.Dragging("scrollbar") || state.Pressed("scrollbar") {
		t.Fatalf("mid-drag state: Dragging=%v Pressed=%v, want true/false",
			state.Dragging("scrollbar"), state.Pressed("scrollbar"))
	}
	var event2 sdl.Event
	*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event2)) = sdl.MouseButtonEvent{
		Type: sdl.EVENT_MOUSE_BUTTON_UP, Button: uint8(sdl.BUTTON_LEFT), X: 10, Y: 40,
	}
	state.Handle(&event2)
	if state.Dragging("scrollbar") {
		t.Fatal("Dragging survived button release")
	}
}

func TestStationaryClickTracksMaximumMovementAcrossFrames(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	state.Register("target")
	claygo.BoxID(clay, "target", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
		Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60),
	}}}, nil)
	clay.EndLayout(0)
	state.EndFrame()

	mouseButton := func(kind sdl.EventType, x, y float32) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{
			Type: kind, Button: uint8(sdl.BUTTON_LEFT), X: x, Y: y,
		}
		return event
	}
	motion := func(x, y float32) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{
			Type: sdl.EVENT_MOUSE_MOTION, X: x, Y: y,
		}
		return event
	}

	down := mouseButton(sdl.EVENT_MOUSE_BUTTON_DOWN, 20, 20)
	state.Handle(&down)
	away := motion(150, 20)
	state.Handle(&away)
	// EndFrame must retain maximum travel while the press is active.
	state.BeginFrame()
	clay.BeginLayout()
	state.Register("target")
	claygo.BoxID(clay, "target", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
		Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60),
	}}}, nil)
	clay.EndLayout(0)
	state.EndFrame()
	back := motion(20, 20)
	state.Handle(&back)
	up := mouseButton(sdl.EVENT_MOUSE_BUTTON_UP, 20, 20)
	state.Handle(&up)
	if !state.Clicked("target") {
		t.Fatal("returning to the armed target did not produce a click")
	}
	if state.StationaryClicked("target") {
		t.Fatal("a drag away and back was classified as stationary")
	}
}

func TestSecondaryClickUsesRegisteredHitTargetAndResets(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	state.Register("target")
	claygo.BoxID(clay, "target", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
		Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60),
	}}}, nil)
	clay.EndLayout(0)
	state.EndFrame()

	mouse := func(eventType sdl.EventType) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{
			Type: eventType, Button: uint8(sdl.BUTTON_RIGHT), X: 20, Y: 20,
		}
		return event
	}
	down := mouse(sdl.EVENT_MOUSE_BUTTON_DOWN)
	state.Handle(&down)
	up := mouse(sdl.EVENT_MOUSE_BUTTON_UP)
	state.Handle(&up)
	if !state.SecondaryClicked("target") || state.Clicked("target") {
		t.Fatalf("secondary click = %v, primary click = %v", state.SecondaryClicked("target"), state.Clicked("target"))
	}
	state.EndFrame()
	if state.SecondaryClicked("target") {
		t.Fatal("secondary click survived EndFrame")
	}
}

// A secondary press reports where it went down, and its release reports
// what it was let go over even when that is another element, as a context
// menu opened by the press takes its item from the release.
func TestSecondaryPressAndReleaseReportTheirTargets(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	for _, id := range []string{"tab", "item"} {
		state.Register(id)
		claygo.BoxID(clay, id, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60),
		}}}, nil)
	}
	clay.EndLayout(0)
	state.EndFrame()

	mouse := func(eventType sdl.EventType, x float32) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{
			Type: eventType, Button: uint8(sdl.BUTTON_RIGHT), X: x, Y: 20,
		}
		return event
	}
	down := mouse(sdl.EVENT_MOUSE_BUTTON_DOWN, 20)
	if _, dirty := state.Handle(&down); !dirty {
		t.Fatal("a secondary press on an element asks for no frame")
	}
	at, pressed := state.SecondaryPressPoint("tab")
	if !pressed || at != (claygo.Vector2{X: 20, Y: 20}) || state.SecondaryReleased("tab") {
		t.Fatalf("press on tab = %v at %v, released = %v", pressed, at, state.SecondaryReleased("tab"))
	}
	state.EndFrame()
	if _, pressed := state.SecondaryPressPoint("tab"); pressed {
		t.Fatal("the secondary press survived EndFrame")
	}
	up := mouse(sdl.EVENT_MOUSE_BUTTON_UP, 120)
	if _, dirty := state.Handle(&up); !dirty {
		t.Fatal("a secondary release over an element asks for no frame")
	}
	if !state.SecondaryReleased("item") || state.SecondaryClicked("item") || state.SecondaryClicked("tab") {
		t.Fatalf("released over item = %v, clicked item = %v, clicked tab = %v",
			state.SecondaryReleased("item"), state.SecondaryClicked("item"), state.SecondaryClicked("tab"))
	}
	state.EndFrame()
	if state.SecondaryReleased("item") {
		t.Fatal("the secondary release survived EndFrame")
	}
}

func TestClickPreservesModifiersFromButtonDown(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	state.Register("target")
	claygo.BoxID(clay, "target", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
		Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60),
	}}}, nil)
	clay.EndLayout(0)
	state.EndFrame()

	var keyDown sdl.Event
	*(*sdl.KeyboardEvent)(unsafe.Pointer(&keyDown)) = sdl.KeyboardEvent{
		Type: sdl.EVENT_KEY_DOWN, Key: sdl.K_LCTRL, Mod: sdl.KMOD_CTRL,
	}
	state.Handle(&keyDown)
	var mouseDown sdl.Event
	*(*sdl.MouseButtonEvent)(unsafe.Pointer(&mouseDown)) = sdl.MouseButtonEvent{
		Type: sdl.EVENT_MOUSE_BUTTON_DOWN, Button: uint8(sdl.BUTTON_LEFT), X: 20, Y: 20,
	}
	state.Handle(&mouseDown)
	var keyUp sdl.Event
	*(*sdl.KeyboardEvent)(unsafe.Pointer(&keyUp)) = sdl.KeyboardEvent{
		Type: sdl.EVENT_KEY_UP, Key: sdl.K_LCTRL, Mod: sdl.KMOD_NONE,
	}
	state.Handle(&keyUp)
	var mouseUp sdl.Event
	*(*sdl.MouseButtonEvent)(unsafe.Pointer(&mouseUp)) = sdl.MouseButtonEvent{
		Type: sdl.EVENT_MOUSE_BUTTON_UP, Button: uint8(sdl.BUTTON_LEFT), X: 20, Y: 20,
	}
	state.Handle(&mouseUp)
	if got := state.ClickModifiers("target"); got != sdl.KMOD_CTRL {
		t.Fatalf("click modifiers = %#x, want Ctrl", got)
	}
	state.EndFrame()
	if got := state.ClickModifiers("target"); got != sdl.KMOD_NONE {
		t.Fatalf("click modifiers survived EndFrame: %#x", got)
	}
}

func TestMouseDownResyncsModifiersAfterFocusGain(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	currentModifiers := sdl.KMOD_NONE
	state := NewWithModifierSource(clay, func() sdl.Keymod { return currentModifiers })
	state.BeginFrame()
	clay.BeginLayout()
	state.Register("target")
	claygo.BoxID(clay, "target", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
		Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60),
	}}}, nil)
	clay.EndLayout(0)
	state.EndFrame()

	focus := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_GAINED}
	state.Handle(&focus)
	currentModifiers = sdl.KMOD_CTRL
	mouse := func(eventType sdl.EventType) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{
			Type: eventType, Button: uint8(sdl.BUTTON_LEFT), X: 20, Y: 20,
		}
		return event
	}
	down := mouse(sdl.EVENT_MOUSE_BUTTON_DOWN)
	state.Handle(&down)
	up := mouse(sdl.EVENT_MOUSE_BUTTON_UP)
	state.Handle(&up)
	if got := state.ClickModifiers("target"); got != sdl.KMOD_CTRL {
		t.Fatalf("focus-resynced click modifiers = %#x, want Ctrl", got)
	}
}

func TestHitTestingUsesLayoutSpaceUnderAUIScale(t *testing.T) {
	const scale = 1.4
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 200}, claygo.ErrorHandler{})
	state := New(clay)
	state.SetScale(scale)
	state.BeginFrame()
	clay.BeginLayout()
	claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{
		Sizing:          claygo.Sizing{Width: claygo.SizingFixed(200), Height: claygo.SizingFixed(200)},
		LayoutDirection: claygo.TopToBottom,
	}}, func() {
		for _, id := range []string{"first", "second"} {
			state.Register(id)
			claygo.BoxID(clay, id, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
				Width: claygo.SizingFixed(200), Height: claygo.SizingFixed(50),
			}}}, nil)
		}
	})
	clay.EndLayout(0)
	state.EndFrame()

	// "second" spans layout rows 50..100, so it sits at window rows 70..140.
	motion := func(x, y float32) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{
			Type: sdl.EVENT_MOUSE_MOTION, X: x, Y: y,
		}
		return event
	}
	overSecond := motion(140, 105)
	state.Handle(&overSecond)
	if !state.Hovered("second") {
		t.Fatalf("window y=105 hovered %q, want \"second\"", state.hovered)
	}
	if pointer := state.Pointer(); pointer.X != 100 || pointer.Y != 75 {
		t.Fatalf("pointer = %#v, want layout (100, 75)", pointer)
	}

	overFirst := motion(140, 35)
	state.Handle(&overFirst)
	if !state.Hovered("first") {
		t.Fatalf("window y=35 hovered %q, want \"first\"", state.hovered)
	}

	below := motion(140, 190)
	state.Handle(&below)
	if state.hovered != "" {
		t.Fatalf("window y=190 hovered %q, want nothing", state.hovered)
	}
}

func TestHitTestingRespectsClipBounds(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	claygo.BoxID(clay, "viewport", claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:  claygo.Sizing{Width: claygo.SizingFixed(50), Height: claygo.SizingFixed(50)},
			Padding: claygo.Padding{Left: 40},
		},
		Clip: claygo.ClipElementConfig{Horizontal: true, Vertical: true},
	}, func() {
		state.Register("partially-clipped")
		claygo.BoxID(clay, "partially-clipped", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingFixed(30), Height: claygo.SizingFixed(20),
		}}}, nil)
	})
	clay.EndLayout(0)
	state.EndFrame()

	motion := func(x, y float32) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{
			Type: sdl.EVENT_MOUSE_MOTION, X: x, Y: y,
		}
		return event
	}
	visible := motion(45, 10)
	state.Handle(&visible)
	if !state.Hovered("partially-clipped") {
		t.Fatal("visible portion of clipped child was not interactive")
	}

	hidden := motion(60, 10)
	state.Handle(&hidden)
	if state.Hovered("partially-clipped") {
		t.Fatal("child remained interactive outside its clip ancestor")
	}
}

func TestFollowPointerRedrawsMotionUntilAFrameStopsAsking(t *testing.T) {
	state := &State{pointer: claygo.Vector2{X: -1, Y: -1}}
	motion := func(x, y float32) sdl.Event {
		var event sdl.Event
		*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{
			Type: sdl.EVENT_MOUSE_MOTION, X: x, Y: y,
		}
		return event
	}
	event := motion(10, 10)
	if _, dirty := state.Handle(&event); dirty {
		t.Fatal("hover-neutral motion reported dirty without pointer-anchored UI")
	}

	state.BeginFrame()
	state.FollowPointer()
	state.EndFrame()
	event = motion(12, 14)
	if _, dirty := state.Handle(&event); !dirty {
		t.Fatal("motion did not redraw while a tooltip follows the pointer")
	}

	state.BeginFrame()
	state.EndFrame()
	event = motion(14, 18)
	if _, dirty := state.Handle(&event); dirty {
		t.Fatal("motion kept redrawing after the tooltip disappeared")
	}
}

func TestFocusLossIsVisibleForOneFrame(t *testing.T) {
	state := New(nil)
	var event sdl.Event
	event.Type = sdl.EVENT_WINDOW_FOCUS_LOST
	quit, dirty := state.Handle(&event)
	if quit || !dirty || !state.FocusLost() {
		t.Fatalf("focus loss: quit=%v dirty=%v lost=%v", quit, dirty, state.FocusLost())
	}
	state.BeginFrame()
	state.EndFrame()
	if state.FocusLost() {
		t.Fatal("focus loss outlived the frame")
	}
}

func TestClippedRegistrationsNeedToOverlapTheirClip(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	state.RegisterClipped("shown", "list")
	state.RegisterClipped("scrolled-out", "list")
	state.RegisterClipped("unmeasured", "list")
	state.Register("free")
	claygo.BoxID(clay, "list", claygo.Decl{
		Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(50)}},
		Clip:   claygo.ClipElementConfig{Vertical: true, ChildOffset: claygo.Vector2{Y: -60}},
	}, func() {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(200)}, LayoutDirection: claygo.TopToBottom}}, func() {
			row := claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(40)}
			claygo.BoxID(clay, "scrolled-out", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: row}}, nil)
			claygo.BoxID(clay, "shown", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: row}}, nil)
		})
	})
	clay.EndLayout(0)
	state.EndFrame()
	if got := state.Interactive(); len(got) != 3 || got[0] != "shown" || got[1] != "unmeasured" || got[2] != "free" {
		t.Fatalf("interactive = %v, want the visible row, the one never laid out, and the free registration", got)
	}
}

// A registration made inside clipping scopes is confined to every one of
// them: a row inside a list that is itself scrolled out of an outer list
// is not interactive though it overlaps its own list.
func TestScopedRegistrationsAreConfinedToEveryOpenClip(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	state.Register("free")
	// The outer list shows 0..50 of its content scrolled up by 60: the
	// first row is above it, the second shows, the third is a spacer past
	// its edge, and the inner list after that is wholly below it.
	claygo.BoxID(clay, "outer", claygo.Decl{
		Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(50)}},
		Clip:   claygo.ClipElementConfig{Vertical: true, ChildOffset: claygo.Vector2{Y: -60}},
	}, func() {
		state.BeginClip("outer")
		defer state.EndClip()
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(300)}, LayoutDirection: claygo.TopToBottom}}, func() {
			row := claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(40)}
			state.Register("scrolled-out")
			claygo.BoxID(clay, "scrolled-out", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: row}}, nil)
			state.Register("shown")
			claygo.BoxID(clay, "shown", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: row}}, nil)
			claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: row}}, nil)
			claygo.BoxID(clay, "inner", claygo.Decl{
				Layout: claygo.LayoutConfig{Sizing: row},
				Clip:   claygo.ClipElementConfig{Vertical: true},
			}, func() {
				state.BeginClip("inner")
				defer state.EndClip()
				state.Register("inner-row")
				claygo.BoxID(clay, "inner-row", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: row}}, nil)
			})
		})
	})
	state.Register("after")
	clay.EndLayout(0)
	state.EndFrame()
	if got := state.Interactive(); len(got) != 3 || got[0] != "free" || got[1] != "shown" || got[2] != "after" {
		t.Fatalf("interactive = %v, want the free registrations and the row the outer list shows", got)
	}
	if len(state.clips) != 0 {
		t.Fatalf("clip scopes left open after the frame: %v", state.clips)
	}
}

func TestClickTravelStaysInPressCoordinatesAcrossScaleChange(t *testing.T) {
	state := New(nil)
	state.SetCoordinateScale(1.5, 2)
	state.down = true
	state.armed = "target"
	state.pressPoint = claygo.Vector2{X: 90, Y: 80}
	state.pressScaleX, state.pressScaleY = 1.5, 2
	state.movePointer(90, 80, true)
	state.SetCoordinateScale(3, 4)
	state.recordClickTravel()
	if state.clickTravelledSquared != 0 {
		t.Fatalf("stationary pointer became a drag: %v", state.clickTravelledSquared)
	}
	state.movePointer(99, 80, true) // Nine surface units; six original layout units.
	state.recordClickTravel()
	if state.clickTravelledSquared != 36 {
		t.Fatalf("press-coordinate distance = %v", state.clickTravelledSquared)
	}
	state.SetCoordinateScale(1, 1)
	state.recordClickTravel()
	if state.clickTravelledSquared != 36 {
		t.Fatalf("rescaling altered movement history: %v", state.clickTravelledSquared)
	}
}

func TestDetachedTargetHitIsLimitedByEveryClipScope(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 150}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	claygo.BoxID(clay, "outer", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(40)}}, Clip: claygo.ClipElementConfig{Horizontal: true, Vertical: true}}, func() {
		state.BeginClip("outer")
		defer state.EndClip()
		claygo.BoxID(clay, "viewport", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(100)}}, Clip: claygo.ClipElementConfig{Vertical: true}}, func() {
			state.BeginClip("viewport")
			defer state.EndClip()
			state.Register("floating")
			claygo.BoxID(clay, "floating", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(80), Height: claygo.SizingFixed(80)}}, Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, ClipTo: claygo.ClipToAttachedParent, ZIndex: 1}}, nil)
		})
	})
	clay.EndLayout(0)
	state.EndFrame()
	if got := state.movePointer(20, 20, false); got != "floating" {
		t.Fatalf("visible target did not hit: %q", got)
	}
	if got := state.movePointer(20, 60, false); got != "" {
		t.Fatalf("target outside outer clip was hit: %q", got)
	}
}

func TestClipAxesKeepTargetsBeyondTheUnclippedDimensionInteractive(t *testing.T) {
	clay := claygo.Initialize(claygo.CreateArenaWithCapacity(claygo.MinMemorySize()), claygo.Dimensions{Width: 150, Height: 100}, claygo.ErrorHandler{})
	state := New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	claygo.BoxID(clay, "vertical", claygo.Decl{
		Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(50)}},
		Clip:   claygo.ClipElementConfig{Vertical: true},
	}, func() {
		state.BeginClipAxes(claygo.GetElementID("vertical"), false, true)
		defer state.EndClip()
		state.Register("outside-x")
		claygo.BoxID(clay, "outside-x", claygo.Decl{
			Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(30), Height: claygo.SizingFixed(80)}},
			Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, ClipTo: claygo.ClipToAttachedParent, Offset: claygo.Vector2{X: 80}},
		}, nil)
	})
	clay.EndLayout(0)
	state.EndFrame()
	if got := state.Interactive(); len(got) != 1 || got[0] != "outside-x" {
		t.Fatalf("visible target was removed from registration: %v", got)
	}
	if got := state.movePointer(90, 20, false); got != "outside-x" {
		t.Fatalf("visible horizontal overflow lost its hit: %q", got)
	}
	if got := state.movePointer(90, 60, false); got != "" {
		t.Fatalf("vertical overflow remained interactive: %q", got)
	}
}

// Events arrive in batches between frames, and each answer is about the
// event it names, not where the pointer ended up: a press is where the
// button went down, a drag ends where it was let go, a middle click is
// where it landed, and two presses in one batch are a double click.
func TestBatchedPointerEventsKeepTheirPlaces(t *testing.T) {
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: 200, Height: 100}, claygo.ErrorHandler{})
	state := NewWithModifierSource(clay, func() sdl.Keymod { return sdl.KMOD_LSHIFT })
	frame := func() {
		state.BeginFrame()
		clay.BeginLayout()
		for _, id := range []string{"target", "other"} {
			state.Register(id)
			claygo.BoxID(clay, id, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
				Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(100),
			}}}, nil)
		}
		clay.EndLayout(0)
		state.EndFrame()
	}
	button := func(kind sdl.EventType, which sdl.MouseButtonFlags, clicks uint8, x float32) {
		var event sdl.Event
		*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{
			Type: kind, Button: uint8(which), Clicks: clicks, X: x, Y: 50,
		}
		state.Handle(&event)
	}
	move := func(x float32) {
		var event sdl.Event
		*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{Type: sdl.EVENT_MOUSE_MOTION, X: x, Y: 50}
		state.Handle(&event)
	}
	frame()

	// A Shift press, a drag and its release, all before the next frame.
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 10)
	move(60)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 1, 90)
	move(150)
	if pressed, ok := state.PressPoint("target"); !ok || pressed.X != 10 {
		t.Errorf("PressPoint = %v, %v; want where the button went down, 10", pressed, ok)
	}
	if released, ok := state.DragPoint("target"); !ok || released.X != 90 {
		t.Errorf("DragPoint = %v, %v; want where the button came up, 90", released, ok)
	}
	if !state.PressStarted("target") || state.PressModifiers("target")&sdl.KMOD_SHIFT == 0 {
		t.Errorf("the press released in its frame: started %v, modifiers %v", state.PressStarted("target"), state.PressModifiers("target"))
	}
	frame()
	if _, ok := state.DragPoint("target"); ok {
		t.Error("DragPoint outlived the frame of the release")
	}

	// A middle press held while the pointer moves, as to pan, then let go.
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_MIDDLE, 1, 30)
	frame()
	move(80)
	if at, held := state.MiddlePress("target"); !held || at.X != 30 {
		t.Errorf("MiddlePress = %v, %v; want held since 30", at, held)
	}
	if _, held := state.MiddlePress("other"); held {
		t.Error("MiddlePress held on an element it did not go down on")
	}
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_MIDDLE, 1, 80)
	if _, held := state.MiddlePress("target"); held {
		t.Error("MiddlePress held after the release")
	}
	frame()

	// A middle click, then the pointer moves on.
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_MIDDLE, 1, 30)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_MIDDLE, 1, 30)
	move(180)
	if at, ok := state.MiddleClick("target"); !ok || at.X != 30 {
		t.Errorf("MiddleClick = %v, %v; want where it landed, 30", at, ok)
	}
	frame()

	// A double click in one batch.
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 40)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 1, 40)
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 2, 40)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 2, 40)
	if begun := state.PressesBegun("target"); begun != 2 || !state.DoubleClicked("target") {
		t.Errorf("a double click in one batch: %d presses begun, double %v", begun, state.DoubleClicked("target"))
	}
	frame()

	// A drag ends and a click on another element follows in one batch.
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 20)
	frame()
	move(70)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 1, 70)
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 150)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 1, 150)
	pressed, _ := state.PressPoint("target")
	if released, ok := state.DragPoint("target"); !ok || released.X != 70 || pressed.X != 20 {
		t.Errorf("the drag on target ended at %v, %v from %v; want 70 from 20", released, ok, pressed)
	}
	if released, ok := state.DragPoint("other"); !ok || released.X != 150 || !state.Clicked("other") {
		t.Errorf("the click on other ended at %v, %v, clicked %v; want 150", released, ok, state.Clicked("other"))
	}
	if state.PressStarted("target") || !state.PressStarted("other") {
		t.Errorf("presses begun in the batch: target %v, other %v; want other alone", state.PressStarted("target"), state.PressStarted("other"))
	}
	frame()

	// A double click, then a click elsewhere, in one batch.
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 30)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 1, 30)
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 2, 30)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 2, 30)
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 150)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 1, 150)
	if begun, clicks := state.PressesBegun("target"), state.ClickCount("target"); begun != 2 || clicks != 2 {
		t.Errorf("a double click before a click elsewhere: %d presses begun, click count %d", begun, clicks)
	}
	frame()

	// A click, then a press held elsewhere, in one batch.
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 30)
	button(sdl.EVENT_MOUSE_BUTTON_UP, sdl.BUTTON_LEFT, 1, 30)
	button(sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.BUTTON_LEFT, 1, 150)
	if !state.PressStarted("target") || !state.PressStarted("other") || !state.Dragging("other") || state.PressModifiers("target")&sdl.KMOD_SHIFT == 0 {
		t.Errorf("a click then a held press: started target %v, other %v; the click's modifiers %v", state.PressStarted("target"), state.PressStarted("other"), state.PressModifiers("target"))
	}
}

// A withdrawal takes back a primary selection only while it is the latest
// this state wrote: one written since, even of the same text by another
// field, stays.
func TestWithdrawingThePrimarySelectionSparesALaterOne(t *testing.T) {
	state := New(nil)
	primary := ""
	state.SetClipboard(Clipboard{
		WritePrimary: func(text string) error { primary = text; return nil },
		WithdrawPrimary: func(text string) error {
			if primary == text {
				primary = ""
			}
			return nil
		},
	})
	_ = state.WritePrimarySelection("foo")
	first := state.PrimaryWrites()
	_ = state.WritePrimarySelection("foo")
	if _ = state.WithdrawPrimarySelection("foo", first); primary != "foo" {
		t.Fatal("an earlier write's withdrawal cleared a later selection of the same text")
	}
	if _ = state.WithdrawPrimarySelection("foo", state.PrimaryWrites()); primary != "" {
		t.Fatalf("the latest write's withdrawal left %q", primary)
	}
}
