package runtime

import (
	"testing"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/renderer"
)

func TestFloatingBoxPreservesIntrinsicAndConfiguredSizes(t *testing.T) {
	requireHeadless(t)
	for _, test := range []struct {
		name   string
		sizing claygo.Sizing
	}{
		{"fixed", claygo.Sizing{Width: claygo.SizingFixed(80), Height: claygo.SizingFixed(40)}},
		{"fit", claygo.Sizing{Width: claygo.SizingFit(), Height: claygo.SizingFit()}},
		{"percent", claygo.Sizing{Width: claygo.SizingPercent(.5), Height: claygo.SizingPercent(.5)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			wrapped := false
			app := &scriptedApp{layout: func(frame *Frame) {
				claygo.BoxID(frame.Clay, "parent", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(200), Height: claygo.SizingFixed(100)}}}, func() {
					decl := claygo.Decl{
						Layout:   claygo.LayoutConfig{Sizing: test.sizing, Padding: claygo.PaddingAll(5), ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter}},
						Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, Offset: claygo.Vector2{X: 10, Y: 10}},
					}
					content := func() {
						claygo.BoxID(frame.Clay, "content", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(20)}}}, nil)
					}
					if wrapped {
						frame.FloatingBox("float", decl, content)
					} else {
						claygo.BoxID(frame.Clay, "float", decl, content)
					}
				})
			}}
			v := newTestScreen(t, Options{Width: 240, Height: 160}, app, VirtualOptions{})
			drawCanvas(t, v)
			root := v.session.clay.GetElementData(claygo.GetElementID("float")).BoundingBox
			child := v.session.clay.GetElementData(claygo.GetElementID("content")).BoundingBox
			wrapped = true
			drawCanvas(t, v)
			if got := v.session.clay.GetElementData(claygo.GetElementID("float")).BoundingBox; got != root {
				t.Fatalf("wrapped root = %+v, baseline = %+v", got, root)
			}
			if got := v.session.clay.GetElementData(claygo.GetElementID("content")).BoundingBox; got != child {
				t.Fatalf("wrapped content = %+v, baseline = %+v", got, child)
			}
		})
	}
}

func TestFloatingBoxClipsCurrentFrameMeshAndChildrenWithoutLeakingToSibling(t *testing.T) {
	requireHeadless(t)
	height := float32(30)
	app := &scriptedApp{layout: func(frame *Frame) {
		claygo.BoxID(frame.Clay, "enclosure", claygo.Decl{
			Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(80), Height: claygo.SizingFixed(height)}},
			Clip:   claygo.ClipElementConfig{Horizontal: true, Vertical: true},
		}, func() {
			frame.Input.BeginClip("enclosure")
			defer frame.Input.EndClip()
			claygo.BoxID(frame.Clay, "viewport", claygo.Decl{
				Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(160), Height: claygo.SizingFixed(100)}},
				Clip:   claygo.ClipElementConfig{Vertical: true},
			}, func() {
				frame.Input.BeginClip("viewport")
				defer frame.Input.EndClip()
				frame.FloatingBox("floating", claygo.Decl{
					Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60)}},
					Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, ClipTo: claygo.ClipToAttachedParent, Offset: claygo.Vector2{X: 30}},
					Custom: claygo.CustomElementConfig{CustomData: renderer.Mesh{Vertices: []renderer.MeshVertex{
						{Position: claygo.Vector2{}, Color: claygo.RGBA(255, 0, 0, 255)},
						{Position: claygo.Vector2{X: 1}, Color: claygo.RGBA(255, 0, 0, 255)},
						{Position: claygo.Vector2{Y: 1}, Color: claygo.RGBA(255, 0, 0, 255)},
					}, Indices: []int32{0, 1, 2}}},
				}, func() {
					claygo.Box(frame.Clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(60)}}, BackgroundColor: claygo.RGBA(0, 0, 255, 180)}, nil)
				})
			})
		})
		frame.FloatingBox("sibling", claygo.Decl{
			Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(25), Height: claygo.SizingFixed(25)}},
			Floating:        claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot, Offset: claygo.Vector2{X: 140, Y: 90}, ZIndex: 2},
			BackgroundColor: claygo.RGBA(0, 255, 0, 255),
		}, nil)
	}}
	v := newTestScreen(t, Options{Surface: SurfaceCanvas, Width: 200, Scale: 1.25}, app, VirtualOptions{OutputWidth: 200, OutputHeight: 160})
	alpha := func(x, y int) byte {
		width, _ := v.Size()
		return v.Pixels()[(int(float32(y)*1.25)*width+int(float32(x)*1.25))*4+3]
	}
	drawCanvas(t, v)
	if alpha(40, 20) == 0 || alpha(150, 100) == 0 {
		t.Fatal("visible floating content or independent sibling disappeared")
	}
	if alpha(90, 10) != 0 || alpha(40, 40) != 0 {
		t.Fatal("floating mesh/content escaped the outer enclosure")
	}
	height = 12
	drawCanvas(t, v)
	if alpha(40, 20) != 0 || alpha(40, 8) == 0 || alpha(150, 100) == 0 {
		t.Fatal("shrinking ancestor used stale bounds or altered the sibling")
	}
	if box := v.session.clay.GetElementData(claygo.GetElementID("floating")).BoundingBox; box.Width != 100 || box.Height != 60 {
		t.Fatalf("clipping changed intrinsic content extent: %+v", box)
	}
}

func TestFloatingBoxFiltersFullClipChainBeforeCapture(t *testing.T) {
	requireHeadless(t)
	for _, nested := range []bool{false, true} {
		for _, capture := range []claygo.PointerCaptureMode{claygo.PointerCaptureModeCapture, claygo.PointerCaptureModePassthrough} {
			name := map[bool]string{false: "external-scope", true: "nested-floating-scopes"}[nested] + "/" + map[claygo.PointerCaptureMode]string{claygo.PointerCaptureModeCapture: "capture", claygo.PointerCaptureModePassthrough: "passthrough"}[capture]
			t.Run(name, func(t *testing.T) {
				height := float32(30)
				app := &scriptedApp{layout: func(f *Frame) {
					f.Input.Register("button")
					claygo.BoxID(f.Clay, "button", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(100)}}}, nil)
					// This is an explicit external scope, deliberately without a
					// native Clay clip. It is stricter than the nested viewport.
					claygo.BoxID(f.Clay, "external", claygo.Decl{
						Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(height)}},
						Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot, PointerCaptureMode: claygo.PointerCaptureModePassthrough},
					}, func() {
						f.Input.BeginClip("external")
						defer f.Input.EndClip()
						overlay := func() {
							f.FloatingBox("overlay", claygo.Decl{
								Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(70)}},
								Floating:        claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, ZIndex: 3, PointerCaptureMode: capture},
								BackgroundColor: claygo.RGBA(255, 0, 0, 255),
							}, func() {
								f.Input.Register("child")
								claygo.BoxID(f.Clay, "child", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(70)}}}, nil)
							})
						}
						if nested {
							f.FloatingBox("viewport", claygo.Decl{
								Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(90)}},
								Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, ZIndex: 2, PointerCaptureMode: claygo.PointerCaptureModePassthrough},
								Clip:     claygo.ClipElementConfig{Vertical: true},
							}, overlay)
						} else {
							overlay()
						}
					})
				}}
				v := newTestScreen(t, Options{Width: 100, Height: 100}, app, VirtualOptions{})
				drawCanvas(t, v)
				v.MoveTo(50, 45)
				if !v.Hovered("button") || v.Clay().PointerOver(claygo.GetElementID("child")) {
					t.Fatalf("invisible descendants blocked the underlying button: hits=%v", v.Clay().GetPointerOverIds())
				}
				v.MoveTo(50, 15)
				if !v.Hovered("child") {
					t.Fatal("visible descendant lost its hit")
				}
				if got := v.Clay().PointerOver(claygo.GetElementID("button")); got != (capture == claygo.PointerCaptureModePassthrough) {
					t.Fatalf("visible overlay changed capture behavior: underlying hit = %v", got)
				}
				height = 55
				drawCanvas(t, v)
				v.MoveTo(50, 45)
				if !v.Hovered("child") {
					t.Fatal("hit clipping kept the previous frame's smaller bounds")
				}
			})
		}
	}
}

func TestFloatingBoxScopesDoNotLeakIntoTheNextFrame(t *testing.T) {
	requireHeadless(t)
	wrapped := true
	app := &scriptedApp{layout: func(f *Frame) {
		decl := claygo.Decl{
			Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(100)}},
			Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot},
		}
		f.Input.Register("overlay")
		if wrapped {
			f.Input.BeginClip("missing")
			f.FloatingBox("overlay", decl, nil)
			f.Input.EndClip()
		} else {
			claygo.BoxID(f.Clay, "overlay", decl, nil)
		}
	}}
	v := newTestScreen(t, Options{Width: 100, Height: 100}, app, VirtualOptions{})
	drawCanvas(t, v)
	v.MoveTo(50, 45)
	if v.Hovered("overlay") {
		t.Fatal("a missing clip scope did not conceal its floating root")
	}
	wrapped = false
	drawCanvas(t, v)
	v.MoveTo(50, 45)
	if !v.Hovered("overlay") {
		t.Fatal("the previous frame's scopes restricted an ordinary Clay root")
	}
}

func TestFloatingBoxOverflowMatchesPaintAndInputOnEachAxis(t *testing.T) {
	requireHeadless(t)
	for _, nested := range []bool{false, true} {
		for _, axes := range []struct {
			name string
			h, v bool
		}{{"unclipped", false, false}, {"horizontal", true, false}, {"vertical", false, true}, {"both", true, true}} {
			name := axes.name + map[bool]string{false: "/ordinary-child", true: "/floating-child"}[nested]
			t.Run(name, func(t *testing.T) {
				width, height := float32(60), float32(40)
				app := &scriptedApp{layout: func(f *Frame) {
					f.Input.Register("behind")
					claygo.BoxID(f.Clay, "behind", claygo.Decl{
						Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(120), Height: claygo.SizingFixed(100)}},
						BackgroundColor: claygo.RGBA(0, 0, 255, 255),
					}, nil)
					f.FloatingBox("root", claygo.Decl{
						Layout:   claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(width), Height: claygo.SizingFixed(height)}},
						Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToRoot},
						Clip:     claygo.ClipElementConfig{Horizontal: axes.h, Vertical: axes.v},
					}, func() {
						decl := claygo.Decl{
							Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(80)}},
							BackgroundColor: claygo.RGBA(255, 0, 0, 255),
						}
						f.Input.Register("overflow")
						if nested {
							decl.Floating = claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, ClipTo: claygo.ClipToAttachedParent, ZIndex: 2}
							f.FloatingBox("overflow", decl, nil)
						} else {
							claygo.BoxID(f.Clay, "overflow", decl, nil)
						}
					})
				}}
				v := newTestScreen(t, Options{Width: 120, Height: 100}, app, VirtualOptions{})
				check := func(x, y int, shown bool) {
					t.Helper()
					if red := v.Pixels()[(y*120+x)*4]; (red == 255) != shown {
						t.Fatalf("paint at (%d,%d): red=%d, want visible=%v", x, y, red, shown)
					}
					v.MoveTo(float32(x), float32(y))
					if v.Hovered("overflow") != shown || v.Hovered("behind") == shown {
						t.Fatalf("paint/input disagreement at (%d,%d), shown=%v, hits=%v", x, y, shown, v.Clay().GetPointerOverIds())
					}
				}
				drawCanvas(t, v)
				check(20, 20, true)
				check(80, 20, !axes.h)
				check(20, 60, !axes.v)
				check(80, 60, !axes.h && !axes.v)
				// The own scissor must use this frame's box, even though its
				// scope command is emitted before the root's content.
				width, height = 30, 20
				drawCanvas(t, v)
				check(40, 10, !axes.h)
				check(10, 30, !axes.v)
			})
		}
	}
}
