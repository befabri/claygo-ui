package theme

import (
	"testing"

	"github.com/befabri/claygo"
)

func TestDefaultUsesTheCatppuccinMochaPalette(t *testing.T) {
	want := map[string]claygo.Color{
		"background": claygo.RGBA(16, 16, 25, 255),    // darker background
		"panel":      claygo.RGBA(30, 30, 46, 255),    // base
		"surface":    claygo.RGBA(22, 22, 34, 255),    // dark background
		"border":     claygo.RGBA(49, 50, 68, 255),    // surface0
		"selected":   claygo.RGBA(49, 50, 68, 255),    // surface0
		"icon":       claygo.RGBA(69, 71, 90, 255),    // surface1
		"shortcut":   claygo.RGBA(88, 91, 112, 255),   // surface2
		"muted":      claygo.RGBA(108, 112, 134, 255), // overlay0
		"secondary":  claygo.RGBA(186, 194, 222, 255), // subtext1
		"text":       claygo.RGBA(205, 214, 244, 255), // text
		"accent":     claygo.RGBA(137, 180, 250, 255), // blue
		"danger":     claygo.RGBA(243, 139, 168, 255), // red
	}
	got := map[string]claygo.Color{
		"background": Default.Background, "panel": Default.Panel, "surface": Default.Surface,
		"border": Default.PanelBorder, "selected": Default.SurfaceSelected, "icon": Default.IconSurface,
		"shortcut": Default.Shortcut, "muted": Default.TextMuted, "secondary": Default.TextSecondary,
		"text": Default.Text, "accent": Default.Accent, "danger": Default.Danger,
	}
	for name, expected := range want {
		if got[name] != expected {
			t.Errorf("%s = %#v, want %#v", name, got[name], expected)
		}
	}
	if Default.SurfaceHover == Default.Panel || Default.SurfaceHover == Default.SurfaceSelected {
		t.Fatal("hover must be distinguishable from both the panel and the selected row")
	}
}

func TestInputTokensAreDistinctFromThePanel(t *testing.T) {
	if Default.InputSurface == Default.Panel {
		t.Fatal("InputSurface matches the panel, so the query field has no edge")
	}
	if Default.InputBorder == Default.InputSurface {
		t.Fatal("InputBorder matches InputSurface, so the field has no outline")
	}
	if Default.InputPlaceholder == Default.InputText {
		t.Fatal("placeholder and entered text must not render the same")
	}
	if Default.InputCaret != Default.Accent {
		t.Fatalf("InputCaret = %#v, want the accent so the cursor is findable", Default.InputCaret)
	}
}

func TestWithAlphaPreservesColorChannels(t *testing.T) {
	color := claygo.RGBA(12, 34, 56, 78)
	if got, want := WithAlpha(color, 99), claygo.RGBA(12, 34, 56, 99); got != want {
		t.Fatalf("WithAlpha = %#v, want %#v", got, want)
	}
	if color.A != 78 {
		t.Fatalf("WithAlpha mutated its input: %#v", color)
	}
}
