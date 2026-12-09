// Package motion provides frame-time-based springs, timelines, and keyed scene
// state for immediate-mode UIs. Timestamp-based advancement makes motion
// independent of frame rate.
package motion

import (
	"math"
	"time"

	"github.com/befabri/claygo"
)

// Spring configures a damped oscillator: Response is its period in seconds;
// Damping below 1 overshoots, 1 is critical, and above 1 creeps; zero Precision
// uses the default threshold.
type Spring struct {
	Response  float32
	Damping   float32
	Precision float32
}

const (
	defaultPrecision = 0.001
	// maximumStep prevents a hidden surface from jumping to the end when it resumes.
	maximumStep = 100 * time.Millisecond
	// criticalTolerance avoids vanishing roots near critical damping.
	criticalTolerance = 1e-4
)

var (
	// Quick is for tints and small state changes.
	Quick = Spring{Response: 0.26, Damping: 1}
	// Morph moves geometry with a hint of overshoot.
	Morph = Spring{Response: 0.42, Damping: 0.84, Precision: 0.1}
	// Settle moves geometry without overshoot.
	Settle = Spring{Response: 0.38, Damping: 1, Precision: 0.1}
	// Slide is a fast geometry spring for selection highlights.
	Slide = Spring{Response: 0.3, Damping: 0.92, Precision: 0.1}
)

func (s Spring) response() float32 {
	if !(s.Response > 0) {
		return Quick.Response
	}
	return s.Response
}

func (s Spring) omega() float32 {
	return 2 * math.Pi / s.response()
}

func (s Spring) ratio() float32 {
	if !(s.Damping > 0) {
		return 1
	}
	return s.Damping
}

func (s Spring) precision() float32 {
	if !(s.Precision > 0) {
		return defaultPrecision
	}
	return s.Precision
}

// Float is an animated scalar whose velocity is preserved when its target changes.
type Float struct {
	Value    float32
	Velocity float32
	Target   float32
}

// Snap moves the value to v immediately and stops it.
func (f *Float) Snap(v float32) {
	f.Value, f.Target, f.Velocity = v, v, 0
}

// Retarget changes where the value is heading without disturbing its
// current position or speed.
func (f *Float) Retarget(target float32) { f.Target = target }

// Settled reports whether the value is at rest on its target for spring.
func (f *Float) Settled(spring Spring) bool {
	precision := spring.precision()
	return abs(f.Value-f.Target) <= precision && abs(f.Velocity)*spring.response() <= precision
}

// Step advances f toward its target and reports whether it is still moving.
func (f *Float) Step(spring Spring, dt time.Duration) bool {
	if f.Settled(spring) {
		f.Value, f.Velocity = f.Target, 0
		return false
	}
	if dt <= 0 {
		return true
	}
	t := float32(min(dt, maximumStep).Seconds())
	x0 := f.Value - f.Target
	v0 := f.Velocity
	omega := spring.omega()
	zeta := spring.ratio()
	var x, v float32
	switch {
	case abs(zeta-1) < criticalTolerance:
		decay := exp(-omega * t)
		b := v0 + omega*x0
		x = decay * (x0 + b*t)
		v = decay * (b - omega*(x0+b*t))
	case zeta < 1:
		damped := omega * float32(math.Sqrt(float64(1-zeta*zeta)))
		decay := exp(-zeta * omega * t)
		cos, sin := cosSin(damped * t)
		b := (v0 + zeta*omega*x0) / damped
		x = decay * (x0*cos + b*sin)
		v = decay * (-zeta*omega*(x0*cos+b*sin) + damped*(b*cos-x0*sin))
	default:
		root := omega * float32(math.Sqrt(float64(zeta*zeta-1)))
		r1 := -zeta*omega + root
		r2 := -zeta*omega - root
		c1 := (v0 - r2*x0) / (r1 - r2)
		c2 := x0 - c1
		e1, e2 := exp(r1*t), exp(r2*t)
		x = c1*e1 + c2*e2
		v = c1*r1*e1 + c2*r2*e2
	}
	f.Value = f.Target + x
	f.Velocity = v
	if f.Settled(spring) {
		f.Value, f.Velocity = f.Target, 0
		return false
	}
	return true
}

// Curve maps linear progress in [0, 1] to eased progress.
type Curve func(t float32) float32

// Linear is the identity curve.
func Linear(t float32) float32 { return clamp01(t) }

// Halo evaluates cubic-bezier(0.2, 0.9, 0.2, 1) over [0, 1].
func Halo(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	const x1, y1, x2, y2 = 0.2, 0.9, 0.2, 1.0
	bezier := func(p1, p2, u float32) float32 {
		inverse := 1 - u
		return 3*inverse*inverse*u*p1 + 3*inverse*u*u*p2 + u*u*u
	}
	low, high := float32(0), float32(1)
	u := t
	for range 24 {
		if bezier(x1, x2, u) < t {
			low = u
		} else {
			high = u
		}
		u = (low + high) / 2
	}
	return bezier(y1, y2, u)
}

// Timeline is a one-shot transition; its zero value is complete.
type Timeline struct {
	Start    time.Time
	Duration time.Duration
	Curve    Curve
}

// Begin returns a timeline starting now.
func Begin(now time.Time, duration time.Duration, curve Curve) Timeline {
	return Timeline{Start: now, Duration: duration, Curve: curve}
}

// Progress returns the eased progress at now, or 1 once the timeline is over.
func (t Timeline) Progress(now time.Time) float32 {
	if t.Duration <= 0 || !now.Before(t.Start.Add(t.Duration)) {
		return 1
	}
	if now.Before(t.Start) {
		return 0
	}
	linear := float32(now.Sub(t.Start)) / float32(t.Duration)
	if t.Curve == nil {
		return Linear(linear)
	}
	return t.Curve(linear)
}

// Done reports whether the timeline has finished at now.
func (t Timeline) Done(now time.Time) bool {
	return t.Duration <= 0 || !now.Before(t.Start.Add(t.Duration))
}

// Lerp interpolates from a to b by t.
func Lerp(a, b, t float32) float32 { return a + (b-a)*t }

// MixColor interpolates two colours channel by channel.
func MixColor(a, b claygo.Color, t float32) claygo.Color {
	return claygo.Color{R: Lerp(a.R, b.R, t), G: Lerp(a.G, b.G, t), B: Lerp(a.B, b.B, t), A: Lerp(a.A, b.A, t)}
}

// Unit converts a boolean into a spring target.
func Unit(on bool) float32 {
	if on {
		return 1
	}
	return 0
}

func clamp01(t float32) float32 { return min(max(t, 0), 1) }

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func exp(v float32) float32 { return float32(math.Exp(float64(v))) }

func cosSin(v float32) (float32, float32) {
	sin, cos := math.Sincos(float64(v))
	return float32(cos), float32(sin)
}
