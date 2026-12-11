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

// An element with both an image and custom data draws its background once,
// under the image.
func TestImageAndCustomDrawOneBackground(t *testing.T) {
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
		copy(pixels.Pix[i:], []uint8{0, 0, 255, 255})
	}
	background := claygo.RGBA(255, 0, 0, 128)
	image := claygo.RenderCommand{
		CommandType: claygo.RenderCommandTypeImage, BoundingBox: full, ID: 7,
		RenderData: claygo.RenderData{Image: claygo.ImageRenderData{BackgroundColor: background, ImageData: assets.Image{Pixels: pixels, Opacity: 1}}},
	}
	custom := claygo.RenderCommand{
		CommandType: claygo.RenderCommandTypeCustom, BoundingBox: full, ID: 7,
		RenderData: claygo.RenderData{Custom: claygo.CustomRenderData{BackgroundColor: background, CustomData: struct{}{}}},
	}
	target.render(t, image, custom)
	// The image is 2x2 fitted into 80x60: a 60x60 square in the middle.
	if got := target.pixel(40, 30); got != [4]uint8{0, 0, 255, 255} {
		t.Fatalf("image under a second background %v, want opaque blue", got)
	}
	if got := target.pixel(5, 30); !closeTo(got, [4]uint8{128, 0, 0, 128}, 1) {
		t.Fatalf("background %v, want it once at half alpha", got)
	}
	custom.ID = 8
	target.render(t, image, custom)
	if got := target.pixel(40, 30); got == [4]uint8{0, 0, 255, 255} {
		t.Fatal("another element's custom command drew no background")
	}
}
