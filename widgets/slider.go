package widgets

import (
	"cmp"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

const (
	sliderTrackHeight = 3
	sliderThumbSize   = 12
	// sliderGrabHeight is the height of the pointer target around the
	// hairline track.
	sliderGrabHeight = sliderThumbSize + 8
)

// SliderConfig configures a slider, which takes the width it is given.
type SliderConfig struct {
	ID string
	// Fraction is the filled share of the track, from 0 to 1.
	Fraction float32
	// Backdrop is the color the slider is drawn over, which rings the thumb
	// to part it from the track. The zero value is the theme's panel.
	Backdrop claygo.Color
}

// Slider draws a track filled to config.Fraction with a thumb on the end of
// the fill. The caller holds the value; use the same ID with SliderGrab.
func Slider(clay *claygo.Context, state *input.State, visual theme.Theme, config SliderConfig) {
	state.Register(config.ID)
	claygo.BoxID(clay, config.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(sliderGrabHeight)},
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
	}, func() {
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(sliderTrackHeight)},
				ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
			},
			BackgroundColor: visual.SurfaceSelected,
			CornerRadius:    claygo.UniformCornerRadius(sliderTrackHeight / 2),
		}, func() {
			claygo.Box(clay, claygo.Decl{
				Layout: claygo.LayoutConfig{
					Sizing: claygo.Sizing{Width: claygo.SizingPercent(min(max(config.Fraction, 0), 1)), Height: claygo.SizingFixed(sliderTrackHeight)},
				},
				BackgroundColor: visual.Accent,
				CornerRadius:    claygo.UniformCornerRadius(sliderTrackHeight / 2),
			}, func() {
				// The thumb floats on the fill's end so the fill stays a hairline.
				claygo.Box(clay, claygo.Decl{
					Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(sliderThumbSize), Height: claygo.SizingFixed(sliderThumbSize)}},
					BackgroundColor: visual.Accent,
					CornerRadius:    claygo.UniformCornerRadius(sliderThumbSize / 2),
					Border:          claygo.BorderElementConfig{Color: cmp.Or(config.Backdrop, visual.Panel), Width: claygo.BorderOutside(2)},
					Floating: claygo.FloatingElementConfig{
						AttachTo:           claygo.AttachToParent,
						AttachPoints:       claygo.FloatingAttachPoints{Element: claygo.AttachPointCenterCenter, Parent: claygo.AttachPointRightCenter},
						PointerCaptureMode: claygo.PointerCaptureModePassthrough,
						// Floating elements escape the scroll clip unless they ask for it.
						ClipTo: claygo.ClipToAttachedParent,
					},
				}, nil)
			})
		})
	})
}

// SliderGrab returns where along its track the pointer holds the slider id,
// from 0 to 1, measured on the last frame's layout, and in the frame the
// slider is let go, where it was let go. It reports false while the slider
// is not held. Call it before the slider is laid out.
func SliderGrab(clay *claygo.Context, state *input.State, id string) (float32, bool) {
	point, held := state.DragPoint(id)
	if !held {
		return 0, false
	}
	track := clay.GetElementData(claygo.GetElementID(id)).BoundingBox
	if track.Width <= 0 {
		return 0, false
	}
	if state.Dragging(id) {
		state.FollowPointer()
	}
	return min(max((point.X-track.X)/track.Width, 0), 1), true
}
