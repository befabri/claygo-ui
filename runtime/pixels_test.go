package runtime

import (
	"testing"

	"github.com/befabri/claygo"
)

var (
	opaqueRed   = claygo.RGBA(255, 0, 0, 255)
	opaqueBlue  = claygo.RGBA(0, 0, 255, 255)
	opaqueGreen = claygo.RGBA(0, 255, 0, 255)
)

func fixedLayout(width, height float32) claygo.LayoutConfig {
	return claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(width), Height: claygo.SizingFixed(height)}}
}

// layoutScreen is a transparent virtual screen that draws layout each frame.
func layoutScreen(t *testing.T, width, height int, layout func(*claygo.Context)) *Virtual {
	t.Helper()
	requireHeadless(t)
	app := &scriptedApp{layout: func(frame *Frame) { layout(frame.Clay) }}
	v := newTestScreen(t, Options{Width: width, Height: height, Surface: SurfaceOverlay}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	return v
}

type pixelCheck struct {
	x, y int
	want [4]uint8
}

// checkPixels compares pixels of the screen within a tolerance per channel.
func checkPixels(t *testing.T, v *Virtual, tolerance int, checks ...pixelCheck) {
	t.Helper()
	width, _ := v.Size()
	pixels := v.Pixels()
	for _, check := range checks {
		offset := (check.y*width + check.x) * 4
		got := [4]uint8(pixels[offset : offset+4])
		for i := range got {
			if delta := int(got[i]) - int(check.want[i]); delta < -tolerance || delta > tolerance {
				t.Errorf("pixel (%d, %d) = %v, want %v", check.x, check.y, got, check.want)
				break
			}
		}
	}
}
