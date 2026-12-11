package renderer

import (
	"fmt"

	"github.com/Zyko0/go-sdl3/sdl"
)

func (r *Renderer) setRenderClip(clip sdl.Rect, enabled bool) error {
	if enabled == r.clipped && (!enabled || clip == r.clip) {
		return nil
	}
	return r.applyRenderClip(clip, enabled)
}

// applyRenderClip sets the clip whatever the cached one is, as a target
// switch needs.
func (r *Renderer) applyRenderClip(clip sdl.Rect, enabled bool) error {
	r.clip, r.clipped = clip, enabled
	var target *sdl.Rect
	if enabled {
		target = &r.clip
	}
	if err := r.sdl.SetClipRect(target); err != nil {
		return fmt.Errorf("set render clip: %w", err)
	}
	return nil
}
