// Package sharedlib decides where shared libraries such as SDL3 and SDL3_ttf
// are loaded from, handing the system's loader absolute paths only, except for
// a last bare-name search on Linux and the BSDs.
//
// A pinned path, typically compiled in with -ldflags -X, is the only place
// tried when set, and so is an environment variable that a Library names and
// the environment sets. Otherwise the library is looked for beside the
// executable when enabled: in ../lib and its folder on Linux, in
// Contents/Frameworks and its folder in a macOS bundle, and in its folder on
// Windows. Then it is looked for in the Library's Dirs and last, on Unix
// systems other than macOS, by bare name through the system's loader.
//
// On Windows a DLL's dependencies are looked for only beside it and in
// System32, and the first Load restricts the whole process's search for DLLs
// loaded by bare name, as SDL loads vulkan-1.dll and others later, to the
// executable's folder, System32 and folders added with AddDllDirectory.
//
// The environment and the executable's folder load native code with the
// program's privileges. A program running with raised privileges (setuid,
// setgid, or file capabilities on Linux) tries only pinned paths and the
// system's loader. One that is elevated, or runs with an
// untrusted environment or install folder, should pin its libraries. In a
// macOS app bundle, sign the bundled libraries and keep library validation
// on.
package sharedlib

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"unicode"
)

// Library names a shared library and where to look for it.
type Library struct {
	// Path pins the library to an absolute path, typically one a packager
	// compiles in with -ldflags -X. When set, it is the only place tried.
	Path string
	// Env names an environment variable a developer may set to the library's
	// absolute path, which is then the only place tried. An empty or blank
	// value counts as unset.
	Env string
	// BesideExecutable looks for Names beside the executable.
	BesideExecutable bool
	// Dirs are absolute folders Names are looked for in after the
	// executable's.
	Dirs []string
	// Names are the library's file names. On Unix systems other than macOS
	// they are last handed to the system's loader as they are.
	Names []string
}

// Load calls open on each candidate that exists, in turn, and returns the
// first one open accepts. On Windows it first loads each candidate with
// LoadLibraryEx, which looks for the DLL's dependencies only beside it and in
// System32, so that open loading the same path reuses that module. A pinned or
// environment path's failure is returned as is; otherwise the error lists
// every candidate tried and why each failed.
func (l Library) Load(open func(path string) error) (string, error) {
	exe, exeErr := executable()
	return l.load(open, platform{
		goos:     goruntime.GOOS,
		exe:      exe,
		exeErr:   exeErr,
		secure:   secureMode(),
		restrict: restrictSearch,
		preload:  preload,
	})
}

type platform struct {
	goos, exe string
	exeErr    error
	// secure is set when the program runs with raised privileges: setuid,
	// setgid, or with file capabilities.
	secure   bool
	restrict func() error
	preload  func(path string) (release func(), err error)
}

type candidate struct {
	path, source string
	system       bool
	// skipped, when set, is why the candidate could not even be named.
	skipped error
}

type attempt struct {
	candidate
	err error
}

func (a attempt) Error() string {
	if a.path == "" {
		return fmt.Sprintf("%s: %s", a.source, printable(a.err.Error()))
	}
	return fmt.Sprintf("%q (%s): %s", a.path, a.source, printable(a.err.Error()))
}

func (a attempt) Unwrap() error { return a.err }

type loadError []attempt

func (e loadError) Error() string {
	var b strings.Builder
	b.WriteString("none of these loaded:")
	for _, a := range e {
		b.WriteString("\n\t" + a.Error())
	}
	return b.String()
}

var (
	errNotFound    = errors.New("not found")
	errNotAbsolute = errors.New("not an absolute path")
)

func (l Library) load(open func(string) error, p platform) (string, error) {
	candidates, override := l.candidates(p)
	if len(candidates) == 0 {
		if p.secure {
			return "", errors.New("nothing to load: running with raised privileges, which allows only a pinned path or, on Linux and the BSDs, the system's loader")
		}
		return "", errors.New("nothing to load: no path, environment variable or name")
	}
	if p.restrict != nil {
		if err := p.restrict(); err != nil {
			return "", fmt.Errorf("restrict the DLL search path: %w", err)
		}
	}
	var failed loadError
	for _, c := range candidates {
		err := c.try(open, p.preload)
		if err == nil {
			return c.path, nil
		}
		if override {
			return "", attempt{c, err}
		}
		failed = append(failed, attempt{c, err})
	}
	return "", failed
}

func (c candidate) try(open func(string) error, preload func(string) (func(), error)) error {
	if c.skipped != nil {
		return c.skipped
	}
	if c.system {
		return open(c.path)
	}
	if !filepath.IsAbs(c.path) {
		return errNotAbsolute
	}
	if _, err := os.Stat(c.path); errors.Is(err, fs.ErrNotExist) {
		return errNotFound
	} else if err != nil {
		return err
	}
	if preload != nil {
		release, err := preload(c.path)
		if err != nil {
			return err
		}
		defer release()
	}
	return open(c.path)
}

// candidates lists where to look, and whether the one candidate is an
// override that must not fall back.
func (l Library) candidates(p platform) ([]candidate, bool) {
	if l.Path != "" {
		return []candidate{{path: cleanPath(l.Path), source: "pinned"}}, true
	}
	if l.Env != "" && !p.secure {
		if path := strings.TrimSpace(os.Getenv(l.Env)); path != "" {
			return []candidate{{path: cleanPath(path), source: "$" + l.Env}}, true
		}
	}
	var list []candidate
	if l.BesideExecutable && !p.secure && len(l.Names) > 0 {
		if p.exe == "" {
			list = append(list, candidate{source: "beside the executable",
				skipped: fmt.Errorf("cannot find the executable: %w", cmp.Or(p.exeErr, errNotFound))})
		} else {
			for _, dir := range besideExecutable(p.goos, p.exe) {
				for _, name := range l.Names {
					list = append(list, candidate{path: filepath.Join(dir, name), source: "beside the executable"})
				}
			}
		}
	}
	if !p.secure {
		for _, dir := range l.Dirs {
			for _, name := range l.Names {
				list = append(list, candidate{path: filepath.Join(dir, name), source: "known folder"})
			}
		}
	}
	if p.goos != "windows" && p.goos != "darwin" {
		for _, name := range l.Names {
			list = append(list, candidate{path: name, source: "system", system: true})
		}
	}
	return list, false
}

func besideExecutable(goos, exe string) []string {
	dir := filepath.Dir(exe)
	switch goos {
	case "windows":
		return []string{dir}
	case "darwin":
		if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
			return []string{filepath.Join(filepath.Dir(dir), "Frameworks"), dir}
		}
		return []string{dir}
	default:
		return []string{filepath.Join(filepath.Dir(dir), "lib"), dir}
	}
}

// cleanPath cleans an absolute path, turning slashes into backslashes on
// Windows, whose loader requires them.
func cleanPath(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return path
}

// printable drops the runes that could garble a terminal or reorder the text
// around them: control characters, bidirectional marks and other formatting.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}

// executable is the running program's path with symlinks evaluated.
func executable() (string, error) {
	return resolveExecutable(os.Executable())
}

func resolveExecutable(exe string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved, nil
	}
	return exe, nil
}
