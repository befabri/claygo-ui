package assets

import "image"

// Image supplies either a local file or immutable decoded pixels to the renderer.
// Pixels take precedence over Path and must not change after publication.
type Image struct {
	Path   string
	Pixels *image.NRGBA
	// Cover fills the box with a centered crop; otherwise the whole image fits.
	Cover bool
	// Opacity ranges from zero (invisible) to one (opaque).
	Opacity float32
}
