package textutil

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSingleLine(t *testing.T) {
	t.Parallel()
	got := SingleLine("alpha\r\n\tbêta\u0000\u2028gamma")
	if got != "alpha bêta gamma" {
		t.Fatalf("SingleLine() = %q", got)
	}
}

func TestSingleLineBoundedStopsAtUnicodeRuneLimit(t *testing.T) {
	got := SingleLineBounded("界\n🙂overflow", 4)
	if got != "界 🙂o" {
		t.Fatalf("bounded single line = %q", got)
	}
}

func TestConciseErrorPreservesUTF8(t *testing.T) {
	t.Parallel()
	got := ConciseError(errors.New(strings.Repeat("é", errorLimit+1)))
	if !utf8.ValidString(got) {
		t.Fatalf("ConciseError returned invalid UTF-8: %q", got)
	}
	if got != strings.Repeat("é", errorLimit)+"…" {
		t.Fatalf("ConciseError() = %q", got)
	}
}

func TestConciseErrorTrimsWhitespace(t *testing.T) {
	t.Parallel()
	if got := ConciseError(errors.New("  failed\n\tbad byte: \xff  ")); got != "failed bad byte: �" {
		t.Fatalf("ConciseError() = %q", got)
	}
}
