package uibench

import (
	"testing"

	"github.com/befabri/claygo"
)

func TestModeFromEnvironment(t *testing.T) {
	for _, test := range []struct {
		value string
		want  Mode
	}{
		{"", Software},
		{"software", Software},
		{" window ", Window},
	} {
		t.Run(test.value, func(t *testing.T) {
			t.Setenv("CLAYGO_UI_INTERACTION_RENDERER", test.value)
			got, err := ModeFromEnvironment()
			if err != nil || got != test.want {
				t.Fatalf("ModeFromEnvironment() = %q, %v; want %q", got, err, test.want)
			}
		})
	}
	t.Setenv("CLAYGO_UI_INTERACTION_RENDERER", "bogus")
	if _, err := ModeFromEnvironment(); err == nil {
		t.Fatal("invalid interaction renderer was accepted")
	}
}

func TestWindowRendererAllowsOnlyExplicitSoftwareSelection(t *testing.T) {
	for _, test := range []struct {
		requested string
		selected  string
		want      bool
	}{
		{"", "software", true},
		{"opengl", "software", true},
		{"software", "software", false},
		{"software", "opengl", false},
		{"", "opengl", false},
	} {
		if got := windowRendererUnexpectedlySoftware(test.requested, test.selected); got != test.want {
			t.Errorf("windowRendererUnexpectedlySoftware(%q, %q) = %t, want %t", test.requested, test.selected, got, test.want)
		}
	}
}

func TestConfigureClayRestoresPackageGlobals(t *testing.T) {
	previousContext := claygo.GetCurrentContext()
	claygo.SetCurrentContext(nil)
	previousElements := claygo.GetMaxElementCount()
	previousWords := claygo.GetMaxMeasureTextCacheWordCount()
	claygo.SetCurrentContext(previousContext)
	t.Cleanup(func() {
		claygo.SetCurrentContext(nil)
		claygo.SetMaxElementCount(previousElements)
		claygo.SetMaxMeasureTextCacheWordCount(previousWords)
		claygo.SetCurrentContext(previousContext)
	})

	restore := ConfigureClay(123, 456)
	if claygo.GetCurrentContext() != nil || claygo.GetMaxElementCount() != 123 || claygo.GetMaxMeasureTextCacheWordCount() != 456 {
		t.Fatal("ConfigureClay did not install isolated capacities")
	}
	claygo.Initialize(claygo.CreateArenaWithCapacity(claygo.MinMemorySize()), claygo.Dimensions{}, claygo.ErrorHandler{})
	restore()
	if claygo.GetCurrentContext() != previousContext {
		t.Fatal("ConfigureClay did not restore the current context")
	}
	claygo.SetCurrentContext(nil)
	if claygo.GetMaxElementCount() != previousElements || claygo.GetMaxMeasureTextCacheWordCount() != previousWords {
		t.Fatal("ConfigureClay did not restore default capacities")
	}
	claygo.SetCurrentContext(previousContext)
}
