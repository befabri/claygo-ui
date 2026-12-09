package runtime

import (
	"errors"
	"fmt"
	"os"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/renderconfig"
)

// SurfaceMode selects how the compositor presents a window.
type SurfaceMode uint8

const (
	// SurfaceWindow is a regular compositor-managed application window.
	SurfaceWindow SurfaceMode = iota
	// SurfaceOverlay is a centered, fixed-size layer-shell surface.
	SurfaceOverlay
	// SurfaceFullscreenOverlay covers the output for modal backdrops.
	SurfaceFullscreenOverlay
	// SurfaceCanvas is a persistent, output-sized Hyprland shell surface.
	// It reserves a band and takes temporary focus through native focus grabs.
	SurfaceCanvas
)

// DockEdge selects the edge a dock is anchored to.
type DockEdge uint8

const (
	DockTop DockEdge = iota
	DockBottom
)

// DockOptions positions the rendered strip using layout-unit margins outside
// its reserved zone: Margin from the anchored edge and Inset from the sides.
type DockOptions struct {
	Edge   DockEdge
	Margin int
	Inset  int
}

// PlatformSurface is the native surface Options.ShellSurface attaches to a
// window. One that also stages canvases and focus grabs, or conceals itself
// while it waits to go away, is driven through those too.
type PlatformSurface interface {
	Close()
	// Err reports an asynchronous native surface failure to the event loop.
	Err() error
}

// ErrShellSurfaceUnavailable is returned by an Options.ShellSurface that the
// compositor cannot host; an overlay then opens as a centered utility window.
var ErrShellSurfaceUnavailable = errors.New("shell surface unavailable")

// DockRequest describes the rendered strip geometry in layout units. Zero Width
// spans the output and positive Width is centered on the anchored edge.
type DockRequest struct {
	Height int
	// Margin is the gap from the anchored edge and Inset the gap from the
	// sides, both outside the rendered strip.
	Margin int
	Inset  int
	Width  int
	// Exclusive reserves space from tiled windows; zero reserves Height, and a
	// smaller value lets the rendered strip overlap them.
	Exclusive int
}

// concealable surfaces stop taking pointer input while they wait to go away.
type concealable interface {
	Conceal()
}

// surfaceTakesKeyboard reports whether a surface starts with exclusive
// keyboard focus; a canvas takes focus only through a temporary grab.
func surfaceTakesKeyboard(mode SurfaceMode) bool {
	return mode != SurfaceCanvas
}

// dockSurfaceSize is the strip's size request; a zero width means the
// compositor's.
func dockSurfaceSize(request DockRequest) (width, height int) {
	return max(request.Width, 0), request.Height
}

// dockExclusiveZone defaults to Height; the compositor adds the configured
// margin to the reserved zone.
func dockExclusiveZone(request DockRequest) int {
	if request.Exclusive > 0 {
		return request.Exclusive
	}
	return request.Height
}

// DockPlacement describes the rendered dock band and the rows reserved for it.
// It does not describe the persistent canvas, which always spans its output.
type DockPlacement struct {
	X, Y, Width, Height int
	// Reserved is the exclusive zone plus the edge margin, as the layer-shell
	// protocol reserves it.
	Reserved int
}

// PlaceDock places a rendered strip on an output. A spanning strip fills
// the output between its side insets; a fixed width is centered. Application
// layout and compositor checks use this same band placement.
func PlaceDock(request DockRequest, edge DockEdge, outputWidth, outputHeight int) DockPlacement {
	width, height := dockSurfaceSize(request)
	margin, inset := max(request.Margin, 0), max(request.Inset, 0)
	placement := DockPlacement{Height: height, Reserved: dockExclusiveZone(request) + margin}
	if width == 0 {
		placement.X, placement.Width = inset, max(outputWidth-2*inset, 0)
	} else {
		placement.X, placement.Width = (outputWidth-width)/2, width
	}
	placement.Y = margin
	if edge == DockBottom {
		placement.Y = outputHeight - margin - height
	}
	return placement
}

type windowResources struct {
	window   *sdl.Window
	renderer *sdl.Renderer
	platform PlatformSurface
}

func (r *windowResources) close() {
	if r.platform != nil {
		r.platform.Close()
	}
	if r.renderer != nil {
		r.renderer.Destroy()
	}
	if r.window != nil {
		r.window.Destroy()
	}
}

func createWindowResources(options Options) (*windowResources, error) {
	if options.Surface != SurfaceWindow && sdl.GetCurrentVideoDriver() == "wayland" {
		resources, err := createWindowWithProperties(options, true)
		if err != nil {
			return nil, err
		}
		err = ErrShellSurfaceUnavailable
		if options.ShellSurface != nil {
			var surface PlatformSurface
			if surface, err = options.ShellSurface(resources.window, options); err == nil {
				resources.platform = surface
				return resources, nil
			}
		}
		resources.close()
		if options.Surface == SurfaceCanvas || !errors.Is(err, ErrShellSurfaceUnavailable) {
			return nil, fmt.Errorf("create Wayland surface: %w", err)
		}
		fmt.Fprintln(os.Stderr, "runtime: no shell surface; using a centered utility window")
	}
	if options.Surface == SurfaceCanvas {
		return nil, errors.New("canvas requires Wayland and the Hyprland shell protocols")
	}
	return createWindowWithProperties(options, false)
}

func createWindowWithProperties(options Options, customWaylandRole bool) (*windowResources, error) {
	props, err := sdl.NewProperties(windowCreationProperties(options, customWaylandRole))
	if err != nil {
		return nil, fmt.Errorf("create SDL3 window properties: %w", err)
	}
	defer props.Destroy()
	window, err := sdl.CreateWindowWithProperties(props)
	if err != nil {
		return nil, fmt.Errorf("create SDL3 window: %w", err)
	}
	driver := renderconfig.Driver()
	renderer, err := window.CreateRenderer(driver)
	if err != nil {
		window.Destroy()
		return nil, fmt.Errorf("create SDL3 renderer %q: %w", driver, err)
	}
	return &windowResources{window: window, renderer: renderer}, nil
}

func windowCreationProperties(options Options, customWaylandRole bool) map[string]any {
	properties := map[string]any{
		"SDL.window.create.title":              options.Title,
		"SDL.window.create.width":              options.Width,
		"SDL.window.create.height":             options.Height,
		"SDL.window.create.high_pixel_density": true,
	}
	if options.Surface != SurfaceWindow {
		properties["SDL.window.create.transparent"] = true
	}
	if customWaylandRole {
		properties["SDL.window.create.wayland.surface_role_custom"] = true
	} else if options.Surface != SurfaceWindow {
		properties["SDL.window.create.always_on_top"] = true
		properties["SDL.window.create.utility"] = true
		properties["SDL.window.create.x"] = int64(sdl.WINDOWPOS_CENTERED)
		properties["SDL.window.create.y"] = int64(sdl.WINDOWPOS_CENTERED)
		if options.Surface == SurfaceFullscreenOverlay {
			properties["SDL.window.create.fullscreen"] = true
		}
	} else {
		properties["SDL.window.create.resizable"] = true
	}
	return properties
}
