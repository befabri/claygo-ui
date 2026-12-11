package renderer_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/uibench"
)

// BenchmarkOpacityLayers draws a 2560×1440 window of panels with and
// without opacity groups, and reports each scene's time and allocations
// per frame. CLAYGO_UI_INTERACTION_RENDERER=window draws through the GPU.
// The scenes run in batches on one goroutine: the renderer must stay on the
// thread that made it.
func BenchmarkOpacityLayers(b *testing.B) {
	mode, err := uibench.ModeFromEnvironment()
	if err != nil {
		b.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := sdl.LoadLibrary(sdl.Path()); err != nil {
		b.Skipf("SDL3 unavailable: %v", err)
	}
	defer sdl.CloseLibrary()
	var flags sdl.InitFlags
	if mode == uibench.Window {
		flags = sdl.INIT_VIDEO
	}
	if err := sdl.Init(flags); err != nil {
		b.Skipf("initialize SDL3: %v", err)
	}
	defer sdl.Quit()
	// Loading SDL3_ttf locks the goroutine to its thread once more; a
	// goroutine that ends locked takes its thread, and SDL's state, with it.
	defer runtime.UnlockOSThread()
	if err := ttf.LoadLibrary(ttf.Path()); err != nil {
		b.Skipf("SDL3_ttf unavailable: %v", err)
	}
	defer ttf.CloseLibrary()
	if err := ttf.Init(); err != nil {
		b.Fatal(err)
	}
	defer ttf.Quit()
	const width, height = 2560, 1440
	target, err := uibench.NewTarget(mode, "opacity", width, height, 1)
	if err != nil {
		b.Fatal(err)
	}
	defer target.Close()
	// native is the window's renderer, nil when drawing into a surface.
	var native *sdl.Renderer
	if windows, err := sdl.GetWindows(); err == nil && len(windows) != 0 {
		if w, h, err := windows[0].SizeInPixels(); err == nil {
			b.Logf("window %dx%d pixels", w, h)
		}
		native = windows[0].Renderer()
	}

	rect := func(x, y, w, h float32, color claygo.Color) claygo.RenderCommand {
		return claygo.RenderCommand{
			CommandType: claygo.RenderCommandTypeRectangle, BoundingBox: claygo.BoundingBox{X: x, Y: y, Width: w, Height: h},
			RenderData: claygo.RenderData{Rectangle: claygo.RectangleRenderData{BackgroundColor: color, CornerRadius: claygo.UniformCornerRadius(6)}},
		}
	}
	group := func(kind claygo.RenderCommandType) claygo.RenderCommand {
		return claygo.RenderCommand{CommandType: kind, RenderData: claygo.RenderData{Opacity: claygo.OpacityRenderData{Opacity: 0.5}}}
	}
	start, end := group(claygo.RenderCommandTypeOpacityStart), group(claygo.RenderCommandTypeOpacityEnd)
	// panels is a window background and rows of cells, each row given to wrap.
	panels := func(wrap func(row []claygo.RenderCommand) []claygo.RenderCommand) []claygo.RenderCommand {
		commands := []claygo.RenderCommand{rect(0, 0, width, height, claygo.RGBA(24, 26, 32, 255))}
		for row := range 20 {
			y := float32(20 + row*70)
			var cells []claygo.RenderCommand
			for column := range 8 {
				cells = append(cells, rect(float32(20+column*315), y, 300, 60, claygo.RGBA(60, 70, 90, 255)))
			}
			commands = append(commands, wrap(cells)...)
		}
		return commands
	}
	plain := func(row []claygo.RenderCommand) []claygo.RenderCommand { return row }
	wrapped := func(row []claygo.RenderCommand) []claygo.RenderCommand {
		return append(append([]claygo.RenderCommand{start}, row...), end)
	}
	whole := func(depth int) []claygo.RenderCommand {
		commands := panels(plain)
		for range depth {
			commands = append(append([]claygo.RenderCommand{start}, commands...), end)
		}
		return commands
	}
	tooltip := append(panels(plain),
		claygo.RenderCommand{CommandType: claygo.RenderCommandTypeScissorStart, BoundingBox: claygo.BoundingBox{X: 900, Y: 500, Width: 320, Height: 120}},
		start, rect(900, 500, 320, 120, claygo.RGBA(240, 240, 240, 255)), end,
		claygo.RenderCommand{CommandType: claygo.RenderCommandTypeScissorEnd},
	)
	scenes := []struct {
		name     string
		commands claygo.RenderCommandArray
	}{
		{"none", claygo.RenderCommandArray{Commands: panels(plain)}},
		{"one", claygo.RenderCommandArray{Commands: whole(1)}},
		{"nested3", claygo.RenderCommandArray{Commands: whole(3)}},
		{"rows20", claygo.RenderCommandArray{Commands: panels(wrapped)}},
		{"scissored", claygo.RenderCommandArray{Commands: tooltip}},
	}
	const batch = 20
	elapsed := make([]time.Duration, len(scenes))
	mallocs := make([]uint64, len(scenes))
	frames := 0
	var before, after runtime.MemStats
	for b.Loop() {
		for i, scene := range scenes {
			runtime.ReadMemStats(&before)
			began := time.Now()
			for range batch {
				if err := target.Renderer.Render(scene.commands); err != nil {
					b.Fatal(err)
				}
			}
			if native != nil {
				// Reading a pixel waits for the GPU to finish the batch.
				if surface, err := native.ReadPixels(&sdl.Rect{W: 1, H: 1}); err == nil {
					surface.Destroy()
				}
			}
			elapsed[i] += time.Since(began)
			runtime.ReadMemStats(&after)
			mallocs[i] += after.Mallocs - before.Mallocs
		}
		frames += batch
	}
	for i, scene := range scenes {
		b.ReportMetric(float64(elapsed[i].Microseconds())/float64(frames)/1000, scene.name+"-ms/frame")
		b.ReportMetric(float64(mallocs[i])/float64(frames), scene.name+"-allocs/frame")
	}
}
