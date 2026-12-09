package runtime

import "testing"

func TestPlaceDockPredictsLayerShellPlacement(t *testing.T) {
	for name, test := range map[string]struct {
		request DockRequest
		edge    DockEdge
		want    DockPlacement
	}{
		"flush strip spans the output": {
			request: DockRequest{Height: 38},
			want:    DockPlacement{X: 0, Y: 0, Width: 1280, Height: 38, Reserved: 38},
		},
		"floating strip keeps its gap and insets": {
			request: DockRequest{Height: 42, Margin: 6, Inset: 10},
			want:    DockPlacement{X: 10, Y: 6, Width: 1260, Height: 42, Reserved: 48},
		},
		"island reserves less than its surface": {
			request: DockRequest{Height: 57, Exclusive: 42},
			want:    DockPlacement{X: 0, Y: 0, Width: 1280, Height: 57, Reserved: 42},
		},
		"fixed width is centered": {
			request: DockRequest{Height: 42, Width: 700},
			want:    DockPlacement{X: 290, Y: 0, Width: 700, Height: 42, Reserved: 42},
		},
		"bottom edge measures the gap from the bottom": {
			request: DockRequest{Height: 42, Margin: 6, Inset: 10},
			edge:    DockBottom,
			want:    DockPlacement{X: 10, Y: 672, Width: 1260, Height: 42, Reserved: 48},
		},
	} {
		if got := PlaceDock(test.request, test.edge, 1280, 720); got != test.want {
			t.Errorf("%s: placement = %+v, want %+v", name, got, test.want)
		}
	}
}
