// Package uibench provides renderer targets shared by UI interaction benchmarks.
package uibench

import (
	"fmt"
	"os"
	"strings"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/renderconfig"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
)

// Mode selects the interaction renderer target.
type Mode string

const (
	// Software renders into an in-memory SDL surface.
	Software Mode = "software"
	// Window renders through the compositor-selected SDL backend.
	Window Mode = "window"
)

// ModeFromEnvironment returns the configured interaction renderer mode.
func ModeFromEnvironment() (Mode, error) {
	switch mode := Mode(strings.TrimSpace(os.Getenv("CLAYGO_UI_INTERACTION_RENDERER"))); mode {
	case "", Software:
		return Software, nil
	case Window:
		return Window, nil
	default:
		return "", fmt.Errorf("CLAYGO_UI_INTERACTION_RENDERER must be software or window")
	}
}

// Target owns a configured Clay renderer and its underlying SDL resources.
type Target struct {
	Renderer *clayrenderer.Renderer
	closeSDL func()
}

// NewTarget creates a production-scale renderer target.
func NewTarget(mode Mode, title string, logicalWidth, logicalHeight int, scale float32) (*Target, error) {
	// SDL window coordinates include application scale; display density affects the framebuffer separately.
	windowWidth := renderconfig.WindowSize(logicalWidth, scale)
	windowHeight := renderconfig.WindowSize(logicalHeight, scale)
	var sdlRenderer *sdl.Renderer
	var closeTarget func()
	switch mode {
	case Software:
		surface, err := sdl.CreateSurface(windowWidth, windowHeight, sdl.PIXELFORMAT_RGBA32)
		if err != nil {
			return nil, err
		}
		sdlRenderer, err = surface.CreateSoftwareRenderer()
		if err != nil {
			surface.Destroy()
			return nil, err
		}
		closeTarget = func() {
			sdlRenderer.Destroy()
			surface.Destroy()
		}
	case Window:
		requestedDriver := renderconfig.Driver()
		window, err := sdl.CreateWindow(title, windowWidth, windowHeight,
			sdl.WINDOW_TRANSPARENT|sdl.WINDOW_HIGH_PIXEL_DENSITY|sdl.WINDOW_BORDERLESS|sdl.WINDOW_UTILITY)
		if err != nil {
			return nil, err
		}
		sdlRenderer, err = window.CreateRenderer(requestedDriver)
		if err != nil {
			window.Destroy()
			return nil, err
		}
		name, err := sdlRenderer.Name()
		if err != nil || windowRendererUnexpectedlySoftware(requestedDriver, name) {
			sdlRenderer.Destroy()
			window.Destroy()
			return nil, fmt.Errorf("SDL window renderer selection failed or fell back unexpectedly: name=%q error=%v", name, err)
		}
		closeTarget = func() {
			sdlRenderer.Destroy()
			window.Destroy()
		}
	default:
		return nil, fmt.Errorf("unsupported interaction renderer %q", mode)
	}
	outputWidth, outputHeight, err := sdlRenderer.RenderOutputSize()
	if err != nil {
		closeTarget()
		return nil, err
	}
	rendererOptions := clayrenderer.Options{Transparent: true}
	if mode == Window {
		rendererOptions.Diagnostics = os.Stderr
	}
	renderer, err := clayrenderer.New(sdlRenderer, rendererOptions)
	if err != nil {
		closeTarget()
		return nil, err
	}
	renderer.Configure(int32(logicalWidth), int32(logicalHeight), outputWidth, outputHeight)
	return &Target{Renderer: renderer, closeSDL: closeTarget}, nil
}

func windowRendererUnexpectedlySoftware(requested, selected string) bool {
	return strings.EqualFold(selected, "software") && !strings.EqualFold(requested, "software")
}

// Close destroys the SDL target.
func (t *Target) Close() {
	if t == nil || t.closeSDL == nil {
		return
	}
	t.Renderer.Close()
	t.closeSDL()
	t.closeSDL = nil
}
