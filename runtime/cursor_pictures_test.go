package runtime

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"testing"
)

func TestDrawMagnifierDrawsALensAroundItsHotspot(t *testing.T) {
	for _, size := range []int{16, 24, 30, 36, 48, 96} {
		for _, zoomIn := range []bool{true, false} {
			picture := drawMagnifier(size, zoomIn)
			name := fmt.Sprintf("%d zoom in %v", size, zoomIn)
			if picture.image.Rect != image.Rect(0, 0, size, size) {
				t.Fatalf("%s: drawn at %v", name, picture.image.Rect)
			}
			hotX, hotY := picture.hotX, picture.hotY
			if hotX != hotY || hotX < size/3 || hotX > size/2 {
				t.Fatalf("%s: hotspot %d,%d, want the lens's center", name, hotX, hotY)
			}
			at := func(x, y int) color.NRGBA { return picture.image.NRGBAAt(x, y) }
			dark := func(c color.NRGBA) bool { return c.A == 255 && c.R < 64 }
			light := func(c color.NRGBA) bool { return c.A == 255 && c.R > 192 }
			if !dark(at(hotX, hotY)) {
				t.Errorf("%s: the sign's center is %v, want it dark", name, at(hotX, hotY))
			}
			above := at(hotX, hotY-size/8)
			if zoomIn && !dark(above) || !zoomIn && !light(above) {
				t.Errorf("%s: above the center is %v", name, above)
			}
			unit := float64(size) / 24
			if lens := at(int(float64(hotX)+2.5*unit), int(float64(hotY)-2.5*unit)); !light(lens) {
				t.Errorf("%s: the lens is %v, want it light", name, lens)
			}
			if rim := at(hotX, hotY-size*6/24); !dark(rim) {
				t.Errorf("%s: the rim above the lens is %v, want it dark", name, rim)
			}
			if handle := at(hotX+size*6/24, hotY+size*6/24); !dark(handle) {
				t.Errorf("%s: the handle is %v, want it dark", name, handle)
			}
			for _, corner := range []image.Point{{0, 0}, {size - 1, 0}, {0, size - 1}, {size - 1, size - 1}} {
				if c := at(corner.X, corner.Y); c.A != 0 {
					t.Errorf("%s: corner %v is %v, want it clear", name, corner, c)
				}
			}
			for y := range size {
				for x := range size {
					if c := at(x, y); c.R != c.G || c.G != c.B {
						t.Fatalf("%s: %d,%d is %v, want gray", name, x, y, c)
					}
				}
			}
		}
	}
}

// Each driver gets the images its SDL shows crisply at the display scale:
// on Wayland, one sized in window units and one in pixels; on macOS, one
// per likely density; elsewhere one in pixels.
func TestCursorSizingPicksImagesPerDriver(t *testing.T) {
	theme := []cursorPicture{themePicture(24, 11), themePicture(30, 13), themePicture(36, 16), themePicture(48, 22)}
	sparse := []cursorPicture{themePicture(32, 14), themePicture(64, 28)}
	for _, test := range []struct {
		name   string
		sizing cursorSizing
		themed []cursorPicture
		want   []string
	}{
		{"wayland drawn at 1.5", cursorSizing{driver: "wayland", scale: 1.5}, nil, []string{"drawn 24", "drawn 36"}},
		{"wayland drawn at 1", cursorSizing{driver: "wayland", scale: 1}, nil, []string{"drawn 24"}},
		{"wayland drawn at 2 for size 32", cursorSizing{driver: "wayland", scale: 2, size: 32}, nil, []string{"drawn 32", "drawn 64"}},
		{"wayland themed at 1.5", cursorSizing{driver: "wayland", scale: 1.5, size: 24}, theme, []string{"theme 36 at 24 hot 11", "theme 36 at 36 hot 16"}},
		{"wayland themed at 1.25", cursorSizing{driver: "wayland", scale: 1.25, size: 24}, theme, []string{"theme 30 at 24 hot 10", "theme 30 at 30 hot 13"}},
		{"wayland themed at 1", cursorSizing{driver: "wayland", scale: 1, size: 24}, theme, []string{"theme 24 at 24 hot 11"}},
		{"wayland sparse theme at 1.5", cursorSizing{driver: "wayland", scale: 1.5, size: 24}, sparse, []string{"theme 32 at 21 hot 9", "theme 32 at 32 hot 14"}},
		{"x11 with XCURSOR_SIZE", cursorSizing{driver: "x11", scale: 1.5, size: 24}, theme, []string{"theme 24 at 24 hot 11"}},
		{"x11 without XCURSOR_SIZE", cursorSizing{driver: "x11", scale: 1.5}, theme, []string{"theme 36 at 36 hot 16"}},
		{"x11 nearest of a tie", cursorSizing{driver: "x11", scale: 1.75}, theme, []string{"theme 36 at 36 hot 16"}},
		{"x11 drawn", cursorSizing{driver: "x11", scale: 2}, nil, []string{"drawn 48"}},
		{"a stray size is bounded", cursorSizing{driver: "x11", scale: 1, size: 40000}, nil, []string{"drawn 1024"}},
		{"a negative size is unset", cursorSizing{driver: "x11", scale: 1, size: -5}, nil, []string{"drawn 24"}},
		{"windows at 1.5", cursorSizing{driver: "windows", scale: 1.5}, nil, []string{"drawn 36"}},
		{"windows unknown scale", cursorSizing{driver: "windows"}, nil, []string{"drawn 24"}},
		{"macOS at 2", cursorSizing{driver: "cocoa", scale: 2}, nil, []string{"drawn 24", "drawn 48"}},
		{"macOS at 1.5", cursorSizing{driver: "cocoa", scale: 1.5}, nil, []string{"drawn 24", "drawn 48", "drawn 36"}},
	} {
		draw := func(size int) cursorPicture {
			picture := drawMagnifier(size, true)
			picture.size = -1
			return picture
		}
		var got []string
		for _, picture := range test.sizing.pictures(test.themed, draw) {
			if picture.width() != picture.height() {
				t.Fatalf("%s: %dx%d picture", test.name, picture.width(), picture.height())
			}
			if picture.size < 0 {
				got = append(got, fmt.Sprintf("drawn %d", picture.width()))
			} else {
				got = append(got, fmt.Sprintf("theme %d at %d hot %d", picture.size, picture.width(), picture.hotX))
			}
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
}

func themePicture(size, hot int) cursorPicture {
	picture := image.NewNRGBA(image.Rect(0, 0, size, size))
	return cursorPicture{image: picture, hotX: hot, hotY: hot, size: size}
}

// Resizing averages the pixels a new one covers, weighted by their alpha,
// so clear pixels add no color.
func TestResizePictureAveragesCoveredPixels(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	source.SetNRGBA(0, 0, color.NRGBA{R: 200, A: 255})
	source.SetNRGBA(1, 0, color.NRGBA{B: 100, A: 255})
	source.SetNRGBA(2, 0, color.NRGBA{G: 255, A: 255})
	source.SetNRGBA(2, 1, color.NRGBA{G: 255, A: 255})
	source.SetNRGBA(3, 0, color.NRGBA{G: 255, A: 255})
	source.SetNRGBA(3, 1, color.NRGBA{G: 255, A: 255})
	resized := resizePicture(cursorPicture{image: source, hotX: 3, hotY: 1}, 2, 1)
	if got := resized.image.NRGBAAt(0, 0); got != (color.NRGBA{R: 100, B: 50, A: 128}) {
		t.Errorf("left half %v", got)
	}
	if got := resized.image.NRGBAAt(1, 0); got != (color.NRGBA{G: 255, A: 255}) {
		t.Errorf("right half %v", got)
	}
	if resized.hotX != 1 || resized.hotY != 0 {
		t.Errorf("hotspot %d,%d, want 1,0", resized.hotX, resized.hotY)
	}
	if same := resizePicture(cursorPicture{image: source}, 4, 2); same.image != source {
		t.Error("resizing to the same size copied the image")
	}
}
