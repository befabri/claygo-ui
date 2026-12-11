package sharedlib

import "testing"

func TestSecureModeFollowsATSecure(t *testing.T) {
	if secureMode() {
		t.Fatal("a plain test run counts as privileged")
	}
	for _, test := range []struct {
		auxv [][2]uintptr
		want bool
	}{
		{[][2]uintptr{{6, 4096}, {atSecure, 1}}, true},
		{[][2]uintptr{{atSecure, 0}, {6, 4096}}, false},
		{[][2]uintptr{{6, 4096}}, false},
	} {
		if got := secureFromAuxv(test.auxv); got != test.want {
			t.Errorf("auxv %v: secure %v, want %v", test.auxv, got, test.want)
		}
	}
}
