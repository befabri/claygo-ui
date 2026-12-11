package runtime

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
)

// TestPixelatedImageSamplesNearestPerDraw draws one two-texel image twice per
// frame, smooth and pixelated, then swaps them: each box must keep its own
// mode even though both share a texture.
func TestPixelatedImageSamplesNearestPerDraw(t *testing.T) {
	requireHeadless(t)
	pixels := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	pixels.SetNRGBA(0, 0, color.NRGBA{A: 255})
	pixels.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	path := filepath.Join(t.TempDir(), "two.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, pixels); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	for _, source := range []struct {
		name  string
		image assets.Image
	}{
		{"pixels", assets.Image{Pixels: pixels, Opacity: 1}},
		{"path", assets.Image{Path: path, Opacity: 1}},
	} {
		t.Run(source.name, func(t *testing.T) {
			firstPixelated := true
			app := &scriptedApp{layout: func(frame *Frame) {
				claygo.Box(frame.Clay, claygo.Decl{Layout: claygo.LayoutConfig{ChildGap: 10}}, func() {
					for index, id := range []string{"first", "second"} {
						handle := source.image
						handle.Pixelated = firstPixelated == (index == 0)
						claygo.BoxID(frame.Clay, id, claygo.Decl{
							Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(80), Height: claygo.SizingFixed(40)}},
							Image:  claygo.ImageElementConfig{ImageData: handle},
						}, nil)
					}
				})
			}}
			v := newTestScreen(t, Options{Width: 200, Height: 60}, app, VirtualOptions{})
			if err := v.WaitImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			check := func() {
				t.Helper()
				for index, id := range []string{"first", "second"} {
					want := firstPixelated == (index == 0)
					if got := drawnPixelated(t, v, id); got != want {
						t.Fatalf("%s box drew pixelated=%t, want %t", id, got, want)
					}
				}
			}
			check()
			firstPixelated = false
			drawCanvas(t, v)
			check()
		})
	}
}

// drawnPixelated reports whether the middle row of a box showing the black
// and white image holds only those two colors, as nearest sampling leaves it.
func drawnPixelated(t *testing.T, v *Virtual, id string) bool {
	t.Helper()
	box, err := v.Bounds(id)
	if err != nil {
		t.Fatal(err)
	}
	width, _ := v.Size()
	layoutWidth, _ := v.LayoutSize()
	scale := float32(width) / layoutWidth
	pixels := v.Pixels()
	y := int((box.Y + box.Height/2) * scale)
	blended := 0
	for x := int(box.X*scale) + 2; x < int((box.X+box.Width)*scale)-2; x++ {
		red := pixels[(y*width+x)*4]
		if red != 0 && red != 255 {
			blended++
		}
	}
	if blended == 0 {
		return true
	}
	if blended < 8 {
		t.Fatalf("%s box blended only %d pixels: neither smooth nor pixelated", id, blended)
	}
	return false
}
