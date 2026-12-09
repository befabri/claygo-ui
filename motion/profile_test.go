package motion

import (
	"math"
	"testing"
	"time"
)

func TestDampingForOvershootMatchesTheSpringItDescribes(t *testing.T) {
	if got := DampingForOvershoot(0); got != 1 {
		t.Fatalf("no overshoot = damping %v, want critical", got)
	}
	for _, overshoot := range []float32{0.05, 0.1, 0.18, 0.3} {
		damping := DampingForOvershoot(overshoot)
		if damping <= 0 || damping >= 1 {
			t.Fatalf("overshoot %v = damping %v, want underdamped", overshoot, damping)
		}
		spring := Spring{Response: 0.3, Damping: damping, Precision: 0.0001}
		value := Float{Value: 0, Target: 1}
		peak := float32(0)
		for range 400 {
			value.Step(spring, 2*time.Millisecond)
			peak = max(peak, value.Value)
		}
		if got := peak - 1; math.Abs(float64(got-overshoot)) > 0.01 {
			t.Fatalf("overshoot %v produced a peak of %v", overshoot, got)
		}
	}
	if DampingForOvershoot(5) != DampingForOvershoot(maximumOvershoot) {
		t.Fatal("overshoot is not clamped")
	}
}

func TestResponseForDurationSettlesWithinIt(t *testing.T) {
	for _, test := range []struct {
		duration  time.Duration
		overshoot float32
	}{{200 * time.Millisecond, 0}, {340 * time.Millisecond, 0.1}, {480 * time.Millisecond, 0.18}, {600 * time.Millisecond, 0.4}} {
		damping := DampingForOvershoot(test.overshoot)
		spring := Spring{Response: ResponseForDuration(test.duration, damping), Damping: damping, Precision: 0.0001}
		value := Float{Value: 0, Target: 1}
		// The duration promises the value is within 1% of its target from
		// then on; find the last moment it was further away than that.
		settled := time.Duration(0)
		for elapsed := time.Duration(0); elapsed < 2*time.Second; elapsed += time.Millisecond {
			value.Step(spring, time.Millisecond)
			if math.Abs(float64(value.Value-1)) > settledFraction {
				settled = elapsed + time.Millisecond
			}
		}
		if settled > test.duration*23/20 || settled < test.duration/2 {
			t.Fatalf("%v/%v settled after %v", test.duration, test.overshoot, settled)
		}
	}
}

func TestPresetsDifferInPaceAndCustomClamps(t *testing.T) {
	snappy, _ := Preset(PresetSnappy)
	standard, _ := Preset(PresetStandard)
	fluid, _ := Preset(PresetFluid)
	if !(snappy.Duration < standard.Duration && standard.Duration < fluid.Duration) {
		t.Fatalf("durations %v %v %v are not ordered", snappy.Duration, standard.Duration, fluid.Duration)
	}
	if !(snappy.Morph.Damping == 1 && standard.Morph.Damping < 1 && fluid.Morph.Damping < standard.Morph.Damping) {
		t.Fatalf("damping %v %v %v", snappy.Morph.Damping, standard.Morph.Damping, fluid.Morph.Damping)
	}
	if _, ok := Preset("bouncy"); ok {
		t.Fatal("unknown preset accepted")
	}
	if fallback, ok := Preset(""); !ok || fallback.Name != PresetStandard {
		t.Fatalf("empty preset = %+v", fallback)
	}
	custom := Custom(PresetCustom, 0, 9, -time.Second)
	if custom.Duration < 40*time.Millisecond || custom.Overshoot != maximumOvershoot || custom.Stagger != 0 {
		t.Fatalf("custom profile did not clamp: %+v", custom)
	}
	if custom.Settle.Damping != 1 || custom.Quick.Damping != 1 {
		t.Fatal("settle and quick springs must never overshoot")
	}
}
