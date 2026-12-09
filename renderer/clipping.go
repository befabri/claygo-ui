package renderer

import (
	"fmt"

	"github.com/Zyko0/go-sdl3/sdl"
)

func (r *Renderer) setRenderClip(clip sdl.Rect, enabled bool) error {
	if enabled == r.clipped && (!enabled || clip == r.clip) {
		return nil
	}
	var target *sdl.Rect
	if enabled {
		target = &clip
	}
	if err := r.sdl.SetClipRect(target); err != nil {
		return fmt.Errorf("set render clip: %w", err)
	}
	r.clip, r.clipped = clip, enabled
	return nil
}
