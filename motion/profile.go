package motion

import (
	"math"
	"strings"
	"time"
)

// Profile is one motion language: the springs a surface binds to its
// geometry, tints, and highlights, and the delay between staggered
// entrances. A profile is derived from two human numbers, how long a
// change takes to settle and how far it overshoots, so a configuration
// file never has to name a damping ratio.
type Profile struct {
	Name string
	// Duration is the time from a change to its settled end, and Overshoot
	// the fraction of the travel geometry passes its target by.
	Duration  time.Duration
	Overshoot float32
	// Stagger separates the entrances of sibling modules or cards.
	Stagger time.Duration
	// Quick drives tints, presence, and entrances.
	Quick Spring
	// Morph drives growing geometry and Settle shrinking geometry.
	Morph  Spring
	Settle Spring
	// Slide drives selection highlights and pill widths.
	Slide Spring
}

const (
	// maximumOvershoot keeps a spring from ringing for longer than its
	// duration promises.
	maximumOvershoot = 0.6
	// settledFraction is the remaining amplitude a spring is called settled at.
	settledFraction = 0.01
	// criticalSettleFactor is the response, as a fraction of the settle
	// duration, at which a critically damped spring reaches settledFraction.
	criticalSettleFactor = 0.946
	// quickFactor and slideFactor scale the geometry duration for tints and
	// highlights, which should feel a step ahead of the surface they sit on.
	quickFactor = 0.8
	slideFactor = 0.75
	// geometryPrecision is in layout units.
	geometryPrecision = 0.1
)

// Preset names.
const (
	PresetSnappy   = "snappy"
	PresetStandard = "standard"
	PresetFluid    = "fluid"
	PresetCustom   = "custom"
)

// PresetNames lists the built-in profiles in the order a control offers them.
var PresetNames = [...]string{PresetSnappy, PresetStandard, PresetFluid}

// Preset returns the named built-in profile.
func Preset(name string) (Profile, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case PresetSnappy:
		return Custom(PresetSnappy, 200*time.Millisecond, 0, 8*time.Millisecond), true
	case PresetStandard, "":
		return Custom(PresetStandard, 340*time.Millisecond, 0.10, 24*time.Millisecond), true
	case PresetFluid:
		return Custom(PresetFluid, 480*time.Millisecond, 0.18, 40*time.Millisecond), true
	default:
		return Profile{}, false
	}
}

// Standard is the profile every surface uses until configuration says otherwise.
func Standard() Profile {
	profile, _ := Preset(PresetStandard)
	return profile
}

// Custom derives a profile from a settle duration, an overshoot fraction,
// and a stagger. Out-of-range values are clamped rather than rejected so a
// live edit never leaves a surface without motion.
func Custom(name string, duration time.Duration, overshoot float32, stagger time.Duration) Profile {
	duration = max(duration, 40*time.Millisecond)
	overshoot = min(max(overshoot, 0), maximumOvershoot)
	stagger = max(stagger, 0)
	damping := DampingForOvershoot(overshoot)
	return Profile{
		Name: name, Duration: duration, Overshoot: overshoot, Stagger: stagger,
		Quick:  Spring{Response: ResponseForDuration(time.Duration(float64(duration)*quickFactor), 1), Damping: 1},
		Morph:  Spring{Response: ResponseForDuration(duration, damping), Damping: damping, Precision: geometryPrecision},
		Settle: Spring{Response: ResponseForDuration(duration, 1), Damping: 1, Precision: geometryPrecision},
		Slide:  Spring{Response: ResponseForDuration(time.Duration(float64(duration)*slideFactor), damping), Damping: damping, Precision: geometryPrecision},
	}
}

// DampingForOvershoot returns the damping ratio whose first overshoot is the
// given fraction of the travel; zero or less is critically damped.
func DampingForOvershoot(overshoot float32) float32 {
	if !(overshoot > 0) {
		return 1
	}
	overshoot = min(overshoot, maximumOvershoot)
	logarithm := math.Log(float64(overshoot))
	return float32(-logarithm / math.Sqrt(math.Pi*math.Pi+logarithm*logarithm))
}

// ResponseForDuration returns the spring period, in seconds, that settles
// within duration at the given damping ratio.
func ResponseForDuration(duration time.Duration, damping float32) float32 {
	seconds := float32(duration.Seconds())
	if damping >= 1 {
		return seconds * criticalSettleFactor
	}
	// The envelope of an underdamped spring is exp(-damping·omega·t), which
	// reaches settledFraction after ln(1/settledFraction)/(damping·omega).
	factor := 2 * math.Pi * damping / float32(-math.Log(settledFraction))
	return seconds * min(factor, criticalSettleFactor)
}

// SettleTime is the wall time after which a spring with this profile's
// geometry is at rest, which timed wakeups can rely on.
func (p Profile) SettleTime() time.Duration { return p.Duration }
