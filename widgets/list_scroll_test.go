package widgets

import "testing"

func TestListScrollFollowKeepsSelectionVisible(t *testing.T) {
	cases := []struct {
		name                            string
		start, selected, total, visible int
		want                            int
	}{
		{"selection at last visible row", 0, 4, 20, 5, 0},
		{"selection below window", 0, 5, 20, 5, 1},
		{"selection above window", 10, 3, 20, 5, 3},
		{"short list resets", 15, 0, 4, 5, 0},
		{"absent keyed selection only clamps", 30, -1, 20, 5, 15},
	}
	for _, test := range cases {
		scroll := ListScroll{start: test.start}
		scroll.Follow(test.selected, test.total, test.visible)
		if scroll.Start() != test.want {
			t.Errorf("%s: start = %d, want %d", test.name, scroll.Start(), test.want)
		}
	}
}

func TestListScrollWheelDragsSelectionThroughClampSelection(t *testing.T) {
	var scroll ListScroll
	selected := 0
	step := func(wheelY float32) {
		if scroll.Wheel(wheelY, 20, 5) {
			selected = scroll.ClampSelection(selected, 20, 5)
		}
	}
	step(-1)
	if scroll.Start() != 3 || selected != 3 {
		t.Fatalf("scroll down = (%d, %d), want (3, 3)", scroll.Start(), selected)
	}
	step(-100)
	if scroll.Start() != 15 || selected != 15 {
		t.Fatalf("scroll to bottom = (%d, %d), want (15, 15)", scroll.Start(), selected)
	}
	step(100)
	if scroll.Start() != 0 || selected != 4 {
		t.Fatalf("scroll to top = (%d, %d), want (0, 4)", scroll.Start(), selected)
	}
}

func TestListScrollWheelAccumulatesFractionalTrackpadDeltas(t *testing.T) {
	var scroll ListScroll
	for range 3 {
		if scroll.Wheel(-0.1, 20, 5) {
			t.Fatal("sub-row trackpad movement stepped the viewport")
		}
	}
	if scroll.Remainder() == 0 {
		t.Fatal("sub-row deltas were not accumulated")
	}
	if !scroll.Wheel(-0.1, 20, 5) || scroll.Start() != 1 {
		t.Fatalf("accumulated trackpad movement start = %d, want 1", scroll.Start())
	}
	if remainder := scroll.Remainder(); remainder <= 0 || remainder >= 1 {
		t.Fatalf("carried remainder = %v, want a sub-row fraction", remainder)
	}
}

func TestListScrollFittingListClearsPendingWheelDelta(t *testing.T) {
	var scroll ListScroll
	scroll.Wheel(-0.1, 20, 5)
	if scroll.Remainder() == 0 {
		t.Fatal("test did not establish a partial wheel delta")
	}
	scroll.Wheel(0, 2, 5)
	if scroll.Remainder() != 0 {
		t.Fatalf("fitting list kept remainder %v", scroll.Remainder())
	}
}

func TestListScrollWindowClampsAndBounds(t *testing.T) {
	scroll := ListScroll{start: 6}
	if start, end := scroll.Window(12, 5); start != 6 || end != 11 {
		t.Fatalf("window = [%d, %d), want [6, 11)", start, end)
	}
	scroll.SetStart(99)
	if start, end := scroll.Window(12, 5); start != 7 || end != 12 {
		t.Fatalf("clamped window = [%d, %d), want [7, 12)", start, end)
	}
	if start, end := scroll.Window(0, 5); start != 0 || end != 0 {
		t.Fatalf("empty window = [%d, %d), want [0, 0)", start, end)
	}
	scroll.SetStart(3)
	if start, end := scroll.Window(4, 5); start != 0 || end != 4 {
		t.Fatalf("fitting window = [%d, %d), want [0, 4)", start, end)
	}
}

func TestListScrollSetStartKeepsRemainderAndJumpToDropsIt(t *testing.T) {
	var scroll ListScroll
	scroll.Wheel(-0.1, 20, 5)
	scroll.SetStart(4)
	if scroll.Start() != 4 || scroll.Remainder() == 0 {
		t.Fatalf("SetStart = (%d, %v), want start 4 with remainder kept", scroll.Start(), scroll.Remainder())
	}
	scroll.JumpTo(-2)
	if scroll.Start() != 0 || scroll.Remainder() != 0 {
		t.Fatalf("JumpTo = (%d, %v), want (0, 0)", scroll.Start(), scroll.Remainder())
	}
}

func TestListScrollClampSelectionEdges(t *testing.T) {
	scroll := ListScroll{start: 10}
	if got := scroll.ClampSelection(2, 20, 5); got != 10 {
		t.Fatalf("selection above window = %d, want 10", got)
	}
	if got := scroll.ClampSelection(19, 20, 5); got != 14 {
		t.Fatalf("selection below window = %d, want 14", got)
	}
	if got := scroll.ClampSelection(9, 3, 5); got != 2 {
		t.Fatalf("fitting-list selection = %d, want 2", got)
	}
	if got := scroll.ClampSelection(4, 0, 5); got != 0 {
		t.Fatalf("empty-list selection = %d, want 0", got)
	}
}
