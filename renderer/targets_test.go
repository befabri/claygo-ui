package renderer

import (
	"image"
	"runtime"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
	"github.com/befabri/claygo-ui/internal/sdltest"
)

// Images, which live in render targets, come back after SDL loses them.
func TestImagesComeBackAfterTargetsAreLost(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sdltest.LoadSDL(t)
	// Cleanups run last to first: SDL closes after the targets the test makes.
	t.Cleanup(func() { _ = sdl.CloseLibrary() })
	if err := sdl.Init(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sdl.Quit)
	const width, height = 80, 60
	full := claygo.BoundingBox{Width: width, Height: height}
	target := newSoftwareTarget(t, width, height)
	pixels := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := 0; i < len(pixels.Pix); i += 4 {
		copy(pixels.Pix[i:], []uint8{0, 255, 0, 255})
	}
	picture := claygo.RenderCommand{CommandType: claygo.RenderCommandTypeImage, BoundingBox: full,
		RenderData: claygo.RenderData{Image: claygo.ImageRenderData{ImageData: assets.Image{Pixels: pixels, Opacity: 1}}}}
	target.render(t, picture)
	target.renderer.TargetsReset()
	if len(target.renderer.images) != 0 {
		t.Fatal("images survived their targets")
	}
	target.render(t, picture)
	if got := target.pixel(40, 30); got != [4]uint8{0, 255, 0, 255} {
		t.Fatalf("after the reset the image drew %v", got)
	}
}
