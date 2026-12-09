package runtime

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

// canvasApp closes visually over several frames while its focus request drops
// immediately. This deliberately keeps visual progress independent of the gate.
type canvasApp struct {
	open     bool
	height   float32
	reserved int
	edge     DockEdge
	frames   int
	lost     int
}

func (a *canvasApp) Layout(f *Frame) {
	a.frames++
	if f.Input.FocusLost() {
		a.lost++
	}
	if a.open {
		a.height = 80
	} else if a.height > 12 {
		a.height = max(a.height-20, 12)
		f.RequestFrame()
	}
	f.Clay.OpenElementWithID(claygo.GetElementID("shape"))
	f.Clay.ConfigureOpenElement(claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(max(a.height, 12))}}, BackgroundColor: claygo.RGBA(20, 40, 200, 255)})
	f.Clay.CloseElement()
	f.SetCanvas(CanvasRequest{Edge: a.edge, Reserved: a.reserved, Keyboard: a.open, InputElements: []string{"shape"}, VisibleElements: []string{"shape"}})
}

func canvasScreen(t *testing.T, app *canvasApp, warnings *bytes.Buffer) *Virtual {
	t.Helper()
	requireHeadless(t)
	return newTestScreen(t, Options{Surface: SurfaceCanvas, Width: 320, Height: 12, Canvas: CanvasOptions{Reserved: 12}}, app, VirtualOptions{OutputWidth: 320, OutputHeight: 200, Warnings: warnings})
}

func drawCanvas(t *testing.T, v *Virtual) {
	t.Helper()
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
}

func advanceCanvas(t *testing.T, v *Virtual, d time.Duration) {
	t.Helper()
	if err := v.Advance(d); err != nil {
		t.Fatal(err)
	}
}

func TestCanvasCloseKeepsAnimatingWhileKeysHoldFocus(t *testing.T) {
	var warnings bytes.Buffer
	app := &canvasApp{open: true, reserved: 12}
	v := canvasScreen(t, app, &warnings)
	drawCanvas(t, v)
	if !v.Focused() {
		t.Fatal("opening did not acquire focus")
	}
	v.KeyDown(sdl.K_ESCAPE, 0)
	app.open = false
	drawCanvas(t, v)
	if !v.Focused() || !v.CanvasFrame().Input.Full || !v.Animating() {
		t.Fatal("held close must remain modal and continue drawing")
	}
	advanceCanvas(t, v, 300*time.Millisecond)
	if app.height != 12 || v.Animating() || !v.Focused() {
		t.Fatalf("close height=%v animating=%v focus=%v", app.height, v.Animating(), v.Focused())
	}
	frame := v.CanvasFrame()
	if len(frame.Visible.Rects) != 1 || frame.Visible.Rects[0].Height != 12 {
		t.Fatalf("closed visible region = %+v", frame.Visible)
	}
	if alpha := v.Pixels()[(40*320+50)*4+3]; alpha != 0 {
		t.Fatalf("closed card retained alpha %d", alpha)
	}
	count := v.Frames()
	advanceCanvas(t, v, 300*time.Millisecond)
	if v.Frames() != count {
		t.Fatal("waiting for release must not continuously redraw a settled canvas")
	}
	v.KeyUp(sdl.K_ESCAPE, 0)
	advanceCanvas(t, v, DefaultFrameInterval)
	if v.Focused() || v.CanvasFrame().Input.Full || v.Done() {
		t.Fatal("release must compact input and release focus without destroying the canvas")
	}
	if w, h := v.Size(); w != 320 || h != 200 {
		t.Fatalf("canvas resized to %dx%d", w, h)
	}
	if warnings.Len() != 0 || len(v.Violations()) != 0 {
		t.Fatalf("warnings=%s violations=%v", warnings.String(), v.Violations())
	}
}

func TestCanvasReopenCancelsPendingRelease(t *testing.T) {
	var warnings bytes.Buffer
	app := &canvasApp{open: true, reserved: 12}
	v := canvasScreen(t, app, &warnings)
	drawCanvas(t, v)
	v.KeyDown(sdl.K_ESCAPE, 0)
	app.open = false
	drawCanvas(t, v)
	app.open = true
	drawCanvas(t, v)
	v.KeyUp(sdl.K_ESCAPE, 0)
	advanceCanvas(t, v, keyboardHoldFailSafe+DefaultFrameInterval)
	if !v.Focused() || v.session.grabGate.armed || warnings.Len() != 0 {
		t.Fatalf("reopen lost focus or left deadline: focused=%v gate=%+v warnings=%s", v.Focused(), v.session.grabGate, warnings.String())
	}
	app.open = false
	drawCanvas(t, v)
	if v.Focused() || len(v.Violations()) != 0 {
		t.Fatal("later close did not release cleanly")
	}
}

func TestCanvasCanceledGrabDoesNotFightCompositor(t *testing.T) {
	var warnings bytes.Buffer
	app := &canvasApp{open: true}
	v := canvasScreen(t, app, &warnings)
	drawCanvas(t, v)
	v.Blur()
	drawCanvas(t, v)
	drawCanvas(t, v)
	if v.Focused() || app.lost == 0 {
		t.Fatal("canceled grab reacquired, or application missed focus loss")
	}
	// The application must acknowledge closure before a new open may grab.
	app.open = false
	drawCanvas(t, v)
	app.open = true
	drawCanvas(t, v)
	if !v.Focused() {
		t.Fatal("a new open after cancellation did not acquire focus")
	}
}

func TestCanvasReleaseFailSafeWarnsOnce(t *testing.T) {
	var warnings bytes.Buffer
	app := &canvasApp{open: true}
	v := canvasScreen(t, app, &warnings)
	drawCanvas(t, v)
	v.KeyDown(sdl.K_ESCAPE, 0)
	app.open = false
	drawCanvas(t, v)
	advanceCanvas(t, v, keyboardHoldFailSafe+DefaultFrameInterval)
	if v.Focused() || strings.Count(warnings.String(), "keys still down") != 1 || len(v.Violations()) != 1 {
		t.Fatalf("focused=%v warnings=%s violations=%v", v.Focused(), warnings.String(), v.Violations())
	}
	advanceCanvas(t, v, time.Second)
	if strings.Count(warnings.String(), "keys still down") != 1 {
		t.Fatal("fail-safe repeatedly warned")
	}
}

func TestCanvasInheritedShortcutDoesNotDelayRelease(t *testing.T) {
	var warnings bytes.Buffer
	app := &canvasApp{}
	v := canvasScreen(t, app, &warnings)
	drawCanvas(t, v)
	v.KeyDown(sdl.K_LGUI, sdl.KMOD_GUI)
	app.open = true
	drawCanvas(t, v)
	app.open = false
	drawCanvas(t, v)
	if v.Focused() || len(v.Violations()) != 0 {
		t.Fatal("inherited launch modifier delayed or violated release")
	}
}

func TestCanvasRegionsResolveTheCurrentLayoutAndScaleWithoutResize(t *testing.T) {
	requireHeadless(t)
	width := float32(21.5)
	app := &scriptedApp{layout: func(f *Frame) {
		f.Clay.OpenElementWithID(claygo.GetElementID("moving"))
		f.Clay.ConfigureOpenElement(claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(width), Height: claygo.SizingFixed(10.5)}}, BackgroundColor: claygo.RGBA(200, 30, 30, 255)})
		f.Clay.CloseElement()
		f.SetCanvas(CanvasRequest{Edge: DockBottom, Reserved: 17, InputElements: []string{"moving"}, VisibleElements: []string{"moving"}})
	}}
	v := newTestScreen(t, Options{Surface: SurfaceCanvas, Width: 100, Scale: 1.5}, app, VirtualOptions{OutputWidth: 100, OutputHeight: 80})
	drawCanvas(t, v)
	if got := v.CanvasFrame(); got.Edge != DockBottom || got.Reserved != 26 || !slices.Equal(got.Input.Rects, []Rect{{Width: 33, Height: 16}}) {
		t.Fatalf("initial metadata = %+v", got)
	}
	width = 40.5
	drawCanvas(t, v)
	if got := v.CanvasFrame(); !slices.Equal(got.Input.Rects, []Rect{{Width: 61, Height: 16}}) || !slices.Equal(got.Input.Rects, got.Visible.Rects) {
		t.Fatalf("metadata lagged current layout = %+v", got)
	}
	if w, h := v.Size(); w != 150 || h != 120 {
		t.Fatalf("canvas changed size: %dx%d", w, h)
	}
	if got := resolveRegion(Region{Rects: []Rect{{X: -2, Y: -3, Width: 7, Height: 8}, {X: 99, Y: 79, Width: 9, Height: 9}}}, nil, nil, 100, 80, 2, 3); !slices.Equal(got.Rects, []Rect{{Width: 10, Height: 15}, {X: 198, Y: 237, Width: 2, Height: 3}}) {
		t.Fatalf("clipping/scaling = %+v", got)
	}
}

func TestFrameCanvasRequestOwnsItsRegionSlices(t *testing.T) {
	request := CanvasRequest{Input: Region{Rects: []Rect{{Width: 10, Height: 10}}}, VisibleElements: []string{"shape"}}
	f := Frame{}
	f.SetCanvas(request)
	request.Input.Rects[0].Width = 99
	request.VisibleElements[0] = "changed"
	got := f.Canvas()
	got.Input.Rects[0].Width = 88
	if f.Canvas().Input.Rects[0].Width != 10 || f.Canvas().VisibleElements[0] != "shape" {
		t.Fatal("caller mutation changed a stored frame request")
	}
}

// Geometry metadata must stay paired with the picture at a scale change;
// the scale request affects the next frame, never the already drawn buffer.
func TestCanvasLiveScaleUsesItsRenderedCoordinateSpace(t *testing.T) {
	requireHeadless(t)
	requested := float32(1)
	app := &scriptedApp{layout: func(f *Frame) {
		f.Clay.OpenElementWithID(claygo.GetElementID("button"))
		f.Clay.ConfigureOpenElement(claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(20)}}})
		f.Clay.CloseElement()
		f.Input.Register("button")
		f.SetCanvas(CanvasRequest{Reserved: 20, InputElements: []string{"button"}})
		f.SetScale(requested)
	}}
	v := newTestScreen(t, Options{Surface: SurfaceCanvas, Width: 101}, app, VirtualOptions{OutputWidth: 101, OutputHeight: 81})
	drawCanvas(t, v)
	requested = 1.5
	drawCanvas(t, v)
	if got := v.CanvasFrame(); got.Reserved != 20 || got.Input.Rects[0].Width != 40 {
		t.Fatalf("scale changed metadata before the picture: %+v", got)
	}
	drawCanvas(t, v)
	got := v.CanvasFrame()
	// 101 surface units render 67 layout columns; 81 renders 54 rows.
	if got.Reserved != 30 || got.Input.Rects[0].Width != 61 || got.Input.Rects[0].Height != 30 {
		t.Fatalf("scaled metadata = %+v", got)
	}
	v.MoveTo(39.9, 19.9)
	if !v.Hovered("button") {
		t.Fatal("pointer failed to hit the scaled button near its edge")
	}
	p := v.Input().Pointer()
	if p.X < 39.89 || p.X > 39.91 || p.Y < 19.89 || p.Y > 19.91 {
		t.Fatalf("pointer coordinate differs from rendered space: %+v", p)
	}
	if w, h := v.Size(); w != 101 || h != 81 {
		t.Fatalf("scale resized canvas: %dx%d", w, h)
	}
	if w, h := v.OutputSize(); w < 67.3 || w > 67.4 || h != 54 {
		t.Fatalf("scaled output = %v x %v", w, h)
	}
}
