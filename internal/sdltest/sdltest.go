// Package sdltest loads SDL for tests, and decides whether a test that cannot
// load it skips or fails.
package sdltest

import (
	"os"
	"testing"

	"github.com/befabri/claygo-ui/internal/sharedlib"
)

// requireEnvironment, set to 1, makes such tests fail, as a check run that
// ships SDL should.
const requireEnvironment = "CLAYGO_UI_REQUIRE_SDL"

// Unavailable skips tb because what could not be loaded, or fails it when
// $CLAYGO_UI_REQUIRE_SDL is 1.
func Unavailable(tb testing.TB, what string, err error) {
	tb.Helper()
	if os.Getenv(requireEnvironment) == "1" {
		tb.Fatalf("%s unavailable with %s=1: %v", what, requireEnvironment, err)
	} else {
		tb.Skipf("%s unavailable: %v", what, err)
	}
}

// LoadSDL loads SDL3 as claygo-ui does, or skips or fails tb as Unavailable
// decides.
func LoadSDL(tb testing.TB) {
	tb.Helper()
	if _, err := sharedlib.LoadSDL3(); err != nil {
		Unavailable(tb, "SDL3", err)
	}
}

// LoadTTF loads SDL3_ttf as claygo-ui does, which leaves the goroutine locked
// to its thread, or skips or fails tb as Unavailable decides.
func LoadTTF(tb testing.TB) {
	tb.Helper()
	if _, err := sharedlib.LoadSDL3TTF(); err != nil {
		Unavailable(tb, "SDL3_ttf", err)
	}
}
