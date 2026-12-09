package runtime

import (
	"fmt"
	"io"
	"math/rand/v2"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

// ExploreOptions configures a random walk over an application.
type ExploreOptions struct {
	// Seed makes the walk reproducible.
	Seed int64
	// Steps is the number of actions to take.
	Steps int
	// Text is the pool the walk types from; nil uses a default mix of
	// queries, mode prefixes, and non-ASCII text.
	Text []string
	// Keys is the pool the walk taps; nil uses the navigation keys.
	Keys []sdl.Keycode
	// Check runs after every settled step; an error ends the walk.
	Check func(v *Virtual) error
	// Log receives one line per step; nil discards them.
	Log io.Writer
}

var (
	defaultExploreText = []string{"a", "act", "fire", "=1920/1080", "/inv", "!g wayland", "#dark", " ", "é", "x"}
	defaultExploreKeys = []sdl.Keycode{
		sdl.K_ESCAPE, sdl.K_RETURN, sdl.K_TAB, sdl.K_UP, sdl.K_DOWN, sdl.K_LEFT, sdl.K_RIGHT,
		sdl.K_BACKSPACE, sdl.K_DELETE, sdl.K_PAGEUP, sdl.K_PAGEDOWN, sdl.K_HOME, sdl.K_END, sdl.K_SPACE,
	}
	exploreWait = 300 * time.Millisecond
)

// Explore drives the application through random actions over the elements
// it registers as interactive: hovers, clicks, drags, wheel, key taps, typed
// text, focus loss, and pauses. Every step settles, then every registered
// element is checked to be laid out, sized, and on the surface, Check runs, and the
// compositor model is consulted for keyboard-focus violations. It
// returns the steps taken; the walk ends early without error when the
// application quits. A step that makes the application quit, such as Escape
// or focus loss on a dismissing surface, ends the walk after that step. An
// error names the seed and step, and the screen's Actions replay the walk.
func Explore(v *Virtual, options ExploreOptions) (int, error) {
	text, keys := options.Text, options.Keys
	if len(text) == 0 {
		text = defaultExploreText
	}
	if len(keys) == 0 {
		keys = defaultExploreKeys
	}
	random := rand.New(rand.NewPCG(uint64(options.Seed), 0x9e3779b97f4a7c15))
	if err := v.Settle(); err != nil {
		return 0, fmt.Errorf("explore seed %d: first frame: %w", options.Seed, err)
	}
	if err := checkRegistered(v); err != nil {
		return 0, fmt.Errorf("explore seed %d: first frame: %w", options.Seed, err)
	}
	violations := len(v.Violations())
	for step := 1; step <= options.Steps; step++ {
		if v.Done() {
			return step - 1, nil
		}
		description, err := exploreStep(v, random, text, keys)
		if err == nil && !v.Done() {
			err = v.Settle()
		}
		if err == nil && !v.Done() {
			err = checkRegistered(v)
		}
		if err == nil && options.Check != nil && !v.Done() {
			err = options.Check(v)
		}
		if err == nil {
			if current := v.Violations(); len(current) > violations {
				err = fmt.Errorf("keyboard focus violation: %s", current[len(current)-1])
			}
		}
		if options.Log != nil {
			fmt.Fprintf(options.Log, "%4d %s\n", step, description)
		}
		if err != nil {
			return step, fmt.Errorf("explore seed %d step %d, %s: %w", options.Seed, step, description, err)
		}
	}
	return options.Steps, nil
}

// exploreStep performs one random action and describes it.
func exploreStep(v *Virtual, random *rand.Rand, text []string, keys []sdl.Keycode) (string, error) {
	ratio := func() float32 { return 0.1 + 0.8*random.Float32() }
	// target picks an interactive element with bounds, or a random point.
	target := func() (id string, x, y float32) {
		ids := v.Interactive()
		for attempt := 0; attempt < 3 && len(ids) > 0; attempt++ {
			candidate := ids[random.IntN(len(ids))]
			if box, err := v.Bounds(candidate); err == nil {
				return candidate, box.X + box.Width*ratio(), box.Y + box.Height*ratio()
			}
		}
		width, height := v.LayoutSize()
		return "", width * random.Float32(), height * random.Float32()
	}
	name := func(id string) string {
		if id == "" {
			return "nothing"
		}
		return id
	}
	switch roll := random.IntN(100); {
	case roll < 25:
		id, x, y := target()
		v.MoveTo(x, y)
		return fmt.Sprintf("hover %s (%.0f,%.0f)", name(id), x, y), nil
	case roll < 50:
		id, x, y := target()
		v.MoveTo(x, y)
		v.Click(x, y)
		return fmt.Sprintf("click %s (%.0f,%.0f)", name(id), x, y), nil
	case roll < 55:
		id, x, y := target()
		v.MoveTo(x, y)
		v.ButtonDown(uint8(sdl.BUTTON_RIGHT), x, y)
		v.ButtonUp(uint8(sdl.BUTTON_RIGHT), x, y)
		return fmt.Sprintf("right-click %s (%.0f,%.0f)", name(id), x, y), nil
	case roll < 65:
		id, x, y := target()
		delta := []float32{-3, -1, 1, 3}[random.IntN(4)]
		v.MoveTo(x, y)
		v.Wheel(0, delta, x, y)
		return fmt.Sprintf("wheel %+.0f over %s (%.0f,%.0f)", delta, name(id), x, y), nil
	case roll < 70:
		from, x1, y1 := target()
		to, x2, y2 := target()
		description := fmt.Sprintf("drag %s (%.0f,%.0f) to %s (%.0f,%.0f)", name(from), x1, y1, name(to), x2, y2)
		// The press and each move land on their own frame so the application
		// sees the pressed and dragging states, as it would from a real hand.
		v.MoveTo(x1, y1)
		v.ButtonDown(uint8(sdl.BUTTON_LEFT), x1, y1)
		for _, point := range [][2]float32{{(x1 + x2) / 2, (y1 + y2) / 2}, {x2, y2}} {
			if err := v.Advance(v.session.interval); err != nil {
				return description, err
			}
			v.MoveTo(point[0], point[1])
		}
		if err := v.Advance(v.session.interval); err != nil {
			return description, err
		}
		v.ButtonUp(uint8(sdl.BUTTON_LEFT), x2, y2)
		return description, nil
	case roll < 85:
		key := keys[random.IntN(len(keys))]
		mod := sdl.KMOD_NONE
		if random.IntN(5) == 0 {
			mod = sdl.KMOD_LSHIFT
		}
		v.KeyDown(key, mod)
		if random.IntN(4) == 0 {
			// A held key: the release only lands after the frame settles.
			if err := v.Advance(exploreWait); err != nil {
				return fmt.Sprintf("hold key %#x", key), err
			}
		}
		v.KeyUp(key, mod)
		return fmt.Sprintf("key %#x mod %#x", key, mod), nil
	case roll < 95:
		value := text[random.IntN(len(text))]
		v.Type(value)
		return fmt.Sprintf("type %q", value), nil
	case roll < 97:
		v.Blur()
		if err := v.Advance(v.session.interval); err != nil {
			return "blur", err
		}
		v.Focus()
		return "blur and focus", nil
	default:
		return "wait", v.Advance(exploreWait)
	}
}

// CheckLayout fails when an element registered as interactive by the last
// frame was not laid out or is zero-sized.
func (v *Virtual) CheckLayout() error { return checkRegistered(v) }

// checkRegistered fails when an element registered as interactive by the
// last frame has no layout box, is zero-sized, or lies wholly outside the
// surface, such as a row scrolled past a clipped list: no pointer could
// reach it, so the registration is a bug rather than a target.
func checkRegistered(v *Virtual) error {
	width, height := v.LayoutSize()
	for _, id := range v.Interactive() {
		data := v.session.clay.GetElementData(claygo.GetElementID(id))
		if !data.Found {
			return fmt.Errorf("registered element %q was not laid out", id)
		}
		box := data.BoundingBox
		if box.Width <= 0 || box.Height <= 0 {
			return fmt.Errorf("registered element %q is %gx%g", id, box.Width, box.Height)
		}
		if box.X+box.Width <= 0 || box.Y+box.Height <= 0 || box.X >= width || box.Y >= height {
			return fmt.Errorf("registered element %q at (%g,%g) %gx%g lies outside the %gx%g surface", id, box.X, box.Y, box.Width, box.Height, width, height)
		}
	}
	return nil
}
