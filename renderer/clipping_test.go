package renderer

import (
	"runtime"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/internal/sdltest"
)

func TestClipAxesUseOnlyTheirDeclaredDimension(t *testing.T) {
	for _, test := range []struct {
		name string
		axes claygo.ClipRenderData
		want sdl.Rect
	}{
		{"horizontal", claygo.ClipRenderData{Horizontal: true}, sdl.Rect{X: 25, Y: 0, W: 38, H: 180}},
		{"vertical", claygo.ClipRenderData{Vertical: true}, sdl.Rect{X: 0, Y: 36, W: 250, H: 48}},
		{"both", claygo.ClipRenderData{Horizontal: true, Vertical: true}, sdl.Rect{X: 25, Y: 36, W: 38, H: 48}},
		{"inherited-both", claygo.ClipRenderData{}, sdl.Rect{X: 25, Y: 36, W: 38, H: 48}},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := claygo.RenderCommand{BoundingBox: claygo.BoundingBox{X: 20, Y: 30, Width: 30, Height: 40}, RenderData: claygo.RenderData{Clip: test.axes}}
			if got := renderClipRect(cmd, newPixelScale(200, 150, 250, 180), 250, 180); got != test.want {
				t.Fatalf("clip=%+v want=%+v", got, test.want)
			}
		})
	}
}

func TestRenderClipStackMatchesPixelsAndRecoversAfterMalformedFrames(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sdltest.LoadSDL(t)
	defer sdl.CloseLibrary()
	if err := sdl.Init(0); err != nil {
		t.Fatal(err)
	}
	defer sdl.Quit()
	const width, height = 80, 60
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
	renderer := &Renderer{sdl: native}
	renderer.Configure(width, height, width, height)
	red, green, blue := claygo.RGBA(255, 0, 0, 255), claygo.RGBA(0, 255, 0, 255), claygo.RGBA(0, 0, 255, 255)
	fill := func(box claygo.BoundingBox, color claygo.Color) claygo.RenderCommand {
		return claygo.RenderCommand{CommandType: claygo.RenderCommandTypeRectangle, BoundingBox: box, RenderData: claygo.RenderData{Rectangle: claygo.RectangleRenderData{BackgroundColor: color}}}
	}
	start := func(box claygo.BoundingBox) claygo.RenderCommand {
		return claygo.RenderCommand{CommandType: claygo.RenderCommandTypeScissorStart, BoundingBox: box}
	}
	end := claygo.RenderCommand{CommandType: claygo.RenderCommandTypeScissorEnd}
	full := claygo.BoundingBox{Width: width, Height: height}
	outer := claygo.BoundingBox{X: 10, Y: 10, Width: 40, Height: 30}
	for _, test := range []struct {
		name     string
		commands []claygo.RenderCommand
		want     func(x, y int) claygo.Color
	}{
		{
			name: "nested clip restores parent and surface",
			commands: []claygo.RenderCommand{
				start(outer), start(claygo.BoundingBox{X: 20, Width: 40, Height: 25}), fill(full, red), end,
				fill(claygo.BoundingBox{Y: 30, Width: width, Height: 10}, green), end,
				fill(claygo.BoundingBox{X: 60, Width: 10, Height: 10}, blue),
			},
			want: func(x, y int) claygo.Color {
				switch {
				case x >= 20 && x < 50 && y >= 10 && y < 25:
					return red
				case x >= 10 && x < 50 && y >= 30 && y < 40:
					return green
				case x >= 60 && x < 70 && y < 10:
					return blue
				}
				return claygo.Color{}
			},
		},
		{
			name: "empty clip conceals content",
			commands: []claygo.RenderCommand{
				start(claygo.BoundingBox{X: 10, Y: 10, Height: 20}), fill(full, red), end,
			},
			want: func(x, y int) claygo.Color { return claygo.Color{} },
		},
		{
			name: "adjacent equal clips survive empty scopes",
			commands: []claygo.RenderCommand{
				start(outer), fill(full, red), end, start(full), end,
				start(outer), fill(full, green), end,
			},
			want: func(x, y int) claygo.Color {
				if x >= 10 && x < 50 && y >= 10 && y < 40 {
					return green
				}
				return claygo.Color{}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := renderer.Render(claygo.RenderCommandArray{Commands: test.commands}); err != nil {
				t.Fatal(err)
			}
			pixels := surface.Pixels()
			for y := range height {
				for x := range width {
					offset := y*int(surface.Pitch) + x*4
					got := claygo.RGBA(float32(pixels[offset]), float32(pixels[offset+1]), float32(pixels[offset+2]), float32(pixels[offset+3]))
					if want := test.want(x, y); got != want {
						t.Fatalf("pixel (%d, %d)=%+v, want %+v", x, y, got, want)
					}
				}
			}
		})
	}
	// A truncated list's open scissors close with it.
	if err := renderer.Render(claygo.RenderCommandArray{Commands: []claygo.RenderCommand{start(outer), fill(full, red)}}); err != nil {
		t.Fatalf("truncated clip stack: %v", err)
	}
	if pixels := surface.Pixels(); pixels[0] != 0 || pixels[(20*int(surface.Pitch))+20*4] != 255 {
		t.Fatal("truncated clip stack drew outside its scissor, or nothing inside it")
	}
	for _, malformed := range [][]claygo.RenderCommand{{end}, {start(outer), fill(full, red), end, end}} {
		if err := renderer.Render(claygo.RenderCommandArray{Commands: malformed}); err == nil {
			t.Fatal("malformed clip stack succeeded")
		}
		if err := renderer.Render(claygo.RenderCommandArray{Commands: []claygo.RenderCommand{fill(full, blue)}}); err != nil {
			t.Fatal(err)
		}
		pixels := surface.Pixels()
		for y := range height {
			for x := range width {
				offset := y*int(surface.Pitch) + x*4
				if pixels[offset] != 0 || pixels[offset+1] != 0 || pixels[offset+2] != 255 || pixels[offset+3] != 255 {
					t.Fatalf("malformed frame left the next frame clipped at (%d, %d)", x, y)
				}
			}
		}
	}
}
