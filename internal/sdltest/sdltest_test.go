package sdltest

import (
	"errors"
	"fmt"
	"testing"
)

type recorder struct {
	testing.TB
	fatal, skip string
}

func (r *recorder) Helper() {}

func (r *recorder) Fatalf(format string, args ...any) { r.fatal = fmt.Sprintf(format, args...) }

func (r *recorder) Skipf(format string, args ...any) { r.skip = fmt.Sprintf(format, args...) }

func TestUnavailableSkipsUnlessRequired(t *testing.T) {
	err := errors.New("no library")
	for _, test := range []struct {
		value, fatal, skip string
	}{
		{"", "", "SDL3 unavailable: no library"},
		{"0", "", "SDL3 unavailable: no library"},
		{"1", "SDL3 unavailable with CLAYGO_UI_REQUIRE_SDL=1: no library", ""},
	} {
		t.Setenv(requireEnvironment, test.value)
		r := &recorder{}
		Unavailable(r, "SDL3", err)
		if r.fatal != test.fatal || r.skip != test.skip {
			t.Errorf("%s=%q: fatal %q skip %q, want %q %q", requireEnvironment, test.value, r.fatal, r.skip, test.fatal, test.skip)
		}
	}
}
