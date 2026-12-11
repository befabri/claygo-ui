package runtime

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
)

func TestVirtualBackgroundsDrawUnderImagesAndMeshes(t *testing.T) {
	half := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 4 {
			half.SetNRGBA(x, y, color.NRGBA{G: 255, A: 255})
		}
	}
	triangle := clayrenderer.Mesh{Vertices: []clayrenderer.MeshVertex{
		{Position: claygo.Vector2{}, Color: opaqueGreen},
		{Position: claygo.Vector2{X: 1}, Color: opaqueGreen},
		{Position: claygo.Vector2{Y: 1}, Color: opaqueGreen},
	}}
	v := layoutScreen(t, 120, 80, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{ChildGap: 20}}, func() {
			claygo.Box(clay, claygo.Decl{
				Layout: fixedLayout(40, 40), BackgroundColor: opaqueBlue, CornerRadius: claygo.UniformCornerRadius(10),
				Image: claygo.ImageElementConfig{ImageData: assets.Image{Pixels: half, Opacity: 1}},
			}, nil)
			claygo.Box(clay, claygo.Decl{
				Layout: fixedLayout(40, 40), BackgroundColor: opaqueBlue,
				Custom: claygo.CustomElementConfig{CustomData: triangle},
			}, nil)
		})
	})
	green, blue := [4]uint8{0, 255, 0, 255}, [4]uint8{0, 0, 255, 255}
	checkPixels(t, v, 1,
		pixelCheck{5, 20, green}, pixelCheck{35, 20, blue}, pixelCheck{39, 0, [4]uint8{}},
		pixelCheck{65, 5, green}, pixelCheck{95, 35, blue},
	)
}

func TestVirtualImageBackgroundIsItsPlaceholder(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "red.png")
	red := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			red.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, red); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	box := func(clay *claygo.Context, path string, background claygo.Color) {
		claygo.Box(clay, claygo.Decl{
			Layout: fixedLayout(40, 40), BackgroundColor: background,
			Image: claygo.ImageElementConfig{ImageData: assets.Image{Path: path, Opacity: 1}},
		}, nil)
	}
	v := layoutScreen(t, 160, 80, func(clay *claygo.Context) {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{ChildGap: 10}}, func() {
			box(clay, path, opaqueBlue)
			box(clay, filepath.Join(directory, "missing.png"), opaqueBlue)
			box(clay, filepath.Join(directory, "missing-too.png"), claygo.Color{})
		})
	})
	blue := [4]uint8{0, 0, 255, 255}
	checkPixels(t, v, 0, pixelCheck{20, 20, blue}, pixelCheck{70, 20, blue})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := v.WaitImages(ctx); err != nil {
		t.Fatal(err)
	}
	checkPixels(t, v, 0, pixelCheck{20, 20, [4]uint8{255, 0, 0, 255}}, pixelCheck{70, 20, blue})
	width, _ := v.Size()
	if alpha := v.Pixels()[(20*width+120)*4+3]; alpha != 180 {
		t.Fatalf("an image without a background lost its placeholder: alpha %d", alpha)
	}
}
