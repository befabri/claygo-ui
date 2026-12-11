package renderer

import (
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

// softwareTarget is a renderer drawing into a surface with SDL's software
// renderer, on a clock that moves only when told.
type softwareTarget struct {
	surface  *sdl.Surface
	renderer *Renderer
	now      time.Time
}

func newSoftwareTarget(t *testing.T, width, height int32) *softwareTarget {
	t.Helper()
	surface, err := sdl.CreateSurface(int(width), int(height), sdl.PIXELFORMAT_RGBA32)
	if err != nil {
		t.Fatal(err)
	}
	native, err := surface.CreateSoftwareRenderer()
	if err != nil {
		surface.Destroy()
		t.Fatal(err)
	}
	renderer := &Renderer{
		sdl: native, corners: map[cornerKey]*cornerEntry{}, borders: map[borderStyle]*borderEntry{},
		borderKits: map[borderKitKey]*borderKitEntry{}, meshes: map[uint32]*meshEntry{}, images: map[imageKey]*imageEntry{},
	}
	target := &softwareTarget{surface: surface, renderer: renderer, now: time.Unix(1000, 0)}
	renderer.clock = func() time.Time { return target.now }
	renderer.Configure(width, height, width, height)
	t.Cleanup(func() {
		renderer.destroyLayers()
		renderer.destroyCorners()
		renderer.destroyBorders()
		renderer.destroyBorderKits()
		renderer.destroyImages()
		native.Destroy()
		surface.Destroy()
	})
	return target
}

func (s *softwareTarget) render(t *testing.T, commands ...claygo.RenderCommand) {
	t.Helper()
	if err := s.renderer.Render(claygo.RenderCommandArray{Commands: commands}); err != nil {
		t.Fatal(err)
	}
}

func (s *softwareTarget) pixel(x, y int) [4]uint8 {
	pixels := s.surface.Pixels()
	offset := y*int(s.surface.Pitch) + x*4
	return [4]uint8(pixels[offset : offset+4])
}

func closeTo(got, want [4]uint8, tolerance int) bool {
	for i := range got {
		if delta := int(got[i]) - int(want[i]); delta < -tolerance || delta > tolerance {
			return false
		}
	}
	return true
}

func fillCommand(box claygo.BoundingBox, color claygo.Color) claygo.RenderCommand {
	return claygo.RenderCommand{
		CommandType: claygo.RenderCommandTypeRectangle, BoundingBox: box,
		RenderData: claygo.RenderData{Rectangle: claygo.RectangleRenderData{BackgroundColor: color}},
	}
}
