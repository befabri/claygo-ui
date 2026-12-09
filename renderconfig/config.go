// Package renderconfig reads the SDL renderer override.
package renderconfig

import (
	"math"
	"os"
	"strings"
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
