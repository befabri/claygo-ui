package uibench

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
)

// pinnedFonts fixes the faces against which visual golden hashes are measured.
var pinnedFonts = map[string]string{
	"CLAYGO_UI_FONT":               "/usr/share/fonts/liberation/LiberationSans-Regular.ttf",
	"CLAYGO_UI_FONT_BOLD":          "/usr/share/fonts/liberation/LiberationSans-Bold.ttf",
	"CLAYGO_UI_FONT_MONO":          "/usr/share/fonts/Adwaita/AdwaitaMono-Regular.ttf",
	"CLAYGO_UI_FONT_MONO_BOLD":     "/usr/share/fonts/Adwaita/AdwaitaMono-Bold.ttf",
	"CLAYGO_UI_FONT_FALLBACK":      "/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
	"CLAYGO_UI_FONT_FALLBACK_BOLD": "/usr/share/fonts/noto-cjk/NotoSansCJK-Bold.ttc",
}

// SetFontEnvironment installs the deterministic fonts used by visual tests and
// interaction benchmarks.
func SetFontEnvironment(setenv func(string, string)) {
	for variable, path := range pinnedFonts {
		setenv(variable, path)
	}
}

// RequirePinnedFonts skips when a face required for deterministic rendering
// is absent; REQUIRE_PINNED_FONTS=1 fails instead.
func RequirePinnedFonts(tb testing.TB) {
	tb.Helper()
	for _, path := range pinnedFonts {
		if _, err := os.Stat(path); err != nil {
			if os.Getenv("REQUIRE_PINNED_FONTS") == "1" {
				tb.Fatalf("visual goldens need %s: %v", path, err)
			}
			tb.Skipf("visual goldens need %s: %v", path, err)
		}
	}
}

// ConfigureClay installs production capacities. Callers must serialize access
// to Clay globals and register the returned restoration function as cleanup.
func ConfigureClay(maxElements, maxMeasuredWords int32) func() {
	previousContext := claygo.GetCurrentContext()
	claygo.SetCurrentContext(nil)
	previousElements := claygo.GetMaxElementCount()
	previousWords := claygo.GetMaxMeasureTextCacheWordCount()
	claygo.SetMaxElementCount(maxElements)
	claygo.SetMaxMeasureTextCacheWordCount(maxMeasuredWords)
	return func() {
		claygo.SetCurrentContext(nil)
		claygo.SetMaxElementCount(previousElements)
		claygo.SetMaxMeasureTextCacheWordCount(previousWords)
		claygo.SetCurrentContext(previousContext)
	}
}

// TextInput sends an SDL text event while retaining its pointer-backed bytes through Handle.
func TextInput(state *input.State, value string) {
	type rawTextInputEvent struct {
		Type      sdl.EventType
		Reserved  uint32
		Timestamp uint64
		WindowID  sdl.WindowID
		Text      *byte
	}
	encoded := append([]byte(value), 0)
	var event sdl.Event
	*(*rawTextInputEvent)(unsafe.Pointer(&event)) = rawTextInputEvent{Type: sdl.EVENT_TEXT_INPUT, Text: &encoded[0]}
	state.Handle(&event)
	runtime.KeepAlive(encoded)
}

// KeyDown sends an SDL key-down event through state.
func KeyDown(state *input.State, key sdl.Keycode, modifier sdl.Keymod) {
	var event sdl.Event
	*(*sdl.KeyboardEvent)(unsafe.Pointer(&event)) = sdl.KeyboardEvent{
		Type: sdl.EVENT_KEY_DOWN, Key: key, Mod: modifier,
	}
	state.Handle(&event)
}

// WindowEvent sends an SDL window event, a focus change for one, through
// state.
func WindowEvent(state *input.State, eventType sdl.EventType) {
	var event sdl.Event
	*(*sdl.WindowEvent)(unsafe.Pointer(&event)) = sdl.WindowEvent{Type: eventType}
	state.Handle(&event)
}

// MouseButton sends an SDL mouse-button event through state.
func MouseButton(state *input.State, eventType sdl.EventType, button uint8, x, y float32) {
	var event sdl.Event
	*(*sdl.MouseButtonEvent)(unsafe.Pointer(&event)) = sdl.MouseButtonEvent{
		Type: eventType, Button: button, X: x, Y: y,
	}
	state.Handle(&event)
}

// MouseMotion sends an SDL mouse-motion event through state.
func MouseMotion(state *input.State, x, y float32) {
	var event sdl.Event
	*(*sdl.MouseMotionEvent)(unsafe.Pointer(&event)) = sdl.MouseMotionEvent{
		Type: sdl.EVENT_MOUSE_MOTION, X: x, Y: y,
	}
	state.Handle(&event)
}

// MouseWheel sends an SDL mouse-wheel event through state.
func MouseWheel(state *input.State, y, mouseX, mouseY float32) {
	var event sdl.Event
	*(*sdl.MouseWheelEvent)(unsafe.Pointer(&event)) = sdl.MouseWheelEvent{
		Type: sdl.EVENT_MOUSE_WHEEL, Y: y, MouseX: mouseX, MouseY: mouseY, Direction: sdl.MOUSEWHEEL_NORMAL,
	}
	state.Handle(&event)
}

// Bounds returns the nonempty layout box for id.
func Bounds(clay *claygo.Context, id string) (claygo.BoundingBox, error) {
	data := clay.GetElementData(claygo.GetElementID(id))
	if !data.Found || data.BoundingBox.Width <= 0 || data.BoundingBox.Height <= 0 {
		return claygo.BoundingBox{}, fmt.Errorf("interaction target %q has no bounds: %#v", id, data)
	}
	return data.BoundingBox, nil
}

// MoveTo moves the pointer to fractional coordinates within id.
func MoveTo(clay *claygo.Context, state *input.State, id string, xRatio, yRatio float32) error {
	box, err := Bounds(clay, id)
	if err != nil {
		return err
	}
	MouseMotion(state, box.X+box.Width*xRatio, box.Y+box.Height*yRatio)
	return nil
}

// Click presses and releases button at fractional coordinates within id.
func Click(clay *claygo.Context, state *input.State, id string, button uint8, xRatio, yRatio float32) error {
	box, err := Bounds(clay, id)
	if err != nil {
		return err
	}
	x, y := box.X+box.Width*xRatio, box.Y+box.Height*yRatio
	MouseButton(state, sdl.EVENT_MOUSE_BUTTON_DOWN, button, x, y)
	MouseButton(state, sdl.EVENT_MOUSE_BUTTON_UP, button, x, y)
	return nil
}

// ExploreBudget returns the seed and step count for an exploration walk:
// the given defaults, or EXPLORE_SEED and EXPLORE_STEPS when set.
func ExploreBudget(tb testing.TB, seed int64, steps int) (int64, int) {
	tb.Helper()
	if raw := os.Getenv("EXPLORE_SEED"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			tb.Fatalf("EXPLORE_SEED: %v", err)
		}
		seed = parsed
	}
	if raw := os.Getenv("EXPLORE_STEPS"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			tb.Fatalf("EXPLORE_STEPS must be a positive count: %q", raw)
		}
		steps = parsed
	}
	return seed, steps
}
