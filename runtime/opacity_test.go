package runtime

import (
	"slices"
	"testing"
	"time"

	"github.com/befabri/claygo"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
)

var (
	halfRed  = [4]uint8{128, 0, 0, 128}
	halfBlue = [4]uint8{0, 0, 128, 128}
)

func TestVirtualOpacityGroupDrawsOverlapAtOneAlpha(t *testing.T) {
	v := layoutScreen(t, 120, 80, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: fixedLayout(100, 60), BackgroundColor: opaqueRed, Opacity: claygo.Opacity(0.5)}, func() {
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(40, 40), BackgroundColor: opaqueBlue}, nil)
		})
	})
	// Fading each element instead would leave the child purple and 75% opaque.
	checkPixels(t, v, 1, pixelCheck{60, 50, halfRed}, pixelCheck{20, 20, halfBlue}, pixelCheck{110, 70, [4]uint8{}})
}

func TestVirtualNestedOpacityGroupsMultiply(t *testing.T) {
	v := layoutScreen(t, 120, 80, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: fixedLayout(100, 60), Opacity: claygo.Opacity(0.5)}, func() {
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(40, 40), BackgroundColor: opaqueBlue, Opacity: claygo.Opacity(0.5)}, nil)
		})
	})
	checkPixels(t, v, 1, pixelCheck{20, 20, [4]uint8{0, 0, 64, 64}})

	v = layoutScreen(t, 120, 80, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: fixedLayout(100, 60), BackgroundColor: opaqueRed, Opacity: claygo.Opacity(0.5)}, func() {
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(40, 40), BackgroundColor: opaqueBlue, Opacity: claygo.Opacity(0.5)}, nil)
		})
	})
	// The inner group lands on the outer group's red, and the mix fades once.
	checkPixels(t, v, 2, pixelCheck{20, 20, [4]uint8{64, 0, 64, 128}}, pixelCheck{60, 50, halfRed})
}

func TestVirtualOpacityGroupsAndScissorsNest(t *testing.T) {
	clipped := claygo.ClipElementConfig{Horizontal: true, Vertical: true}
	t.Run("scissor inside a group", func(t *testing.T) {
		v := layoutScreen(t, 120, 80, func(clay *claygo.Context) {
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(100, 60), Opacity: claygo.Opacity(0.5)}, func() {
				claygo.Box(clay, claygo.Decl{Layout: fixedLayout(50, 30), Clip: clipped}, func() {
					claygo.Box(clay, claygo.Decl{Layout: fixedLayout(80, 50), BackgroundColor: opaqueBlue}, nil)
				})
			})
		})
		checkPixels(t, v, 1, pixelCheck{20, 20, halfBlue}, pixelCheck{60, 40, [4]uint8{}}, pixelCheck{20, 40, [4]uint8{}})
	})
	t.Run("group inside a scissor", func(t *testing.T) {
		v := layoutScreen(t, 120, 80, func(clay *claygo.Context) {
			claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{LayoutDirection: claygo.TopToBottom}}, func() {
				claygo.Box(clay, claygo.Decl{Layout: fixedLayout(50, 30), Clip: clipped}, func() {
					claygo.Box(clay, claygo.Decl{Layout: fixedLayout(80, 50), BackgroundColor: opaqueBlue, Opacity: claygo.Opacity(0.5)}, nil)
				})
				claygo.Box(clay, claygo.Decl{Layout: fixedLayout(100, 20), BackgroundColor: opaqueGreen}, nil)
			})
		})
		// The group is clipped, and what follows it is not.
		checkPixels(t, v, 1, pixelCheck{20, 20, halfBlue}, pixelCheck{60, 20, [4]uint8{}},
			pixelCheck{70, 40, [4]uint8{0, 255, 0, 255}}, pixelCheck{20, 40, [4]uint8{0, 255, 0, 255}})
	})
}

func TestVirtualFloatingChildFadesInAGroupOfItsOwn(t *testing.T) {
	v := layoutScreen(t, 140, 80, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: fixedLayout(100, 60), BackgroundColor: opaqueRed, Opacity: claygo.Opacity(0.5)}, func() {
			claygo.Box(clay, claygo.Decl{
				Layout: fixedLayout(30, 30), BackgroundColor: opaqueBlue,
				Floating: claygo.FloatingElementConfig{AttachTo: claygo.AttachToParent, Offset: claygo.Vector2{X: 80, Y: 10}},
			}, nil)
		})
	})
	// Over the parent the two groups composite one after the other.
	checkPixels(t, v, 2, pixelCheck{105, 20, halfBlue}, pixelCheck{90, 20, [4]uint8{64, 0, 128, 191}}, pixelCheck{50, 50, halfRed})
}

// fringeScene is text, a rounded box, a rounded border and a mesh with
// antialiased paths, drawn in a group at opacity or, as the reference, with
// every color's alpha scaled by it. Nothing overlaps, so the two agree only
// if the layer's edges composite as they would draw directly.
func fringeScene(clay *claygo.Context, opacity float32, grouped, opaque bool) {
	scale := func(c claygo.Color) claygo.Color {
		if !grouped {
			c.A *= opacity
		}
		return c
	}
	var group claygo.OpacityElementConfig
	if grouped {
		group = claygo.Opacity(opacity)
	}
	var background claygo.Color
	if opaque {
		background = claygo.RGBA(236, 232, 220, 255)
	}
	mesh := clayrenderer.Mesh{
		Vertices: []clayrenderer.MeshVertex{
			{Position: claygo.Vector2{X: 0.05, Y: 0.05}, Color: scale(claygo.RGBA(20, 90, 200, 255))},
			{Position: claygo.Vector2{X: 0.45, Y: 0.1}, Color: scale(claygo.RGBA(20, 90, 200, 255))},
			{Position: claygo.Vector2{X: 0.1, Y: 0.45}, Color: scale(claygo.RGBA(200, 40, 90, 255))},
		},
		Paths: []clayrenderer.MeshPath{
			{Points: []claygo.Vector2{{X: 0.55, Y: 0.95}, {X: 0.75, Y: 0.55}, {X: 0.95, Y: 0.95}}, Width: 1.5, Color: scale(claygo.RGBA(10, 10, 10, 255))},
			{Points: []claygo.Vector2{{X: 0.1, Y: 0.6}, {X: 0.4, Y: 0.65}, {X: 0.25, Y: 0.95}}, Fill: true, Color: scale(claygo.RGBA(250, 180, 0, 255))},
			{Points: []claygo.Vector2{{X: 0.6, Y: 0.1}, {X: 0.95, Y: 0.4}}, Width: 0.6, Color: scale(claygo.RGBA(10, 10, 10, 255))},
		},
	}
	claygo.Box(clay, claygo.Decl{
		Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(240), Height: claygo.SizingFixed(90)}, Padding: claygo.PaddingAll(8)},
		BackgroundColor: background,
	}, func() {
		claygo.Box(clay, claygo.Decl{
			Layout:  claygo.LayoutConfig{Padding: claygo.PaddingAll(6), ChildGap: 10, ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter}},
			Opacity: group,
		}, func() {
			claygo.Box(clay, claygo.Decl{
				Layout:          fixedLayout(40, 40),
				BackgroundColor: scale(claygo.RGBA(230, 90, 30, 255)),
				CornerRadius:    claygo.UniformCornerRadius(11),
			}, nil)
			claygo.Box(clay, claygo.Decl{
				Layout:       fixedLayout(30, 40),
				CornerRadius: claygo.UniformCornerRadius(9),
				Border:       claygo.BorderElementConfig{Color: scale(claygo.RGBA(30, 30, 30, 255)), Width: claygo.BorderOutside(2)},
			}, nil)
			claygo.Text(clay, "Fade", claygo.TextElementConfig{FontSize: 22, TextColor: scale(claygo.RGBA(15, 15, 15, 255))})
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(50, 50), Custom: claygo.CustomElementConfig{CustomData: mesh}}, nil)
		})
	})
}

func TestVirtualOpacityGroupLeavesNoFringes(t *testing.T) {
	requireHeadless(t)
	for _, test := range []struct {
		name   string
		scale  float32
		opaque bool
	}{
		{"opaque background", 1, true},
		{"transparent surface", 1, false},
		{"opaque background at 1.5", 1.5, true},
		{"transparent surface at 1.5", 1.5, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			const opacity = 0.6
			draw := func(grouped bool) ([]byte, int) {
				app := &scriptedApp{layout: func(frame *Frame) { fringeScene(frame.Clay, opacity, grouped, test.opaque) }}
				v := newTestScreen(t, Options{Width: 240, Height: 90, Scale: test.scale, Surface: SurfaceOverlay}, app, VirtualOptions{})
				if err := v.Frame(); err != nil {
					t.Fatal(err)
				}
				width, _ := v.Size()
				return v.Pixels(), width
			}
			grouped, width := draw(true)
			reference, _ := draw(false)
			edges, worst, at := 0, 0, 0
			for i := 0; i < len(grouped); i += 4 {
				if alpha := grouped[i+3]; alpha > 0 && alpha < 150 {
					edges++
				}
				for c := range 4 {
					if delta := max(int(grouped[i+c])-int(reference[i+c]), int(reference[i+c])-int(grouped[i+c])); delta > worst {
						worst, at = delta, i/4
					}
				}
			}
			if !test.opaque && edges < 200 {
				t.Fatalf("only %d partly covered pixels; the scene no longer exercises edges", edges)
			}
			if worst > 3 {
				x, y := at%width, at/width
				t.Fatalf("group differs from scaled alpha by %d at (%d, %d): %v, want %v", worst, x, y,
					grouped[at*4:at*4+4], reference[at*4:at*4+4])
			}
		})
	}
}

// capturedFrame draws layout and returns the screen and the frame's commands.
func capturedFrame(t *testing.T, layout func(*claygo.Context)) (*Virtual, []claygo.RenderCommand) {
	t.Helper()
	requireHeadless(t)
	var commands []claygo.RenderCommand
	app := &scriptedApp{layout: func(frame *Frame) { layout(frame.Clay) }}
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, app, VirtualOptions{})
	record := v.session.inspect
	v.session.inspect = func(array claygo.RenderCommandArray) {
		record(array)
		commands = slices.Clone(array.Commands)
	}
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	return v, commands
}

func TestVirtualGroupKeepsWhatIsDrawnPastBoxes(t *testing.T) {
	v := layoutScreen(t, 160, 60, func(*claygo.Context) {})
	// Text drawn from a box narrower than it, and a mesh reaching three
	// times past its box: a group composites only where it drew, and that
	// must take both in.
	text := claygo.RenderCommand{
		CommandType: claygo.RenderCommandTypeText, ID: 1, BoundingBox: claygo.BoundingBox{X: 4, Y: 4, Width: 6, Height: 20},
		RenderData: claygo.RenderData{Text: claygo.TextRenderData{
			StringContents: claygo.StringSlice{Text: "WWWWWWWWWW"}, TextColor: claygo.RGBA(255, 255, 255, 255), FontSize: 16,
		}},
	}
	mesh := claygo.RenderCommand{
		CommandType: claygo.RenderCommandTypeCustom, ID: 2, BoundingBox: claygo.BoundingBox{X: 4, Y: 32, Width: 20, Height: 20},
		RenderData: claygo.RenderData{Custom: claygo.CustomRenderData{CustomData: clayrenderer.Mesh{Vertices: []clayrenderer.MeshVertex{
			{Position: claygo.Vector2{}, Color: opaqueGreen},
			{Position: claygo.Vector2{X: 7}, Color: opaqueGreen},
			{Position: claygo.Vector2{Y: 1}, Color: opaqueGreen},
		}}}},
	}
	draw := func(commands ...claygo.RenderCommand) []byte {
		if err := v.renderer.Render(claygo.RenderCommandArray{Commands: commands}); err != nil {
			t.Fatal(err)
		}
		return v.Pixels()
	}
	start := claygo.RenderCommand{CommandType: claygo.RenderCommandTypeOpacityStart, RenderData: claygo.RenderData{Opacity: claygo.OpacityRenderData{Opacity: 0.5}}}
	end := start
	end.CommandType = claygo.RenderCommandTypeOpacityEnd
	width, _ := v.Size()
	for _, command := range []claygo.RenderCommand{text, mesh} {
		direct := draw(command)
		grouped := draw(start, command, end)
		far := 0
		for i := 3; i < len(direct); i += 4 {
			if want := (int(direct[i]) + 1) / 2; int(grouped[i]) < want-1 || int(grouped[i]) > want+1 {
				t.Fatalf("pixel (%d, %d) alpha %d in the group, %d drawn directly", i/4%width, i/4/width, grouped[i], direct[i])
			}
			if direct[i] != 0 && i/4%width > 60 {
				far++
			}
		}
		if far == 0 {
			t.Fatalf("%v drew nothing far past its box", command.CommandType)
		}
	}
}

func TestVirtualTruncatedCommandsCompositeOpenGroups(t *testing.T) {
	v, commands := capturedFrame(t, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(100)}}, Opacity: claygo.Opacity(0.5)}, func() {
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(40, 40), BackgroundColor: opaqueRed}, nil)
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(40, 40), BackgroundColor: opaqueBlue}, nil)
		})
	})
	full := v.Pixels()
	end := slices.IndexFunc(commands, func(command claygo.RenderCommand) bool {
		return command.CommandType == claygo.RenderCommandTypeOpacityEnd
	})
	if end < 0 || commands[0].CommandType != claygo.RenderCommandTypeOpacityStart {
		t.Fatalf("the scene's commands are not one group: %+v", commands)
	}
	if err := v.renderer.Render(claygo.RenderCommandArray{Commands: commands[:end]}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.Pixels(), full) {
		t.Fatal("a list that ends inside a group drew differently from the whole list")
	}
	if err := v.renderer.Render(claygo.RenderCommandArray{Commands: commands[:2]}); err != nil {
		t.Fatal(err)
	}
	checkPixels(t, v, 1, pixelCheck{20, 20, halfRed}, pixelCheck{60, 20, [4]uint8{}})

	stray := append([]claygo.RenderCommand{{CommandType: claygo.RenderCommandTypeOpacityEnd}}, commands...)
	stray = append(stray, claygo.RenderCommand{CommandType: claygo.RenderCommandTypeOpacityEnd})
	if err := v.renderer.Render(claygo.RenderCommandArray{Commands: stray}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.Pixels(), full) {
		t.Fatal("unmatched ends changed the picture")
	}
}

func TestVirtualSurfaceMaskAppliesAfterOpenGroups(t *testing.T) {
	v, commands := capturedFrame(t, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{
			Layout:          fixedLayout(120, 80),
			BackgroundColor: opaqueRed,
			CornerRadius:    claygo.UniformCornerRadius(16),
			Custom:          claygo.CustomElementConfig{CustomData: clayrenderer.SurfaceMask{Radius: 16}},
			Opacity:         claygo.Opacity(0.5),
		}, func() {
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(60, 80), BackgroundColor: opaqueBlue}, nil)
		})
	})
	// The mask element's background is drawn under its children, and the
	// mask cuts the corner the square child covers.
	checks := []pixelCheck{{90, 40, halfRed}, {30, 40, halfBlue}, {0, 79, [4]uint8{}}, {119, 0, [4]uint8{}}}
	checkPixels(t, v, 1, checks...)
	if last := commands[len(commands)-1]; last.CommandType != claygo.RenderCommandTypeOpacityEnd {
		t.Fatalf("the scene ends with %v, not its group's end", last.CommandType)
	}
	if err := v.renderer.Render(claygo.RenderCommandArray{Commands: commands[:len(commands)-1]}); err != nil {
		t.Fatal(err)
	}
	checkPixels(t, v, 1, checks...)
}

// A window that idles after a group drew still wakes to free its layer.
func TestVirtualIdleWakesToFreeLayers(t *testing.T) {
	v := layoutScreen(t, 120, 80, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: fixedLayout(100, 60), BackgroundColor: opaqueRed, Opacity: claygo.Opacity(0.5)}, func() {
			claygo.Box(clay, claygo.Decl{Layout: fixedLayout(40, 40), BackgroundColor: opaqueBlue}, nil)
		})
	})
	action, wait, err := v.session.step(time.Now(), false)
	if err != nil || action != loopWait || wait <= 0 || wait > 2*time.Second {
		t.Fatalf("idle step: %v, wait %v, %v; want a wait until the layer is freed", action, wait, err)
	}
}
