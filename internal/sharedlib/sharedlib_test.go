package sharedlib

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	puregogen "github.com/Zyko0/purego-gen"
	"github.com/befabri/claygo-ui/renderconfig"
)

const testEnv = "SHAREDLIB_TEST_LIBRARY"

func TestCandidatesInOrder(t *testing.T) {
	t.Setenv(testEnv, "")
	root := t.TempDir()
	known := filepath.Join(root, "known")
	library := Library{Env: testEnv, BesideExecutable: true, Dirs: []string{known}, Names: []string{"a", "b"}}
	bundle := filepath.Join(root, "X.app", "Contents")
	tests := []struct {
		goos, exe string
		beside    []string
		system    bool
	}{
		{"linux", filepath.Join(root, "bin", "x"), []string{filepath.Join(root, "lib"), filepath.Join(root, "bin")}, true},
		{"freebsd", filepath.Join(root, "bin", "x"), []string{filepath.Join(root, "lib"), filepath.Join(root, "bin")}, true},
		{"darwin", filepath.Join(bundle, "MacOS", "x"), []string{filepath.Join(bundle, "Frameworks"), filepath.Join(bundle, "MacOS")}, false},
		{"darwin", filepath.Join(root, "bin", "x"), []string{filepath.Join(root, "bin")}, false},
		{"windows", filepath.Join(root, "x", "x.exe"), []string{filepath.Join(root, "x")}, false},
	}
	for _, test := range tests {
		var want []string
		for _, dir := range test.beside {
			want = append(want, filepath.Join(dir, "a")+" (beside the executable)", filepath.Join(dir, "b")+" (beside the executable)")
		}
		want = append(want, filepath.Join(known, "a")+" (known folder)", filepath.Join(known, "b")+" (known folder)")
		if test.system {
			want = append(want, "a (system)", "b (system)")
		}
		got, override := library.candidates(platform{goos: test.goos, exe: test.exe})
		if override || !slices.Equal(describe(got), want) {
			t.Errorf("%s %s: override %v\n got %q\nwant %q", test.goos, test.exe, override, describe(got), want)
		}
	}
}

func TestOverridesAreTheOnlyCandidate(t *testing.T) {
	root := t.TempDir()
	fromEnv := filepath.Join(root, "env", "libx")
	t.Setenv(testEnv, " "+fromEnv+"\n")
	library := Library{Env: testEnv, BesideExecutable: true, Dirs: []string{root}, Names: []string{"a"}}
	exe := filepath.Join(root, "bin", "x")
	got, override := library.candidates(platform{goos: "linux", exe: exe})
	if want := []string{fromEnv + " ($" + testEnv + ")"}; !override || !slices.Equal(describe(got), want) {
		t.Errorf("environment: override %v, got %q, want %q", override, describe(got), want)
	}
	library.Path = filepath.Join(root, "pinned", "libx")
	got, override = library.candidates(platform{goos: "linux", exe: exe})
	if want := []string{library.Path + " (pinned)"}; !override || !slices.Equal(describe(got), want) {
		t.Errorf("pinned: override %v, got %q, want %q", override, describe(got), want)
	}
}

func TestBesideExecutableIsOptIn(t *testing.T) {
	got, _ := Library{Names: []string{"a"}}.candidates(platform{goos: "linux", exe: filepath.Join(t.TempDir(), "bin", "x")})
	if want := []string{"a (system)"}; !slices.Equal(describe(got), want) {
		t.Errorf("got %q, want %q", describe(got), want)
	}
	if _, err := (Library{Names: []string{"a.dll"}}).load(acceptAll, platform{goos: "windows"}); err == nil {
		t.Error("a bare name loaded on Windows")
	}
}

func TestLoadTakesTheFirstCandidateThatOpens(t *testing.T) {
	tests := []struct {
		name        string
		pinned, env bool
		files       []string
		rejected    []string
		want        string
		tried       []string
	}{
		{"pinned", true, true, []string{"lib", "bin", "known"}, nil, "pinned", []string{"pinned"}},
		{"environment", false, true, []string{"lib", "bin", "known"}, nil, "env", []string{"env"}},
		{"lib folder", false, false, []string{"lib", "bin", "known"}, nil, "lib", []string{"lib"}},
		{"executable folder", false, false, []string{"bin", "known"}, nil, "bin", []string{"bin"}},
		{"after a rejected one", false, false, []string{"lib", "bin"}, []string{"lib"}, "bin", []string{"lib", "bin"}},
		{"known folder", false, false, []string{"known"}, nil, "known", []string{"known"}},
		{"system", false, false, nil, nil, "system", []string{"system"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			paths := testPaths(root)
			writeFile(t, paths["pinned"])
			writeFile(t, paths["env"])
			for _, key := range test.files {
				writeFile(t, paths[key])
			}
			library := testLibrary(t, root, paths, test.pinned, test.env)
			open, tried := recordingOpen(paths, test.rejected...)
			got, err := library.load(open, platform{goos: "linux", exe: filepath.Join(root, "bin", "x")})
			if err != nil {
				t.Fatal(err)
			}
			if got != paths[test.want] {
				t.Errorf("loaded %q, want %q", got, paths[test.want])
			}
			if want := pick(paths, test.tried); !slices.Equal(*tried, want) {
				t.Errorf("tried %q, want %q", *tried, want)
			}
		})
	}
}

func TestOverridesFailClosed(t *testing.T) {
	tests := []struct {
		name        string
		pinned, env string
		present     bool
		want        string
	}{
		{"pinned rejected", "pinned", "", true, `%q (pinned): rejected`},
		{"pinned missing", "pinned", "", false, `%q (pinned): not found`},
		{"pinned relative", "lib/libx.so", "", false, `%q (pinned): not an absolute path`},
		{"environment rejected", "", "env", true, `%q ($` + testEnv + `): rejected`},
		{"environment missing", "", "env", false, `%q ($` + testEnv + `): not found`},
		{"environment relative", "", "libx.so", false, `%q ($` + testEnv + `): not an absolute path`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			paths := testPaths(root)
			writeFile(t, paths["lib"])
			writeFile(t, paths["bin"])
			override := cmp.Or(paths[test.pinned], test.pinned, paths[test.env], test.env)
			if test.present {
				writeFile(t, override)
			}
			library := Library{Path: cmp.Or(paths[test.pinned], test.pinned), Env: testEnv, BesideExecutable: true, Names: []string{"libx.so"}}
			t.Setenv(testEnv, cmp.Or(paths[test.env], test.env))
			open, tried := recordingOpen(paths, "pinned", "env")
			_, err := library.load(open, platform{goos: "linux", exe: filepath.Join(root, "bin", "x")})
			if want := fmt.Sprintf(test.want, override); err == nil || err.Error() != want {
				t.Errorf("error %v, want %s", err, want)
			}
			if (test.present && !slices.Equal(*tried, []string{override})) || (!test.present && len(*tried) > 0) {
				t.Errorf("tried %q", *tried)
			}
		})
	}
}

func TestLoadErrorListsEveryCandidateQuoted(t *testing.T) {
	root := t.TempDir()
	paths := testPaths(root)
	writeFile(t, paths["bin"])
	// Windows allows no control characters in a name.
	strange := filepath.Join(root, "new\nline")
	if goruntime.GOOS == "windows" {
		strange = filepath.Join(root, "right\u202eleft")
	}
	library := Library{BesideExecutable: true, Dirs: []string{strange}, Names: []string{"libx.so"}}
	reasons := map[string]string{paths["bin"]: "wrong ELF class\x1b[2J\u202e\u2066\t", "libx.so": "not in the cache"}
	_, err := library.load(func(path string) error {
		return errors.New(reasons[path])
	}, platform{goos: "linux", exe: filepath.Join(root, "bin", "x")})
	want := "none of these loaded:" +
		fmt.Sprintf("\n\t%q (beside the executable): not found", paths["lib"]) +
		fmt.Sprintf("\n\t%q (beside the executable): wrong ELF class[2J", paths["bin"]) +
		fmt.Sprintf("\n\t%q (known folder): not found", filepath.Join(strange, "libx.so")) +
		"\n\t\"libx.so\" (system): not in the cache"
	if err == nil || err.Error() != want {
		t.Fatalf("error:\n%v\nwant:\n%s", err, want)
	}
}

func TestWindowsPreloadsTheSamePathFirst(t *testing.T) {
	root := t.TempDir()
	a := writeFile(t, filepath.Join(root, "app", "a.dll"))
	b := writeFile(t, filepath.Join(root, "app", "b.dll"))
	var events []string
	preload := func(path string) (func(), error) {
		events = append(events, "preload "+path)
		if path == a {
			return nil, errors.New("bad image")
		}
		return func() { events = append(events, "release "+path) }, nil
	}
	open := func(path string) error {
		events = append(events, "open "+path)
		return nil
	}
	library := Library{BesideExecutable: true, Names: []string{"a.dll", "b.dll"}}
	got, err := library.load(open, platform{goos: "windows", exe: filepath.Join(root, "app", "x.exe"), preload: preload})
	if err != nil || got != b {
		t.Fatalf("loaded %q, %v; want %q", got, err, b)
	}
	if want := []string{"preload " + a, "preload " + b, "open " + b, "release " + b}; !slices.Equal(events, want) {
		t.Errorf("events %q, want %q", events, want)
	}
}

func TestTheSystemLoadersErrorIsReported(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "not-a-library"))
	_, err := Library{Path: path}.Load(func(path string) error {
		_, err := puregogen.OpenLibrary(path)
		return err
	})
	if err == nil {
		t.Fatal("loaded a text file as a library")
	}
	prefix := fmt.Sprintf("%q (pinned): ", path)
	if message := err.Error(); !strings.HasPrefix(message, prefix) || len(message) == len(prefix) {
		t.Fatalf("error %q lacks the path and the loader's reason", message)
	}
}

func TestSDLLibraries(t *testing.T) {
	saved := renderconfig.SDL3Path
	t.Cleanup(func() { renderconfig.SDL3Path = saved })
	renderconfig.SDL3Path = "/opt/sdl/libSDL3.so.0"
	if got := SDL3(); got.Path != renderconfig.SDL3Path || got.Env != "SDL3_LIBRARY" || !got.BesideExecutable {
		t.Errorf("SDL3() = %+v", got)
	}
	if got := SDL3TTF(); got.Path != renderconfig.SDL3TTFPath || got.Env != "SDL3_TTF_LIBRARY" || !got.BesideExecutable {
		t.Errorf("SDL3TTF() = %+v", got)
	}
	tests := []struct {
		goos        string
		names, dirs []string
	}{
		{"linux", []string{"libSDL3_ttf.so.0", "libSDL3_ttf.so"}, nil},
		{"darwin", []string{"libSDL3_ttf.dylib", "libSDL3_ttf.0.dylib", "SDL3_ttf.framework/SDL3_ttf"},
			[]string{"/opt/homebrew/lib", "/usr/local/lib", "/Library/Frameworks"}},
		{"windows", []string{"SDL3_ttf.dll"}, nil},
	}
	for _, test := range tests {
		got := sdlLibrary(test.goos, "SDL3_ttf", "", "")
		if !slices.Equal(got.Names, test.names) || !slices.Equal(got.Dirs, test.dirs) {
			t.Errorf("%s: names %q dirs %q, want %q %q", test.goos, got.Names, got.Dirs, test.names, test.dirs)
		}
	}
}

func TestUnlockOnFailure(t *testing.T) {
	unlocks := 0
	unlock := func() { unlocks++ }
	failing := unlockOnFailure(func(string) error { return errors.New("no") }, unlock)
	succeeding := unlockOnFailure(func(string) error { return nil }, unlock)
	if failing("a") == nil || unlocks != 1 {
		t.Fatalf("a failed load unlocked %d times, want 1", unlocks)
	}
	if succeeding("b") != nil || unlocks != 1 {
		t.Fatalf("a successful load unlocked; %d unlocks", unlocks)
	}
}

func TestCleanPath(t *testing.T) {
	root := t.TempDir()
	messy := root + "/a//b/../c/"
	if got, want := cleanPath(messy), filepath.Join(root, "a", "c"); got != want {
		t.Errorf("cleanPath(%q) = %q, want %q", messy, got, want)
	}
	if got := cleanPath("lib/libx.so"); got != "lib/libx.so" {
		t.Errorf("a relative path was changed to %q", got)
	}
}

func TestExecutableIsAbsolute(t *testing.T) {
	if exe, err := executable(); err != nil || !filepath.IsAbs(exe) {
		t.Fatalf("executable() = %q, %v", exe, err)
	}
}

func TestASymlinkedExecutableLooksBesideItsTarget(t *testing.T) {
	root := t.TempDir()
	target := writeFile(t, filepath.Join(root, "opt", "app", "bin", "x"))
	link := filepath.Join(root, "usr", "bin", "x")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a symlink: %v", err)
	}
	exe, err := resolveExecutable(link, nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if exe != want {
		t.Fatalf("resolved %q, want %q", exe, want)
	}
	lib := writeFile(t, filepath.Join(root, "opt", "app", "lib", "libx.so"))
	got, err := Library{BesideExecutable: true, Names: []string{"libx.so"}}.load(acceptAll, platform{goos: "linux", exe: exe})
	if wantLib, _ := filepath.EvalSymlinks(lib); err != nil || got != wantLib {
		t.Errorf("loaded %q, %v; want %q", got, err, wantLib)
	}
}

func TestAnExecutableNotFoundIsReported(t *testing.T) {
	if _, err := resolveExecutable("", errors.New("no /proc")); err == nil {
		t.Fatal("resolveExecutable dropped the error")
	}
	library := Library{BesideExecutable: true, Names: []string{"libx.so"}}
	_, err := library.load(func(string) error { return errors.New("not in the cache") },
		platform{goos: "linux", exeErr: errors.New("no /proc")})
	want := "none of these loaded:" +
		"\n\tbeside the executable: cannot find the executable: no /proc" +
		"\n\t\"libx.so\" (system): not in the cache"
	if err == nil || err.Error() != want {
		t.Fatalf("error:\n%v\nwant:\n%s", err, want)
	}
}

func TestSetuidTriesOnlyPinnedPathsAndTheSystem(t *testing.T) {
	root := t.TempDir()
	paths := testPaths(root)
	for _, key := range []string{"env", "lib", "bin", "known"} {
		writeFile(t, paths[key])
	}
	library := testLibrary(t, root, paths, false, true)
	exe := filepath.Join(root, "bin", "x")
	got, override := library.candidates(platform{goos: "linux", exe: exe, secure: true})
	if want := []string{"libx.so (system)"}; override || !slices.Equal(describe(got), want) {
		t.Errorf("override %v, got %q, want %q", override, describe(got), want)
	}
	_, err := library.load(acceptAll, platform{goos: "darwin", exe: exe, secure: true})
	if err == nil || !strings.Contains(err.Error(), "raised privileges") {
		t.Errorf("macOS error %v, want one naming the raised privileges", err)
	}
	library.Path = paths["pinned"]
	writeFile(t, paths["pinned"])
	if got, err := library.load(acceptAll, platform{goos: "darwin", exe: exe, secure: true}); err != nil || got != paths["pinned"] {
		t.Errorf("pinned: loaded %q, %v", got, err)
	}
}

func TestWindowsRestrictsTheSearchBeforeLoading(t *testing.T) {
	root := t.TempDir()
	dll := writeFile(t, filepath.Join(root, "app", "a.dll"))
	var events []string
	p := platform{
		goos: "windows",
		exe:  filepath.Join(root, "app", "x.exe"),
		restrict: func() error {
			events = append(events, "restrict")
			return nil
		},
	}
	open := func(path string) error {
		events = append(events, "open "+path)
		return nil
	}
	library := Library{BesideExecutable: true, Names: []string{"a.dll"}}
	if _, err := library.load(open, p); err != nil {
		t.Fatal(err)
	}
	if want := []string{"restrict", "open " + dll}; !slices.Equal(events, want) {
		t.Errorf("events %q, want %q", events, want)
	}
	p.restrict = func() error { return errors.New("denied") }
	if _, err := library.load(open, p); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("error %v, want the restriction's", err)
	}
}

func TestMacOSFrameworks(t *testing.T) {
	root := t.TempDir()
	bundle := filepath.Join(root, "X.app", "Contents")
	library := sdlLibrary("darwin", "SDL3", "", "")
	got, override := library.candidates(platform{goos: "darwin", exe: filepath.Join(bundle, "MacOS", "x")})
	var paths []string
	for _, c := range got {
		paths = append(paths, c.path)
	}
	for _, want := range []string{
		filepath.Join(bundle, "Frameworks", "SDL3.framework", "SDL3"),
		filepath.Join(bundle, "MacOS", "SDL3.framework", "SDL3"),
		filepath.Join("/Library/Frameworks", "SDL3.framework", "SDL3"),
	} {
		if !slices.Contains(paths, want) {
			t.Errorf("%q not among %q", want, paths)
		}
	}
	if override || slices.Contains(paths, "SDL3.framework/SDL3") {
		t.Errorf("override %v or a bare framework name in %q", override, paths)
	}
	framework := writeFile(t, filepath.Join(bundle, "Frameworks", "SDL3.framework", "SDL3"))
	if loaded, err := library.load(acceptAll, platform{goos: "darwin", exe: filepath.Join(bundle, "MacOS", "x")}); err != nil || loaded != framework {
		t.Errorf("loaded %q, %v; want %q", loaded, err, framework)
	}
}

func testPaths(root string) map[string]string {
	return map[string]string{
		"pinned": filepath.Join(root, "pinned", "libx.so"),
		"env":    filepath.Join(root, "env", "libx.so"),
		"lib":    filepath.Join(root, "lib", "libx.so"),
		"bin":    filepath.Join(root, "bin", "libx.so"),
		"known":  filepath.Join(root, "known", "libx.so"),
		"system": "libx.so",
	}
}

func testLibrary(t *testing.T, root string, paths map[string]string, pinned, env bool) Library {
	library := Library{Env: testEnv, BesideExecutable: true, Dirs: []string{filepath.Join(root, "known")}, Names: []string{"libx.so"}}
	if pinned {
		library.Path = paths["pinned"]
	}
	if env {
		t.Setenv(testEnv, paths["env"])
	} else {
		t.Setenv(testEnv, "")
	}
	return library
}

// recordingOpen accepts every path but the rejected ones and records each
// path it is called with.
func recordingOpen(paths map[string]string, rejected ...string) (func(string) error, *[]string) {
	tried := new([]string)
	return func(path string) error {
		*tried = append(*tried, path)
		for _, key := range rejected {
			if path == paths[key] {
				return errors.New("rejected")
			}
		}
		return nil
	}, tried
}

func acceptAll(string) error { return nil }

func pick(paths map[string]string, keys []string) []string {
	var picked []string
	for _, key := range keys {
		picked = append(picked, paths[key])
	}
	return picked
}

func describe(candidates []candidate) []string {
	var described []string
	for _, c := range candidates {
		described = append(described, c.path+" ("+c.source+")")
	}
	return described
}

func writeFile(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not a library\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
