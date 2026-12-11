package runtime

import (
	"encoding/binary"
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/internal/sdltest"
)

// A cursor's surface holds straight ARGB, the format SDL makes cursors
// from, and takes the other sizes as alternate images.
func TestCursorSurfaceHoldsStraightARGB(t *testing.T) {
	if headlessErr != nil {
		sdltest.Unavailable(t, "headless SDL", headlessErr)
	}
	picture := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	picture.SetNRGBA(2, 1, color.NRGBA{R: 0x11, G: 0x22, B: 0x33, A: 0x80})
	surface, err := cursorSurface(cursorPicture{image: picture}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer surface.Destroy()
	if surface.W != 3 || surface.H != 2 {
		t.Fatalf("surface %dx%d", surface.W, surface.H)
	}
	pixel := binary.NativeEndian.Uint32(surface.Pixels()[int(surface.Pitch)+8:])
	if pixel != 0x80112233 {
		t.Fatalf("pixel %#08x, want 0x80112233", pixel)
	}
	premultiplied, err := cursorSurface(cursorPicture{image: picture}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer premultiplied.Destroy()
	if pixel := binary.NativeEndian.Uint32(premultiplied.Pixels()[int(premultiplied.Pitch)+8:]); pixel != 0x8009111a {
		t.Fatalf("premultiplied pixel %#08x, want 0x8009111a", pixel)
	}
	pictures := []cursorPicture{drawMagnifier(24, true), drawMagnifier(36, true)}
	withAlternate, err := cursorSurfaces(pictures, false)
	if err != nil {
		t.Fatal(err)
	}
	defer withAlternate.Destroy()
	if images, err := withAlternate.Images(); err != nil || len(images) != 2 || images[1].W != 36 {
		t.Fatalf("surface images %v, %v; want the 24 and its 36 alternate", images, err)
	}
	made, err := createColorCursor(pictures, false)
	if err != nil {
		t.Fatal(err)
	}
	made.Destroy()
}

// SDL hands X11 a color cursor's pixels as they are before 3.4.20, and
// premultiplies them itself from then on.
func TestCursorCachePremultipliesForOldX11Only(t *testing.T) {
	for _, test := range []struct {
		driver  string
		version sdl.Version
		want    bool
	}{
		{"x11", 3_004_018, true},
		{"x11", 3_002_030, true},
		{"x11", 3_004_020, false},
		{"wayland", 3_002_030, false},
		{"windows", 3_002_030, false},
	} {
		if got := newCursorCacheFor(test.driver, test.version, os.Getenv).premultiply; got != test.want {
			t.Errorf("%s %d: premultiply %v", test.driver, test.version, got)
		}
	}
}

// The cursor is shown again when the display's scale changes, for one
// drawn at the old scale to be made at the new one.
func TestVirtualShowsTheCursorAgainAtANewScale(t *testing.T) {
	requireHeadless(t)
	app := &scriptedApp{layout: func(frame *Frame) {
		frame.Input.SetCursor(input.CursorZoomIn)
		box(frame)
	}}
	v := newTestScreen(t, Options{Width: 120, Height: 80}, app, VirtualOptions{})
	shown := &countingHost{host: v.session.host}
	v.session.host = shown
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if v.Cursor() != input.CursorZoomIn || shown.cursors != 1 {
		t.Fatalf("after a frame: cursor %d shown %d times", v.Cursor(), shown.cursors)
	}
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if shown.cursors != 1 {
		t.Fatalf("an unchanged cursor was shown %d times", shown.cursors)
	}
	v.deliver(&sdl.Event{Type: sdl.EVENT_WINDOW_DISPLAY_SCALE_CHANGED})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if v.Cursor() != input.CursorZoomIn || shown.cursors != 2 {
		t.Fatalf("after the scale changed: cursor %d shown %d times, want it shown again", v.Cursor(), shown.cursors)
	}
}

type countingHost struct {
	host
	cursors int
}

func (h *countingHost) SetCursor(cursor input.Cursor) error {
	h.cursors++
	return h.host.SetCursor(cursor)
}
