package sharedlib

import (
	goruntime "runtime"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
	"github.com/befabri/claygo-ui/renderconfig"
)

// SDL3 returns where to look for SDL3: renderconfig.SDL3Path when set,
// otherwise $SDL3_LIBRARY when set, otherwise beside the executable and in the
// usual places.
func SDL3() Library {
	return sdlLibrary(goruntime.GOOS, "SDL3", renderconfig.SDL3Path, "SDL3_LIBRARY")
}

// SDL3TTF returns where to look for SDL3_ttf: renderconfig.SDL3TTFPath when
// set, otherwise $SDL3_TTF_LIBRARY when set, otherwise beside the executable
// and in the usual places.
func SDL3TTF() Library {
	return sdlLibrary(goruntime.GOOS, "SDL3_ttf", renderconfig.SDL3TTFPath, "SDL3_TTF_LIBRARY")
}

// LoadSDL3 loads SDL3 into go-sdl3's sdl package and returns its path.
func LoadSDL3() (string, error) {
	return SDL3().Load(sdl.LoadLibrary)
}

// LoadSDL3TTF loads SDL3_ttf into go-sdl3's ttf package and returns its path.
// Like ttf.LoadLibrary, it leaves the calling goroutine locked to its thread;
// go-sdl3 locks it on every attempt, so each failed one unlocks it again.
func LoadSDL3TTF() (string, error) {
	return SDL3TTF().Load(unlockOnFailure(ttf.LoadLibrary, goruntime.UnlockOSThread))
}

// unlockOnFailure wraps load, which locks the goroutine to its thread on
// every attempt, to unlock it again after each one that fails.
func unlockOnFailure(load func(path string) error, unlock func()) func(path string) error {
	return func(path string) error {
		err := load(path)
		if err != nil {
			unlock()
		}
		return err
	}
}

func sdlLibrary(goos, name, pin, env string) Library {
	library := Library{Path: pin, Env: env, BesideExecutable: true}
	switch goos {
	case "windows":
		library.Names = []string{name + ".dll"}
	case "darwin":
		library.Names = []string{"lib" + name + ".dylib", "lib" + name + ".0.dylib", name + ".framework/" + name}
		library.Dirs = []string{"/opt/homebrew/lib", "/usr/local/lib", "/Library/Frameworks"}
	default:
		library.Names = []string{"lib" + name + ".so.0", "lib" + name + ".so"}
	}
	return library
}
