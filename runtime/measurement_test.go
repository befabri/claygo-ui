package runtime

import (
	"slices"
	"testing"

	"github.com/befabri/claygo"
)

func TestAfterLayoutReadsCurrentGeometryAndSchedulesDependentLayout(t *testing.T) {
	requireHeadless(t)
	var widths []float32
	width := float32(0)
	app := &scriptedApp{layout: func(frame *Frame) {
		claygo.BoxID(frame.Clay, "measured", claygo.Decl{Layout: claygo.LayoutConfig{
			Sizing: claygo.Sizing{Width: claygo.SizingFixed(width), Height: claygo.SizingFixed(20)},
		}}, nil)
		frame.AfterLayout(func() {
			data := frame.Clay.GetElementData(claygo.GetElementID("measured"))
			if !data.Found {
				t.Fatal("completed layout has no measurement")
			}
			widths = append(widths, data.BoundingBox.Width)
			if data.BoundingBox.Width == 0 {
				width = 80
				frame.RequestFrame()
			}
		})
	}}
	v := newTestScreen(t, Options{Width: 100, Height: 100}, app, VirtualOptions{})
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(widths, []float32{0, 80}) {
		t.Fatalf("measurements = %v; expected each completed layout once, including its valid zero width", widths)
	}
	if v.Animating() {
		t.Fatal("measurement requests did not stop after the dependent layout caught up")
	}
}
