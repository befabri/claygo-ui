package renderer

import (
	"fmt"
	"math"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

// layerKeep is how long a layer target outlives its last group, whether
// frames are drawn or the window idles. A layer is the size of the output,
// so a fade's targets are freed soon after it ends.
const layerKeep = 2 * time.Second

// layerHeadroom rounds a layer's sides up, so that resizing the window does
// not make new targets at every step.
const layerHeadroom = 256

// openLayer is an opacity group being drawn. Its texture is nil when the
// group draws straight onto the target below. drawn bounds what was drawn
// into it, and only that is composited. faded is the direct opacity in
// force before the group began.
type openLayer struct {
	texture *sdl.Texture
	opacity float32
	clip    sdl.Rect
	clipped bool
	drawn   pixelBounds
	faded   float32
}

// pixelBounds is a rectangle by its edges, in pixels; it is empty unless
// left < right and top < bottom.
type pixelBounds struct {
	left, top, right, bottom float32
}

func (b pixelBounds) empty() bool {
	return !(b.left < b.right && b.top < b.bottom)
}

func (b pixelBounds) union(other pixelBounds) pixelBounds {
	if other.empty() {
		return b
	}
	if b.empty() {
		return other
	}
	return pixelBounds{min(b.left, other.left), min(b.top, other.top), max(b.right, other.right), max(b.bottom, other.bottom)}
}

func (b pixelBounds) within(rect sdl.Rect) pixelBounds {
	return pixelBounds{
		max(b.left, float32(rect.X)), max(b.top, float32(rect.Y)),
		min(b.right, float32(rect.X+rect.W)), min(b.bottom, float32(rect.Y+rect.H)),
	}
}

// layerTarget is the pooled target of the groups at one nesting depth.
// stale bounds what groups left in it since it was last cleared whole;
// cleared is false until it has been.
type layerTarget struct {
	texture  *sdl.Texture
	lastUsed time.Time
	stale    pixelBounds
	cleared  bool
}

// drawsOnce reports whether a group whose commands follow is one command
// that draws its pixels once, with nothing overlapping: drawn straight onto
// the target below, faded, it gives what a layer would, without one. An
// image or custom element with a background draws twice, overlapping.
func drawsOnce(following []claygo.RenderCommand) bool {
	if len(following) < 2 || following[1].CommandType != claygo.RenderCommandTypeOpacityEnd {
		return false
	}
	switch command := following[0]; command.CommandType {
	case claygo.RenderCommandTypeRectangle, claygo.RenderCommandTypeBorder, claygo.RenderCommandTypeText:
		return true
	case claygo.RenderCommandTypeImage:
		return command.RenderData.Image.BackgroundColor.A <= 0
	case claygo.RenderCommandTypeCustom:
		_, mesh := command.RenderData.Custom.CustomData.(Mesh)
		return mesh && command.RenderData.Custom.BackgroundColor.A <= 0
	}
	return false
}

// beginLayer opens an opacity group. What follows is drawn with ordinary
// source-over blending into a transparent target, which leaves the target
// holding the group's colors premultiplied by its alpha; endLayer
// composites that as premultiplied. A group that gets no target, or needs
// none because it draws once, draws straight onto the one below, each of
// its colors faded by its opacity.
func (r *Renderer) beginLayer(opacity float32, clip sdl.Rect, clipped, direct bool) error {
	opacity = min(max(opacity, 0), 1)
	var texture *sdl.Texture
	if opacity < 1 && !direct {
		texture = r.layerTexture(len(r.layers))
	}
	r.layers = append(r.layers, openLayer{texture: texture, opacity: opacity, clip: clip, clipped: clipped, faded: r.faded})
	if texture == nil {
		r.faded *= opacity
		return nil
	}
	if err := r.switchTarget(texture, clip, clipped); err != nil {
		r.layers[len(r.layers)-1].texture = nil
		r.faded *= opacity
		r.disableLayers(err)
		return r.switchTarget(r.layerBelow(), clip, clipped)
	}
	return r.clearLayer(&r.layerPool[len(r.layers)-1], clip, clipped)
}

// switchTarget draws onto texture, nil for the window, under clip. SDL
// keeps a clip for each target, but its OpenGL renderers send the scissor
// only when the clip differs from the last one they sent, and a target's
// scissor is flipped from the window's; a different clip first makes them
// send it again.
func (r *Renderer) switchTarget(texture *sdl.Texture, clip sdl.Rect, clipped bool) error {
	if err := r.sdl.SetRenderTarget(texture); err != nil {
		return fmt.Errorf("set render target: %w", err)
	}
	if clipped {
		decoy := clip
		decoy.W++
		if err := r.applyRenderClip(decoy, true); err != nil {
			return err
		}
	}
	return r.applyRenderClip(clip, clipped)
}

// endLayer closes the innermost group and composites its layer onto the
// target below at its opacity o. The layer holds premultiplied color C and
// alpha A; with the texture's color and alpha modulated by o, premultiplied
// blending gives dst = o·C + dst·(1 − o·A), which is the whole group drawn
// once at o. An end with no group open is ignored.
func (r *Renderer) endLayer() error {
	count := len(r.layers)
	if count == 0 {
		return nil
	}
	layer := r.layers[count-1]
	r.layers = r.layers[:count-1]
	r.faded = layer.faded
	if layer.texture == nil {
		return nil
	}
	if err := r.switchTarget(r.layerBelow(), layer.clip, layer.clipped); err != nil {
		return fmt.Errorf("leave opacity layer: %w", err)
	}
	area := layer.drawn.within(sdl.Rect{W: layer.texture.W, H: layer.texture.H})
	if area.empty() {
		return nil
	}
	area = pixelBounds{
		float32(math.Floor(float64(area.left))), float32(math.Floor(float64(area.top))),
		float32(math.Ceil(float64(area.right))), float32(math.Ceil(float64(area.bottom))),
	}
	r.layerPool[count-1].stale = r.layerPool[count-1].stale.union(area)
	o := layer.opacity
	if err := layer.texture.SetColorModFloat(o, o, o); err != nil {
		return fmt.Errorf("set opacity layer color: %w", err)
	}
	if err := layer.texture.SetAlphaModFloat(o); err != nil {
		return fmt.Errorf("set opacity layer alpha: %w", err)
	}
	r.layerRect = sdl.FRect{X: area.left, Y: area.top, W: area.right - area.left, H: area.bottom - area.top}
	if err := r.sdl.RenderTexture(layer.texture, &r.layerRect, &r.layerRect); err != nil {
		return fmt.Errorf("composite opacity layer: %w", err)
	}
	r.touchLayer(area)
	return nil
}

// touchLayer notes that bounds were drawn into the innermost layer, as far
// as the scissor in force lets them.
func (r *Renderer) touchLayer(bounds pixelBounds) {
	for i := len(r.layers) - 1; i >= 0; i-- {
		if layer := &r.layers[i]; layer.texture != nil {
			if r.clipped {
				bounds = bounds.within(r.clip)
			}
			layer.drawn = layer.drawn.union(bounds)
			return
		}
	}
}

// touchBox is touchLayer for a command drawn within box, give or take the
// pixel its antialiased edges and rounding may reach past it.
func (r *Renderer) touchBox(box claygo.BoundingBox) {
	if len(r.layers) == 0 {
		return
	}
	pixels := r.scale.boundingBox(box)
	r.touchLayer(pixelBounds{pixels.X - 1, pixels.Y - 1, pixels.X + pixels.Width + 1, pixels.Y + pixels.Height + 1})
}

// endLayers composites the groups a truncated command list left open.
func (r *Renderer) endLayers() error {
	for len(r.layers) != 0 {
		if err := r.endLayer(); err != nil {
			return err
		}
	}
	return nil
}

// abandonLayers returns drawing to the window after a failed frame.
func (r *Renderer) abandonLayers() error {
	below := r.layerBelow()
	r.layers = r.layers[:0]
	r.faded = 1
	if below == nil {
		return nil
	}
	if err := r.sdl.SetRenderTarget(nil); err != nil {
		return fmt.Errorf("restore render target: %w", err)
	}
	return nil
}

// layerBelow is the target the innermost open group draws onto: the
// nearest open layer, or the window.
func (r *Renderer) layerBelow() *sdl.Texture {
	for i := len(r.layers) - 1; i >= 0; i-- {
		if r.layers[i].texture != nil {
			return r.layers[i].texture
		}
	}
	return nil
}

// layerTexture returns the target for a group at depth, nil when groups
// must draw directly. Targets cover the output in pixels, rounded up to
// layerHeadroom: a group draws wherever its scissors let it, not only in its
// box.
func (r *Renderer) layerTexture(depth int) *sdl.Texture {
	if r.layerFailed || r.pixelWidth <= 0 || r.pixelHeight <= 0 {
		return nil
	}
	for len(r.layerPool) <= depth {
		r.layerPool = append(r.layerPool, layerTarget{})
	}
	target := &r.layerPool[depth]
	if target.texture != nil && (target.texture.W < r.pixelWidth || target.texture.H < r.pixelHeight) {
		target.texture.Destroy()
		target.texture = nil
	}
	if target.texture == nil {
		texture, err := r.createLayer(roundUp(r.pixelWidth, layerHeadroom), roundUp(r.pixelHeight, layerHeadroom))
		if err != nil {
			// The headroom may pass the renderer's largest texture.
			texture, err = r.createLayer(r.pixelWidth, r.pixelHeight)
		}
		if err != nil {
			r.disableLayers(err)
			return nil
		}
		target.texture, target.cleared, target.stale = texture, false, pixelBounds{}
	}
	target.lastUsed = r.frameTime
	return target.texture
}

func roundUp(n, step int32) int32 {
	return (n + step - 1) / step * step
}

func (r *Renderer) createLayer(width, height int32) (*sdl.Texture, error) {
	texture, err := r.sdl.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, int(width), int(height))
	if err != nil {
		return nil, err
	}
	if err := texture.SetBlendMode(sdl.BLENDMODE_BLEND_PREMULTIPLIED); err != nil {
		texture.Destroy()
		return nil, err
	}
	if err := texture.SetScaleMode(sdl.SCALEMODE_NEAREST); err != nil {
		texture.Destroy()
		return nil, err
	}
	return texture, nil
}

// clearLayer makes target, the current layer, transparent where the group
// can draw and be composited. A new target is cleared whole. Under a
// scissor only the scissor is cleared: nothing in the group draws or
// composites outside it. Otherwise only what earlier groups left is
// cleared, by a fill that replaces what is there.
func (r *Renderer) clearLayer(target *layerTarget, clip sdl.Rect, clipped bool) error {
	err := r.sdl.SetDrawColor(0, 0, 0, 0)
	switch {
	case err != nil:
	case !target.cleared:
		// A clear ignores the scissor and the blend mode.
		err = r.sdl.Clear()
		target.cleared, target.stale = true, pixelBounds{}
	case clipped:
		err = r.fillTransparent(nil)
	case !target.stale.empty():
		stale := target.stale
		err = r.fillTransparent(&sdl.FRect{X: stale.left, Y: stale.top, W: stale.right - stale.left, H: stale.bottom - stale.top})
		target.stale = pixelBounds{}
	}
	if err != nil {
		return fmt.Errorf("clear opacity layer: %w", err)
	}
	return nil
}

// fillTransparent replaces rect, nil for all within the scissor, with the
// draw color.
func (r *Renderer) fillTransparent(rect *sdl.FRect) error {
	err := r.sdl.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	if err == nil {
		err = r.sdl.RenderFillRect(rect)
	}
	if blendErr := r.sdl.SetDrawBlendMode(sdl.BLENDMODE_BLEND); err == nil {
		err = blendErr
	}
	return err
}

// disableLayers makes every later group draw directly, each of its colors
// faded by its opacity, until the output changes size.
func (r *Renderer) disableLayers(reason error) {
	r.layerFailed = true
	if r.diagnostics == nil || r.layerReported {
		return
	}
	r.layerReported = true
	fmt.Fprintf(r.diagnostics, "claygo-ui renderer: opacity=direct reason=%q\n", reason)
}

// TrimLayers frees the opacity layers no group has used for a while. It
// returns how long until it should be called again, zero when no layer is
// left. Render calls it after each frame; an idle window calls it when that
// time has passed.
func (r *Renderer) TrimLayers() time.Duration {
	now := r.now()
	var next time.Duration
	for i := range r.layerPool {
		target := &r.layerPool[i]
		if target.texture == nil {
			continue
		}
		left := layerKeep - now.Sub(target.lastUsed)
		if left <= 0 {
			target.texture.Destroy()
			target.texture = nil
			continue
		}
		if next == 0 || left < next {
			next = left
		}
	}
	return next
}

// fade fades color by the opacity of the groups drawing directly.
func (r *Renderer) fade(color claygo.Color) claygo.Color {
	if r.faded < 1 {
		color.A *= r.faded
	}
	return color
}

func (r *Renderer) destroyLayers() {
	for i := range r.layerPool {
		if texture := r.layerPool[i].texture; texture != nil {
			texture.Destroy()
		}
	}
	r.layerPool = r.layerPool[:0]
	r.layerFailed = false
}
