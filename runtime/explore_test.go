package runtime

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

// boxesApp registers two boxes and counts what reaches them.
type boxesApp struct {
	clicks, hovers int
}

func (a *boxesApp) Layout(frame *Frame) {
	for _, id := range []string{"left", "right"} {
		frame.Input.Register(id)
		if frame.Input.Clicked(id) {
			a.clicks++
		}
		if frame.Input.Hovered(id) {
			a.hovers++
		}
		frame.Clay.OpenElementWithID(claygo.GetElementID(id))
		frame.Clay.ConfigureOpenElement(claygo.Decl{
			Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(30)}},
		})
		frame.Clay.CloseElement()
	}
}

func TestExploreIsReproducibleAndReachesElements(t *testing.T) {
	requireHeadless(t)
	walk := func() (string, *boxesApp, []Record) {
		app := &boxesApp{}
		v := newTestScreen(t, Options{Width: 200, Height: 80, Surface: SurfaceOverlay}, app, VirtualOptions{})
		var log bytes.Buffer
		steps, err := Explore(v, ExploreOptions{Seed: 7, Steps: 60, Log: &log})
		if err != nil {
			t.Fatal(err)
		}
		if steps != 60 {
			t.Fatalf("steps = %d, want 60", steps)
		}
		return log.String(), app, v.Actions()
	}
	first, app, actions := walk()
	second, _, _ := walk()
	if first != second {
		t.Fatalf("the same seed produced different walks:\n%s\n---\n%s", first, second)
	}
	if app.clicks == 0 || app.hovers == 0 {
		t.Fatalf("the walk reached no element: clicks %d hovers %d\n%s", app.clicks, app.hovers, first)
	}
	if len(actions) == 0 {
		t.Fatal("no actions were logged for replay")
	}
	for _, kind := range []string{"hover", "click", "key", "type"} {
		if !strings.Contains(first, kind) {
			t.Errorf("the walk never did %q:\n%s", kind, first)
		}
	}
}

func TestExploreReportsTheFailingStepAndStopsOnQuit(t *testing.T) {
	requireHeadless(t)
	app := &boxesApp{}
	v := newTestScreen(t, Options{Width: 200, Height: 80, Surface: SurfaceOverlay}, app, VirtualOptions{})
	failure := errors.New("box invariant broken")
	calls := 0
	steps, err := Explore(v, ExploreOptions{Seed: 3, Steps: 20, Check: func(*Virtual) error {
		calls++
		if calls == 4 {
			return failure
		}
		return nil
	}})
	if !errors.Is(err, failure) || steps != 4 || !strings.Contains(err.Error(), "seed 3 step 4") {
		t.Fatalf("steps %d err %v", steps, err)
	}

	quitter := quitOnCancel(false)
	v = newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitter, VirtualOptions{})
	steps, err = Explore(v, ExploreOptions{Seed: 1, Steps: 200, Keys: []sdl.Keycode{sdl.K_ESCAPE}})
	if err != nil {
		t.Fatal(err)
	}
	if !v.Done() || steps >= 200 {
		t.Fatalf("a quitting application did not end the walk: done %v steps %d", v.Done(), steps)
	}
}

func TestPointerOutsideTheInputRegionPassesThrough(t *testing.T) {
	requireHeadless(t)
	// A dock whose input region is a 100-wide island at the left.
	app := &scriptedApp{layout: func(frame *Frame) {
		frame.Input.Register("island")
		frame.Clay.OpenElementWithID(claygo.GetElementID("island"))
		frame.Clay.ConfigureOpenElement(claygo.Decl{
			Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(40)}},
		})
		frame.Clay.CloseElement()
		frame.SetCanvas(CanvasRequest{Reserved: 40, InputElements: []string{"island"}})
	}}
	v := newTestScreen(t, Options{Width: 800, Height: 40, Surface: SurfaceCanvas}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.MoveTo(50, 20)
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if !v.Hovered("island") {
		t.Fatal("the pointer inside the input region did not hover the island")
	}
	v.MoveTo(400, 20)
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if v.Hovered("island") || v.Input().Pointer().X >= 0 {
		t.Fatalf("the pointer outside the input region still reaches the surface: hovered %v pointer %v", v.Hovered("island"), v.Input().Pointer())
	}
	v.Click(400, 20)
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if v.Input().Clicked("island") {
		t.Fatal("a click outside the input region reached the island")
	}
}

func TestClickOnAnotherWindowTakesFocusFromAWindow(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceWindow, DismissOnFocusLoss: true}, quitOnCancel(false), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.Click(60, 40)
	if !v.Focused() {
		t.Fatal("a click inside the window took its focus away")
	}
	v.Click(300, 300)
	if v.Focused() || !v.Done() {
		t.Fatalf("a click on another window: focused %v done %v", v.Focused(), v.Done())
	}

	// An exclusive overlay keeps the pointer wherever it is, as Hyprland routes it.
	v = newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay, DismissOnFocusLoss: true}, quitOnCancel(false), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.Click(300, 300)
	if !v.Focused() || v.Done() {
		t.Fatal("a click outside an exclusive overlay took its focus away")
	}
}

// registersApp registers ids and lays out only the ones with a box.
type registersApp struct {
	ids   []string
	boxes map[string]claygo.BoundingBox
	// pressed counts frames in which the box was seen pressed or dragging.
	pressed, dragging int
}

func (a *registersApp) Layout(frame *Frame) {
	for _, id := range a.ids {
		frame.Input.Register(id)
		if frame.Input.Pressed(id) {
			a.pressed++
		}
		if frame.Input.Dragging(id) {
			a.dragging++
		}
		box, ok := a.boxes[id]
		if !ok {
			continue
		}
		frame.Clay.OpenElementWithID(claygo.GetElementID(id))
		frame.Clay.ConfigureOpenElement(claygo.Decl{
			Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(box.Width), Height: claygo.SizingFixed(box.Height)}},
			Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot, Offset: claygo.Vector2{X: box.X, Y: box.Y}},
		})
		frame.Clay.CloseElement()
	}
}

func TestExploreFailsOnAnUnreachableRegistration(t *testing.T) {
	requireHeadless(t)
	for _, c := range []struct {
		name string
		app  *registersApp
		want string
	}{
		{"not laid out", &registersApp{ids: []string{"ghost"}}, "was not laid out"},
		{"zero-sized", &registersApp{ids: []string{"flat"}, boxes: map[string]claygo.BoundingBox{"flat": {Width: 40}}}, "is 40x0"},
	} {
		v := newTestScreen(t, Options{Width: 200, Height: 80, Surface: SurfaceOverlay}, c.app, VirtualOptions{})
		_, err := Explore(v, ExploreOptions{Seed: 1, Steps: 5})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestExploreRejectsRegistrationsOutsideTheSurface(t *testing.T) {
	requireHeadless(t)
	// A box wholly past the right edge, as a row scrolled out of a clipped
	// list would be, registered as if it could be reached.
	app := &registersApp{ids: []string{"away", "edge", "here"}, boxes: map[string]claygo.BoundingBox{
		"away": {X: 500, Y: 10, Width: 40, Height: 30},
		"edge": {X: 180, Y: 70, Width: 40, Height: 30},
		"here": {X: 10, Y: 10, Width: 40, Height: 30},
	}}
	v := newTestScreen(t, Options{Width: 200, Height: 80, Surface: SurfaceOverlay}, app, VirtualOptions{})
	if _, err := Explore(v, ExploreOptions{Seed: 1, Steps: 20}); err == nil || !strings.Contains(err.Error(), `"away"`) || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("an off-surface registration was accepted: %v", err)
	}
	app.ids = []string{"edge", "here"}
	v = newTestScreen(t, Options{Width: 200, Height: 80, Surface: SurfaceOverlay}, app, VirtualOptions{})
	if _, err := Explore(v, ExploreOptions{Seed: 1, Steps: 20}); err != nil {
		t.Fatalf("partly and fully visible boxes were rejected: %v", err)
	}
}

func TestExploreDragsAcrossFrames(t *testing.T) {
	requireHeadless(t)
	app := &registersApp{ids: []string{"wide"}, boxes: map[string]claygo.BoundingBox{"wide": {Width: 200, Height: 80}}}
	v := newTestScreen(t, Options{Width: 200, Height: 80, Surface: SurfaceOverlay}, app, VirtualOptions{})
	var log bytes.Buffer
	if _, err := Explore(v, ExploreOptions{Seed: 2, Steps: 200, Log: &log}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "drag") {
		t.Fatalf("the walk never dragged:\n%s", log.String())
	}
	if app.pressed == 0 || app.dragging == 0 {
		t.Fatalf("the application never saw a press across frames: pressed %d dragging %d", app.pressed, app.dragging)
	}
}
