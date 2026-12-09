package motion

import (
	"maps"
	"time"
)

// evictAfterFrames bounds how long unused keyed values remain cached.
const evictAfterFrames = 240

// Scene retains keyed animation state across frames. Call Begin before reads
// and End afterward; Animating then reports whether another frame is needed.
type Scene struct {
	now       time.Time
	delta     time.Duration
	frame     uint64
	animating bool
	floats    map[string]*sceneFloat
}

type sceneFloat struct {
	Float
	lastUsed  uint64
	shrinking bool
}

// Begin starts a frame at now. The first frame has no delta.
func (s *Scene) Begin(now time.Time) {
	if s.floats == nil {
		s.floats = make(map[string]*sceneFloat)
	}
	s.delta = 0
	if !s.now.IsZero() && now.After(s.now) {
		s.delta = min(now.Sub(s.now), maximumStep)
	}
	s.now = now
	s.frame++
	s.animating = false
}

// Now is the frame time set by Begin.
func (s *Scene) Now() time.Time { return s.now }

// Delta is the time since the previous frame, bounded.
func (s *Scene) Delta() time.Duration { return s.delta }

// Float returns key's value after one frame of motion toward target; a new key
// starts at target.
func (s *Scene) Float(key string, target float32, spring Spring) float32 {
	return s.FloatFrom(key, target, target, spring)
}

// FloatFrom returns Float's result but starts a new key at initial.
func (s *Scene) FloatFrom(key string, initial, target float32, spring Spring) float32 {
	return s.advance(s.entry(key, initial), target, spring)
}

// FloatAsymmetric uses grow or shrink according to the latest target change
// and keeps that spring until the target changes again.
func (s *Scene) FloatAsymmetric(key string, target float32, grow, shrink Spring) float32 {
	entry := s.entry(key, target)
	if target != entry.Target {
		entry.shrinking = target < entry.Target
	}
	spring := grow
	if entry.shrinking {
		spring = shrink
	}
	return s.advance(entry, target, spring)
}

func (s *Scene) entry(key string, initial float32) *sceneFloat {
	if s.floats == nil {
		s.floats = make(map[string]*sceneFloat)
	}
	value, ok := s.floats[key]
	if !ok {
		value = &sceneFloat{}
		value.Snap(initial)
		s.floats[key] = value
	}
	return value
}

func (s *Scene) advance(value *sceneFloat, target float32, spring Spring) float32 {
	value.Retarget(target)
	if value.lastUsed == s.frame {
		if !value.Settled(spring) {
			s.animating = true
		}
		return value.Value
	}
	value.lastUsed = s.frame
	if value.Step(spring, s.delta) {
		s.animating = true
	}
	return value.Value
}

// Unit is Float with a boolean target.
func (s *Scene) Unit(key string, on bool, spring Spring) float32 {
	return s.Float(key, Unit(on), spring)
}

// Snap sets key immediately and may be called before the first frame to choose
// a non-target starting value.
func (s *Scene) Snap(key string, value float32) {
	entry := s.entry(key, value)
	entry.Snap(value)
	entry.lastUsed = s.frame
}

// Peek returns key's current value without stepping it, and whether it exists.
func (s *Scene) Peek(key string) (float32, bool) {
	entry, ok := s.floats[key]
	if !ok {
		return 0, false
	}
	return entry.Value, true
}

// Forget drops key so its next read starts fresh.
func (s *Scene) Forget(key string) { delete(s.floats, key) }

// Track marks the frame as animating for a reason outside the scene's own
// values, such as a running timeline.
func (s *Scene) Track(animating bool) {
	if animating {
		s.animating = true
	}
}

// Timeline marks the scene animating while t runs and returns its progress.
func (s *Scene) Timeline(t Timeline) float32 {
	if !t.Done(s.now) {
		s.animating = true
	}
	return t.Progress(s.now)
}

// Animating reports whether any value moved this frame.
func (s *Scene) Animating() bool { return s.animating }

// End forgets values no frame has read for a while.
func (s *Scene) End() {
	maps.DeleteFunc(s.floats, func(_ string, entry *sceneFloat) bool {
		return s.frame-entry.lastUsed > evictAfterFrames
	})
}

// Len returns the number of tracked values.
func (s *Scene) Len() int { return len(s.floats) }
