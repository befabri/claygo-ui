package motion

import (
	"github.com/befabri/claygo"
	"math"
	"testing"
	"time"
)

func stepUntilSettled(t *testing.T, value *Float, spring Spring, dt time.Duration, limit int) int {
	t.Helper()
	for step := 1; step <= limit; step++ {
		if !value.Step(spring, dt) {
			return step
		}
	}
	t.Fatalf("spring %+v never settled: %+v", spring, *value)
	return 0
}

func TestCriticallyDampedSpringApproachesWithoutOvershoot(t *testing.T) {
	value := Float{}
	value.Snap(0)
	value.Retarget(100)
	previous := float32(0)
	for step := range 200 {
		moving := value.Step(Settle, 8*time.Millisecond)
		if value.Value < previous-1e-3 || value.Value > 100+1e-3 {
			t.Fatalf("step %d: value %v left [previous %v, target]", step, value.Value, previous)
		}
		previous = value.Value
		if !moving {
			break
		}
	}
	if value.Value != 100 || value.Velocity != 0 {
		t.Fatalf("settled at %+v, want exactly on target", value)
	}
	if elapsed := 8 * time.Millisecond * time.Duration(stepUntilSettled(t, &Float{Value: 0, Target: 100}, Settle, 8*time.Millisecond, 500)); elapsed > 1200*time.Millisecond || elapsed < 200*time.Millisecond {
		t.Fatalf("settle time %v is outside the expected band", elapsed)
	}
}

func TestUnderdampedSpringOvershootsOnceAndSettles(t *testing.T) {
	value := Float{}
	value.Snap(0)
	value.Retarget(100)
	overshoot := float32(0)
	for range 400 {
		if !value.Step(Morph, 4*time.Millisecond) {
			break
		}
		overshoot = max(overshoot, value.Value-100)
	}
	if overshoot <= 0.5 || overshoot > 10 {
		t.Fatalf("overshoot = %v, want a small visible overshoot", overshoot)
	}
	if value.Value != 100 {
		t.Fatalf("did not settle: %+v", value)
	}
}

func TestOverdampedSpringCreepsMonotonically(t *testing.T) {
	spring := Spring{Response: 0.3, Damping: 1.6, Precision: 0.1}
	value := Float{}
	value.Snap(10)
	value.Retarget(0)
	previous := value.Value
	for step := range 400 {
		if !value.Step(spring, 5*time.Millisecond) {
			break
		}
		if value.Value > previous+1e-4 || value.Value < -1e-3 {
			t.Fatalf("step %d: value %v is not monotonic", step, value.Value)
		}
		previous = value.Value
	}
	if value.Value != 0 {
		t.Fatalf("did not settle: %+v", value)
	}
}

func TestSpringIsIndependentOfFrameRate(t *testing.T) {
	sample := func(dt time.Duration) float32 {
		value := Float{}
		value.Snap(0)
		value.Retarget(1)
		elapsed := time.Duration(0)
		for elapsed < 150*time.Millisecond {
			value.Step(Quick, dt)
			elapsed += dt
		}
		return value.Value
	}
	fast, slow := sample(4*time.Millisecond), sample(25*time.Millisecond)
	if math.Abs(float64(fast-slow)) > 0.02 {
		t.Fatalf("150 ms at 4 ms steps = %v, at 25 ms steps = %v", fast, slow)
	}
	if fast < 0.5 || fast > 0.99 {
		t.Fatalf("Quick reaches %v after 150 ms, want most of the way", fast)
	}
}

func TestRetargetMidFlightKeepsVelocity(t *testing.T) {
	value := Float{}
	value.Snap(0)
	value.Retarget(100)
	for range 5 {
		value.Step(Settle, 16*time.Millisecond)
	}
	velocity := value.Velocity
	if velocity <= 0 {
		t.Fatalf("no velocity after five frames: %+v", value)
	}
	value.Retarget(0)
	if value.Velocity != velocity {
		t.Fatal("retarget changed the velocity")
	}
	value.Step(Settle, 16*time.Millisecond)
	if value.Velocity >= velocity {
		t.Fatalf("velocity did not turn after retargeting: %+v", value)
	}
}

func TestLongFramesAreBounded(t *testing.T) {
	value := Float{}
	value.Snap(0)
	value.Retarget(1)
	value.Step(Quick, 10*time.Second)
	if value.Value >= 1 {
		t.Fatalf("a ten second frame finished the motion: %+v", value)
	}
}

func TestHaloEasingIsMonotonicAndLeavesFast(t *testing.T) {
	previous := float32(-1)
	for step := range 101 {
		value := Halo(float32(step) / 100)
		if value < previous {
			t.Fatalf("halo not monotonic at %d: %v < %v", step, value, previous)
		}
		previous = value
	}
	if Halo(0) != 0 || Halo(1) != 1 || Halo(-1) != 0 || Halo(2) != 1 {
		t.Fatal("halo endpoints")
	}
	if Halo(0.25) < 0.6 {
		t.Fatalf("Halo(0.25) = %v, want an early rise", Halo(0.25))
	}
	if Linear(0.3) != 0.3 || Linear(2) != 1 {
		t.Fatal("linear")
	}
}

func TestTimelineProgress(t *testing.T) {
	start := time.Date(2026, time.September, 1, 9, 41, 0, 0, time.UTC)
	timeline := Begin(start, 400*time.Millisecond, Linear)
	if got := timeline.Progress(start.Add(-time.Second)); got != 0 {
		t.Fatalf("before start = %v", got)
	}
	if got := timeline.Progress(start.Add(100 * time.Millisecond)); got < 0.24 || got > 0.26 {
		t.Fatalf("quarter = %v", got)
	}
	if !timeline.Done(start.Add(400*time.Millisecond)) || timeline.Done(start.Add(399*time.Millisecond)) {
		t.Fatal("done boundary")
	}
	if (Timeline{}).Progress(start) != 1 || !(Timeline{}).Done(start) {
		t.Fatal("zero timeline is finished")
	}
}

func TestSceneTracksValuesAndEvictsUnusedOnes(t *testing.T) {
	var scene Scene
	now := time.Date(2026, time.September, 1, 9, 41, 0, 0, time.UTC)
	scene.Begin(now)
	if got := scene.Unit("hover", true, Quick); got != 1 {
		t.Fatalf("first read = %v, want the target", got)
	}
	if scene.Animating() {
		t.Fatal("a fresh value is animating")
	}
	scene.End()
	now = now.Add(16 * time.Millisecond)
	scene.Begin(now)
	first := scene.Unit("hover", false, Quick)
	if first >= 1 || first <= 0 || !scene.Animating() {
		t.Fatalf("retargeted value = %v animating=%v", first, scene.Animating())
	}
	if again := scene.Unit("hover", false, Quick); again != first {
		t.Fatalf("second read in one frame = %v, want %v", again, first)
	}
	if got := scene.FloatFrom("width", 100, 300, Settle); got < 100 || got > 120 {
		t.Fatalf("FloatFrom first frame = %v, want just past the initial 100", got)
	}
	scene.End()
	for range evictAfterFrames + 2 {
		now = now.Add(16 * time.Millisecond)
		scene.Begin(now)
		scene.Unit("hover", false, Quick)
		scene.End()
	}
	if _, ok := scene.Peek("width"); ok {
		t.Fatal("unused value was not evicted")
	}
	if value, ok := scene.Peek("hover"); !ok || value != 0 || scene.Animating() {
		t.Fatalf("hover = %v ok=%v animating=%v after settling", value, ok, scene.Animating())
	}
	scene.Snap("hover", 0.5)
	if value, _ := scene.Peek("hover"); value != 0.5 {
		t.Fatal("snap")
	}
	scene.Track(true)
	if !scene.Animating() {
		t.Fatal("track")
	}
	if scene.Delta() != 16*time.Millisecond || scene.Now() != now {
		t.Fatalf("delta=%v now=%v", scene.Delta(), scene.Now())
	}
}

func TestMixColorAndUnit(t *testing.T) {
	mixed := MixColor(claygo.Color{}, claygo.Color{R: 255, G: 100, B: 50, A: 200}, 0.5)
	if mixed.R != 127.5 || mixed.G != 50 || mixed.B != 25 || mixed.A != 100 {
		t.Fatalf("mixed = %+v", mixed)
	}
	if Unit(true) != 1 || Unit(false) != 0 || Lerp(2, 4, 0.25) != 2.5 {
		t.Fatal("unit or lerp")
	}
}

func TestFloatAsymmetricKeepsItsSpringUntilTheTargetMoves(t *testing.T) {
	var scene Scene
	start := time.Date(2026, time.September, 2, 0, 0, 0, 0, time.UTC)
	scene.Begin(start)
	if got := scene.FloatAsymmetric("size", 100, Morph, Settle); got != 100 {
		t.Fatalf("first read = %v, want the target", got)
	}
	overshot := false
	for step := 1; step <= 120; step++ {
		scene.Begin(start.Add(time.Duration(step) * 8 * time.Millisecond))
		if scene.FloatAsymmetric("size", 300, Morph, Settle) > 300+0.5 {
			overshot = true
		}
		scene.End()
	}
	if !overshot {
		t.Fatal("growth on the morph spring never overshot")
	}
	for step := 121; step <= 300; step++ {
		scene.Begin(start.Add(time.Duration(step) * 8 * time.Millisecond))
		if got := scene.FloatAsymmetric("size", 100, Morph, Settle); got < 100-0.5 {
			t.Fatalf("step %d: shrinking undershot to %v", step, got)
		}
		scene.End()
	}
	if got, _ := scene.Peek("size"); got != 100 {
		t.Fatalf("settled at %v", got)
	}
}
