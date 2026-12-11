package runtime

import (
	"fmt"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/internal/sharedlib"
)

func loadSDL() error {
	path, err := sharedlib.LoadSDL3()
	if err != nil {
		return fmt.Errorf("load SDL3 shared library: %w", err)
	}
	if err := bindSDLSystem(path); err != nil {
		_ = sdl.CloseLibrary()
		return err
	}
	return nil
}

// loadTTF loads SDL3_ttf, which locks the calling goroutine to its thread.
func loadTTF() error {
	if _, err := sharedlib.LoadSDL3TTF(); err != nil {
		return fmt.Errorf("load SDL3_ttf shared library: %w", err)
	}
	return nil
}
