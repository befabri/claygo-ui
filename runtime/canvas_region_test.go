package runtime

import "testing"

func TestRegionWithinPreservesGapsAndCombinedCoverage(t *testing.T) {
	box := Region{Rects: []Rect{{X: 10, Y: 10, Width: 20, Height: 20}}}
	for _, test := range []struct {
		name             string
		region, boundary Region
		want             bool
	}{
		{"full", box, Region{Full: true}, true},
		{"full-outside-compact", Region{Full: true}, box, false},
		{"empty", Region{}, box, true},
		{"uncovered", box, Region{}, false},
		{"equal", box, box, true},
		{"contracted", Region{Rects: []Rect{{X: 12, Y: 15, Width: 7, Height: 8}}}, box, true},
		{"expanded", Region{Rects: []Rect{{X: 9, Y: 10, Width: 21, Height: 20}}}, box, false},
		{"adjacent", box, Region{Rects: []Rect{{X: 10, Y: 10, Width: 10, Height: 20}, {X: 20, Y: 10, Width: 10, Height: 20}}}, true},
		{"overlapping", box, Region{Rects: []Rect{{X: 10, Y: 10, Width: 15, Height: 20}, {X: 20, Y: 10, Width: 10, Height: 20}}}, true},
		{"horizontal-gap", box, Region{Rects: []Rect{{X: 10, Y: 10, Width: 9, Height: 20}, {X: 20, Y: 10, Width: 10, Height: 20}}}, false},
		{"vertical-gap", box, Region{Rects: []Rect{{X: 10, Y: 10, Width: 20, Height: 9}, {X: 10, Y: 20, Width: 20, Height: 10}}}, false},
		{"corner-hole", box, Region{Rects: []Rect{{X: 10, Y: 10, Width: 20, Height: 10}, {X: 10, Y: 20, Width: 10, Height: 10}}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.region.Within(test.boundary); got != test.want {
				t.Fatalf("%+v.Within(%+v) = %t, want %t", test.region, test.boundary, got, test.want)
			}
		})
	}
}
