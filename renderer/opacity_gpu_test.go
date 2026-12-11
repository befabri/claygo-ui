package renderer

import (
	"image"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
	"github.com/befabri/claygo-ui/internal/sharedlib"
)

// TestOpacityLayersOnGPURenderers checks what the software renderer cannot
// show: that a group under a scissor draws where it should where the
// scissor depends on the target, as with OpenGL, and that a filtered image
// keeps clean edges. It runs on SDL's offscreen video driver, needing no
// display, only when CLAYGO_UI_GPU_RENDERERS names SDL render drivers, as
// in CLAYGO_UI_GPU_RENDERERS=opengl,opengles2,vulkan.
func TestOpacityLayersOnGPURenderers(t *testing.T) {
	drivers := os.Getenv("CLAYGO_UI_GPU_RENDERERS")
	if drivers == "" {
		t.Skip("set CLAYGO_UI_GPU_RENDERERS, such as opengl,opengles2, to run")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := sharedlib.LoadSDL3(); err != nil {
		t.Fatalf("SDL3 unavailable: %v", err)
	}
	defer sdl.CloseLibrary()
	// The offscreen driver draws the window into an EGL pbuffer and needs
	// no display.
	if os.Getenv("SDL_VIDEO_DRIVER") == "" {
		t.Setenv("SDL_VIDEO_DRIVER", "offscreen")
	}
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatal(err)
	}
	defer sdl.Quit()
	for _, driver := range strings.Split(drivers, ",") {
		t.Run(driver, func(t *testing.T) {
			// A subtest has a goroutine of its own, which must stay on the
			// thread the renderer's context is current on.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			// A window the size of a layer, headroom included, has the
			// same viewport, which is when SDL's OpenGL renderers keep a
			// scissor across targets.
			window, err := sdl.CreateWindow("claygo-ui opacity", layerHeadroom, layerHeadroom, sdl.WINDOW_HIDDEN)
			if err != nil {
				t.Fatal(err)
			}
			defer window.Destroy()
			native, err := window.CreateRenderer(driver)
			if err != nil {
				t.Fatalf("create the %s renderer: %v", driver, err)
			}
			defer native.Destroy()
			r := &Renderer{
				sdl: native, corners: map[cornerKey]*cornerEntry{}, borders: map[borderStyle]*borderEntry{},
				borderKits: map[borderKitKey]*borderKitEntry{}, meshes: map[uint32]*meshEntry{}, images: map[imageKey]*imageEntry{},
			}
			defer func() {
				r.destroyLayers()
				r.destroyImages()
			}()
			width, height, err := native.CurrentOutputSize()
			if err != nil {
				t.Fatal(err)
			}
			r.Configure(width, height, width, height)
			blue := claygo.RGBA(0, 0, 255, 255)
			// drawn draws commands and reads them back.
			drawn := func(commands ...claygo.RenderCommand) func(x, y int32) [3]uint8 {
				t.Helper()
				if err := r.draw(claygo.RenderCommandArray{Commands: commands}); err != nil {
					t.Fatal(err)
				}
				surface, err := native.ReadPixels(nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(surface.Destroy)
				return func(x, y int32) [3]uint8 {
					red, green, blue, _, err := surface.ReadPixel(x, y)
					if err != nil {
						t.Fatal(err)
					}
					return [3]uint8{red, green, blue}
				}
			}
			near := func(got, want [3]uint8, tolerance int) bool {
				return closeTo([4]uint8{got[0], got[1], got[2]}, [4]uint8{want[0], want[1], want[2]}, tolerance)
			}

			// What is drawn under the scissor before the group makes the
			// renderer send the scissor for the window. The layer keeps the
			// clip it had last frame, the same as the window's, so only the
			// second frame shows whether the layer sends it again for
			// itself; it draws another color, which a misplaced scissor
			// would leave beside last frame's.
			full := claygo.BoundingBox{Width: float32(width), Height: float32(height)}
			frame := func(color claygo.Color) []claygo.RenderCommand {
				return []claygo.RenderCommand{
					scissorCommand(claygo.BoundingBox{X: 10, Y: 10, Width: 60, Height: 30}),
					fillCommand(claygo.BoundingBox{X: 10, Y: 10, Width: 4, Height: 4}, blue),
					opacityStart(0.5), fillCommand(full, color), blank, opacityEnd(0.5),
					fillCommand(claygo.BoundingBox{X: 66, Y: 36, Width: 4, Height: 4}, blue),
					scissorEnd,
				}
			}
			drawn(frame(claygo.RGBA(255, 0, 0, 255))...)
			pixel := drawn(frame(claygo.RGBA(0, 255, 0, 255))...)
			if got := pixel(40, 25); !near(got, [3]uint8{0, 128, 0}, 3) {
				t.Errorf("inside the scissor %v, want green at half opacity", got)
			}
			if got := pixel(40, 60); got != [3]uint8{} {
				t.Errorf("below the scissor %v, want nothing", got)
			}
			if got := pixel(67, 37); got != [3]uint8{0, 0, 255} {
				t.Errorf("drawn after the group %v, want blue", got)
			}

			// White beside clear, stretched: halfway between their centers
			// the filtered color is white at half alpha, not gray.
			pixels := image.NewNRGBA(image.Rect(0, 0, 2, 1))
			copy(pixels.Pix, []uint8{255, 255, 255, 255, 0, 0, 0, 0})
			pixel = drawn(claygo.RenderCommand{
				CommandType: claygo.RenderCommandTypeImage, BoundingBox: claygo.BoundingBox{Y: 20, Width: 100, Height: 50},
				RenderData: claygo.RenderData{Image: claygo.ImageRenderData{ImageData: assets.Image{Pixels: pixels, Opacity: 1}}},
			})
			if got := pixel(50, 45); !near(got, [3]uint8{128, 128, 128}, 12) {
				t.Errorf("a filtered edge %v, want white at half alpha over black", got)
			}
		})
	}
}
