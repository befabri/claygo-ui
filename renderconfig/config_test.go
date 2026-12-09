package renderconfig

import "testing"

func TestDriverTrimsEnvironment(t *testing.T) {
	t.Setenv(DriverEnvironment, "  opengl \n")
	if got := Driver(); got != "opengl" {
		t.Fatalf("Driver() = %q, want opengl", got)
	}
}

func TestWindowSizeRoundsUpScaledLayout(t *testing.T) {
	if got := WindowSize(491, 1.2); got != 590 {
		t.Fatalf("WindowSize(491, 1.2) = %d, want 590", got)
	}
	if got := WindowSize(0, 1.2); got != 1 {
		t.Fatalf("WindowSize(0, 1.2) = %d, want 1", got)
	}
}
