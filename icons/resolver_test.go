package icons

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveThemeIconAndAbsolutePath(t *testing.T) {
	root := t.TempDir()
	preferred := filepath.Join(root, "hicolor", "96x96", "apps", "sample.png")
	fallback := filepath.Join(root, "hicolor", "scalable", "actions", "sample.svg")
	dotted := filepath.Join(root, "hicolor", "96x96", "apps", "org.example.App.png")
	for _, path := range []string{preferred, fallback, dotted} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	resolver := New(Options{Roots: []string{root}, Themes: []string{"hicolor"}, SVGSupported: new(true)})
	if got := resolver.Resolve("sample"); got != preferred {
		t.Fatalf("Resolve(sample) = %q, want %q", got, preferred)
	}
	if got := resolver.Resolve("SAMPLE.PNG"); got != preferred {
		t.Fatalf("case-folded Resolve = %q, want %q", got, preferred)
	}
	if got := resolver.Resolve(fallback); got != fallback {
		t.Fatalf("absolute Resolve = %q, want %q", got, fallback)
	}
	if got := resolver.Resolve("org.example.App"); got != dotted {
		t.Fatalf("dotted icon name Resolve = %q, want %q", got, dotted)
	}
}

func TestEarlierXDGRootWins(t *testing.T) {
	userRoot := t.TempDir()
	systemRoot := t.TempDir()
	userIcon := writeIconFixture(t, userRoot, "hicolor/48x48/apps/tool.png")
	_ = writeIconFixture(t, systemRoot, "hicolor/96x96/apps/tool.png")
	resolver := New(Options{Roots: []string{userRoot, systemRoot}, Themes: []string{"hicolor"}})
	if got := resolver.Resolve("tool"); got != userIcon {
		t.Fatalf("Resolve(tool) = %q, want higher-priority %q", got, userIcon)
	}
}

func TestMissingAndUnsupportedAbsoluteIconsAreRejected(t *testing.T) {
	resolver := New(Options{Roots: []string{t.TempDir()}, Themes: []string{"hicolor"}})
	unsupported := filepath.Join(t.TempDir(), "icon.xpm")
	if err := os.WriteFile(unsupported, []byte("xpm"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, reference := range []string{"missing", unsupported, "/does/not/exist.png"} {
		if got := resolver.Resolve(reference); got != "" {
			t.Errorf("Resolve(%q) = %q, want empty", reference, got)
		}
	}
}

func TestSVGWithoutRasterizerFallsBackToInitials(t *testing.T) {
	root := t.TempDir()
	icon := writeIconFixture(t, root, "hicolor/scalable/apps/vector.svg")
	resolver := New(Options{Roots: []string{root}, Themes: []string{"hicolor"}, SVGSupported: new(false)})
	if got := resolver.Resolve("vector"); got != "" {
		t.Fatalf("Resolve(vector) = %q without SVG support", got)
	}
	if got := resolver.Resolve(icon); got != "" {
		t.Fatalf("absolute SVG resolved without SVG support: %q", got)
	}
}

func writeIconFixture(t *testing.T, root, relative string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 4)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
