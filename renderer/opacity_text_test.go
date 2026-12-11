package renderer_test

import (
	"runtime"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/internal/sharedlib"
	"github.com/befabri/claygo-ui/renderer"
	"github.com/befabri/claygo-ui/uibench"
)

// A group of one text draws it straight, faded, as a layer would show it.
func TestOneTextGroupFadesLikeALayer(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := sharedlib.LoadSDL3(); err != nil {
		t.Skipf("SDL3 unavailable: %v", err)
	}
	defer sdl.CloseLibrary()
	if err := sdl.Init(0); err != nil {
		t.Fatal(err)
	}
	defer sdl.Quit()
	// Loading SDL3_ttf locks the goroutine to its thread once more.
	defer runtime.UnlockOSThread()
	if _, err := sharedlib.LoadSDL3TTF(); err != nil {
		t.Skipf("SDL3_ttf unavailable: %v", err)
	}
	defer ttf.CloseLibrary()
	if err := ttf.Init(); err != nil {
		t.Fatal(err)
	}
	defer ttf.Quit()
	uibench.RequirePinnedFonts(t)
	uibench.SetFontEnvironment(t.Setenv)

	const width, height = 200, 60
	surface, err := sdl.CreateSurface(width, height, sdl.PIXELFORMAT_RGBA32)
	if err != nil {
		t.Fatal(err)
	}
	defer surface.Destroy()
	native, err := surface.CreateSoftwareRenderer()
	if err != nil {
		t.Fatal(err)
	}
	defer native.Destroy()
	r, err := renderer.New(native, renderer.Options{Transparent: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.Configure(width, height, width, height)

	text := claygo.RenderCommand{
		CommandType: claygo.RenderCommandTypeText, ID: 5,
		BoundingBox: claygo.BoundingBox{X: 5, Y: 10, Width: 190, Height: 40},
		RenderData: claygo.RenderData{Text: claygo.TextRenderData{
			StringContents: claygo.StringSlice{Text: "Faded text"}, TextColor: claygo.RGBA(255, 255, 255, 255), FontSize: 20,
		}},
	}
	group := func(kind claygo.RenderCommandType) claygo.RenderCommand {
		return claygo.RenderCommand{CommandType: kind, RenderData: claygo.RenderData{Opacity: claygo.OpacityRenderData{Opacity: 0.5}}}
	}
	blank := claygo.RenderCommand{CommandType: claygo.RenderCommandTypeRectangle}
	strongest := func(commands ...claygo.RenderCommand) int {
		t.Helper()
		if err := r.Render(claygo.RenderCommandArray{Commands: commands}); err != nil {
			t.Fatal(err)
		}
		pixels, strongest := surface.Pixels(), 0
		for y := range height {
			for x := range width {
				strongest = max(strongest, int(pixels[y*int(surface.Pitch)+4*x+3]))
			}
		}
		return strongest
	}
	full := strongest(text)
	single := strongest(group(claygo.RenderCommandTypeOpacityStart), text, group(claygo.RenderCommandTypeOpacityEnd))
	layered := strongest(group(claygo.RenderCommandTypeOpacityStart), text, blank, group(claygo.RenderCommandTypeOpacityEnd))
	if full < 200 || abs(single-layered) > 2 || abs(single-full/2) > 2 {
		t.Fatalf("strongest alpha alone %d, as one command %d, in a layer %d; want the last two half the first", full, single, layered)
	}
}

func abs(n int) int { return max(n, -n) }
