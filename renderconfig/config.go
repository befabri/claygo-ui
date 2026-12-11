// Package renderconfig holds the SDL overrides: the renderer driver, and the
// paths SDL3 and SDL3_ttf are pinned to.
package renderconfig

import (
	"math"
	"os"
	"strings"
)

// SDL3Path and SDL3TTFPath pin SDL3 and SDL3_ttf to absolute paths: when set,
// each loads from there or not at all, and $SDL3_LIBRARY and
// $SDL3_TTF_LIBRARY are ignored. Those variables, set empty, count as unset. Packagers set them at build time with
//
//	-ldflags "-X github.com/befabri/claygo-ui/renderconfig.SDL3Path=/abs/libSDL3.so.0 -X github.com/befabri/claygo-ui/renderconfig.SDL3TTFPath=/abs/libSDL3_ttf.so.0"
//
// and a program may also set them before runtime.Run or runtime.StartHeadless.
var (
	SDL3Path    string
	SDL3TTFPath string
)

// DriverEnvironment names the SDL renderer override variable.
const DriverEnvironment = "CLAYGO_UI_RENDER_DRIVER"

// Driver returns the configured SDL renderer name, or empty for automatic selection.
func Driver() string {
	return strings.TrimSpace(os.Getenv(DriverEnvironment))
}

// WindowSize converts a fixed layout dimension to SDL window coordinates at
// the application UI scale. Framebuffer pixel density is applied separately by
// SDL when a high-density window is created.
func WindowSize(layout int, scale float32) int {
	return max(1, int(math.Ceil(float64(layout)*float64(scale))))
}
