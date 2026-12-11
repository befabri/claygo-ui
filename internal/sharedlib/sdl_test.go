package sharedlib_test

import (
	"testing"

	puregogen "github.com/Zyko0/purego-gen"
	"github.com/befabri/claygo-ui/internal/sdltest"
	"github.com/befabri/claygo-ui/internal/sharedlib"
)

func TestSDL3LoadsWhereInstalled(t *testing.T) {
	var handle uintptr
	_, err := sharedlib.SDL3().Load(func(path string) (err error) {
		handle, err = puregogen.OpenLibrary(path)
		return err
	})
	if err != nil {
		sdltest.Unavailable(t, "SDL3", err)
	}
	defer puregogen.CloseLibrary(handle)
	if _, err := puregogen.OpenSymbol(handle, "SDL_GetVersion"); err != nil {
		t.Fatalf("loaded SDL3 lacks SDL_GetVersion: %v", err)
	}
}
