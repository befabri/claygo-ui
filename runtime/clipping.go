package runtime

import (
	"slices"

	"github.com/befabri/claygo"
)

// FloatingBox lays out a detached tree within the same clipping scopes as its
// input. Clay resolves those scopes from the completed layout for both render
// scissors and pointer capture. The declaration retains its real layout and
// clipping axes, so overflow on an unclipped axis stays visible and interactive.
// An empty id gives the box an automatic Clay ID.
func (f *Frame) FloatingBox(id string, decl claygo.Decl, content func()) {
	decl.Floating.ClipScopes = slices.Clone(decl.Floating.ClipScopes)
	if id == "" {
		f.Clay.OpenElement()
	} else {
		f.Clay.OpenElementWithID(claygo.GetElementID(id))
	}
	root := f.Clay.GetOpenElementID()
	if f.Input != nil {
		decl.Floating.ClipScopes = append(decl.Floating.ClipScopes, f.Input.ClipScopes()...)
	}
	// Include the actual owned clip around the whole tree, including custom
	// and image commands emitted before Clay's ordinary owned scissor.
	if decl.Clip.Horizontal || decl.Clip.Vertical {
		decl.Floating.ClipScopes = append(decl.Floating.ClipScopes, claygo.ClipScope{
			ElementID: root, Horizontal: decl.Clip.Horizontal, Vertical: decl.Clip.Vertical,
		})
	}
	f.Clay.ConfigureOpenElement(decl)
	if f.Input != nil && (decl.Clip.Horizontal || decl.Clip.Vertical) {
		f.Input.BeginClipAxes(root, decl.Clip.Horizontal, decl.Clip.Vertical)
		defer f.Input.EndClip()
	}
	if content != nil {
		content()
	}
	f.Clay.CloseElement()
}
