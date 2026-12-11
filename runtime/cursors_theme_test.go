//go:build unix

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/internal/sdltest"
)

// The cache makes each cursor once per scale, reads the settings and each
// shape's theme once, reports their errors once, and draws a cursor the
// theme cannot give.
func TestCursorCacheMakesEachCursorOnce(t *testing.T) {
	if headlessErr != nil {
		sdltest.Unavailable(t, "headless SDL", headlessErr)
	}
	dir := t.TempDir()
	broken := filepath.Join(dir, "Fixture", "cursors", "zoom-in")
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("Xcur"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeXcursor(t, filepath.Join(dir, "Fixture", "cursors", "zoom-out"), []xcursorFixture{{nominal: 30, width: 30, height: 30, hotX: 13, hotY: 13, argb: 0xff000000}})
	env := map[string]string{"XCURSOR_PATH": dir}
	c := newCursorCacheFor("x11", 3_004_022, func(key string) string { return env[key] })
	defer c.destroy()
	reads := 0
	c.settings = func() (cursorSettings, error) {
		reads++
		return cursorSettings{theme: "Fixture", size: 30}, errors.New("no libXcursor")
	}

	zoomIn, err := c.madeFor(input.CursorZoomIn, 1)
	if zoomIn == nil || err == nil || !strings.Contains(err.Error(), "no libXcursor") || !strings.Contains(err.Error(), broken) {
		t.Fatalf("first zoom-in: %v, %v; want a drawn cursor and both errors", zoomIn, err)
	}
	if again, err := c.madeFor(input.CursorZoomIn, 1); again != zoomIn || err != nil {
		t.Fatalf("second zoom-in: %v, %v; want the same cursor and no error", again, err)
	}
	if scaled, err := c.madeFor(input.CursorZoomIn, 2); scaled == nil || scaled == zoomIn || err != nil {
		t.Fatalf("zoom-in at 2: %v, %v; want another cursor and no error", scaled, err)
	}
	zoomOut, err := c.madeFor(input.CursorZoomOut, 1)
	if zoomOut == nil || err != nil {
		t.Fatalf("zoom-out: %v, %v", zoomOut, err)
	}
	if themed := c.themed[input.CursorZoomOut]; len(themed) != 1 || themed[0].size != 30 {
		t.Fatalf("zoom-out's theme images %+v, want the 30-pixel one", themed)
	}
	if reads != 1 || len(c.made) != 3 {
		t.Fatalf("settings read %d times, %d cursors made; want 1 and 3", reads, len(c.made))
	}
	c.destroy()
	if len(c.made) != 0 || len(c.system) != 0 {
		t.Fatalf("destroy left %d made and %d system cursors", len(c.made), len(c.system))
	}
}
