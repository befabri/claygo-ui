package widgets

import (
	"slices"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
	"github.com/befabri/claygo-ui/theme"
	"github.com/befabri/claygo-ui/uibench"
)

type primitiveHarness struct {
	clay  *claygo.Context
	state *input.State
}

func newPrimitiveHarness(t *testing.T, width, height float32) *primitiveHarness {
	t.Helper()
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: width, Height: height}, claygo.ErrorHandler{
		Func: func(data claygo.ErrorData) { t.Errorf("clay: %s", data.Text) },
	})
	clay.SetMeasureTextFunction(func(text claygo.StringSlice, config *claygo.TextElementConfig, _ any) claygo.Dimensions {
		return claygo.Dimensions{Width: float32(len(text.Text)) * float32(config.FontSize) * 0.55, Height: float32(config.FontSize + 4)}
	}, nil)
	return &primitiveHarness{clay: clay, state: input.New(clay)}
}

func (h *primitiveHarness) render(render func()) claygo.RenderCommandArray {
	h.state.BeginFrame()
	h.clay.BeginLayout()
	render()
	commands := h.clay.EndLayout(0)
	h.state.EndFrame()
	return commands
}

func TestScrollAreaOwnsWheelClipAndBounds(t *testing.T) {
	harness := newPrimitiveHarness(t, 240, 180)
	offset := float32(0)
	render := func() {
		offset = ScrollArea(harness.clay, harness.state, ScrollAreaConfig{
			ID: "viewport", ContentID: "content", Offset: offset, WheelStep: 10,
			Viewport: claygo.Decl{Layout: claygo.LayoutConfig{
				Sizing:  claygo.Sizing{Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(100)},
				Padding: claygo.Padding{Top: 10, Bottom: 10},
			}},
			Content: claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
				Width: claygo.SizingGrow(), Height: claygo.SizingFixed(220),
			}, LayoutDirection: claygo.TopToBottom}},
		}, func() {
			// Rows register as any row does; the scroll area clips them.
			for _, id := range []string{"row-top", "row-bottom"} {
				harness.state.Register(id)
				claygo.BoxID(harness.clay, id, claygo.Decl{Layout: claygo.LayoutConfig{
					Sizing: claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(110)},
				}}, nil)
			}
		})
	}
	harness.render(render)
	if got := harness.state.Interactive(); len(got) != 2 || got[0] != "viewport" || got[1] != "row-top" {
		t.Fatalf("interactive = %v, want the viewport and the row it shows, not the one below its edge", got)
	}

	uibench.MouseWheel(harness.state, -2, 50, 50)
	commands := harness.render(render)
	if offset != 20 {
		t.Fatalf("wheel offset = %v, want 20", offset)
	}
	clipFound := false
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeScissorStart &&
			command.RenderData.Clip.Vertical && !command.RenderData.Clip.Horizontal {
			clipFound = true
		}
	}
	if !clipFound {
		t.Fatal("scroll area did not render a vertical clip")
	}

	offset = 999
	harness.render(render)
	if offset != 140 {
		t.Fatalf("clamped offset = %v, want 140", offset)
	}
}

func TestModalCardCaptureIsOptional(t *testing.T) {
	for _, test := range []struct {
		name, cardID, insideTarget string
	}{
		{name: "captured card", cardID: "card", insideTarget: "card"},
		{name: "layer owns card", insideTarget: "layer"},
	} {
		t.Run(test.name, func(t *testing.T) {
			harness := newPrimitiveHarness(t, 300, 200)
			harness.render(func() {
				Modal(harness.clay, harness.state, theme.Default, ModalConfig{
					LayerID: "layer", CardID: test.cardID,
					Viewport: claygo.Dimensions{Width: 300, Height: 200},
					CardSizing: claygo.Sizing{
						Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(80),
					},
				}, func() {})
			})

			uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), 150, 100)
			uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), 150, 100)
			if !harness.state.Clicked(test.insideTarget) {
				t.Fatalf("card-body click target was not %q", test.insideTarget)
			}

			uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), 5, 5)
			uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), 5, 5)
			if !harness.state.Clicked("layer") {
				t.Fatal("scrim click did not target the modal layer")
			}
		})
	}
}

func TestChoicePillRegistersConfiguredGeometry(t *testing.T) {
	harness := newPrimitiveHarness(t, 240, 80)
	commands := harness.render(func() {
		ChoicePill(harness.clay, harness.state, theme.Default, ChoicePillConfig{
			ID: "choice", Label: "SIGTERM", Selected: true, Height: 24, HorizontalPadding: 9,
		})
	})

	selected := claygo.BoundingBox{}
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == theme.Default.SurfaceSelected {
			selected = command.BoundingBox
		}
	}
	if selected.Height != 24 {
		t.Fatalf("selected pill bounds = %#v, want height 24", selected)
	}
	uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), 10, 10)
	uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), 10, 10)
	if !harness.state.Clicked("choice") {
		t.Fatal("choice pill did not register its hit target")
	}
}

func TestBadgeRemainsNonInteractive(t *testing.T) {
	harness := newPrimitiveHarness(t, 240, 80)
	harness.render(func() {
		harness.state.Register("parent")
		claygo.BoxID(harness.clay, "parent", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingFixed(120), Height: claygo.SizingFixed(40),
		}}}, func() {
			Badge(harness.clay, theme.Default, BadgeConfig{
				ID: "badge", Label: "LIVE", BackgroundColor: theme.Default.SurfaceSelected,
				TextColor: theme.Default.Accent, FontID: theme.Default.FontMonoBold,
			})
		})
	})
	uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), 10, 10)
	uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), 10, 10)
	if !harness.state.Clicked("parent") || harness.state.Clicked("badge") {
		t.Fatalf("badge click: parent=%v badge=%v", harness.state.Clicked("parent"), harness.state.Clicked("badge"))
	}
}

func TestOverflowFadeAppearsAfterMeasurementAndPassesPointerThrough(t *testing.T) {
	harness := newPrimitiveHarness(t, 240, 80)
	render := func() claygo.RenderCommandArray {
		return harness.render(func() {
			harness.state.Register("viewport")
			claygo.BoxID(harness.clay, "viewport", claygo.Decl{
				Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
					Width: claygo.SizingFixed(100), Height: claygo.SizingFixed(40),
				}},
				Clip: claygo.ClipElementConfig{Horizontal: true},
			}, func() {
				OverflowFade(harness.clay, OverflowFadeConfig{
					ID: "fade", ViewportID: "viewport", ContentID: "content",
					Width: 20, Height: 40, Color: theme.Default.Panel,
				})
				claygo.BoxID(harness.clay, "content", claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
					Width: claygo.SizingFixed(140), Height: claygo.SizingFixed(40),
				}}}, nil)
			})
		})
	}
	first := render()
	second := render()
	customCount := func(commands claygo.RenderCommandArray) int {
		count := 0
		for _, command := range commands.Commands {
			if command.CommandType == claygo.RenderCommandTypeCustom {
				if _, ok := command.RenderData.Custom.CustomData.(clayrenderer.Mesh); ok {
					count++
				}
			}
		}
		return count
	}
	if customCount(first) != 0 || customCount(second) != 1 {
		t.Fatalf("fade mesh counts = first %d, second %d", customCount(first), customCount(second))
	}

	uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), 95, 20)
	uibench.MouseButton(harness.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), 95, 20)
	if !harness.state.Clicked("viewport") {
		t.Fatal("overflow fade captured the viewport click")
	}
}

func TestVisibleBreadcrumbsKeepsRootEllipsisAndNewestItems(t *testing.T) {
	items := []BreadcrumbItem{
		{ID: "all", Label: "all"},
		{ID: "one", Label: "one"},
		{ID: "two", Label: "two"},
		{ID: "three", Label: "three"},
		{ID: "four", Label: "four"},
	}
	visible := visibleBreadcrumbs(items, 4)
	labels := make([]string, len(visible))
	for index, item := range visible {
		labels[index] = item.Label
	}
	if !slices.Equal(labels, []string{"all", "…", "three", "four"}) {
		t.Fatalf("visible breadcrumbs = %q", labels)
	}
}

func TestPointerTooltipUsesSuppliedBackground(t *testing.T) {
	harness := newPrimitiveHarness(t, 240, 120)
	uibench.MouseMotion(harness.state, 40, 30)
	background := claygo.RGBA(1, 2, 3, 204)
	commands := harness.render(func() {
		PointerTooltip(
			harness.clay, harness.state, theme.Default, claygo.Dimensions{Width: 240, Height: 120},
			background, theme.Default.Accent,
			func() { claygo.Text(harness.clay, "detail", claygo.TextElementConfig{FontSize: 10}) },
		)
	})
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == background {
			return
		}
	}
	t.Fatal("tooltip did not render the caller-supplied background")
}

// A slider follows the pointer to where it was let go, even when the drag
// and the release came between two frames: the moves that came with the
// release are not lost, and a click on the track sets the value.
func TestSliderTakesWhereItWasLetGo(t *testing.T) {
	h := newPrimitiveHarness(t, 200, 40)
	value := float32(0)
	frame := func() {
		h.render(func() {
			if fraction, held := SliderGrab(h.clay, h.state, "slider"); held {
				value = fraction
			}
			Slider(h.clay, h.state, theme.Default, SliderConfig{ID: "slider", Fraction: value})
		})
	}
	frame()
	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), 20, 10)
	uibench.MouseMotion(h.state, 100, 10)
	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), 160, 10)
	frame()
	if value != 0.8 {
		t.Fatalf("the slider let go at 160 of 200 holds %v, want 0.8", value)
	}
}
