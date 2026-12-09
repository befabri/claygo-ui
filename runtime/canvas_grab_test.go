package runtime

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/input"
)

func grabbedStub(t *testing.T) *stubCanvas {
	t.Helper()
	surface := &stubCanvas{}
	if err := surface.StageCanvas(CanvasFrame{Input: Region{Full: true}}); err != nil {
		t.Fatal(err)
	}
	if err := surface.SetGrab(true); err != nil {
		t.Fatal(err)
	}
	return surface
}

// A failed platform surface stops the loop, even while it dismisses.
func TestPlatformSurfaceErrorStopsTheLoop(t *testing.T) {
	failed := errors.New("resize failed")
	for _, dismissing := range []bool{false, true} {
		s := &session{platform: &stubCanvas{err: failed}, dismissing: dismissing}
		if action, wait, err := s.step(time.Now(), false); action != loopStop || wait != 0 || !errors.Is(err, failed) {
			t.Fatalf("dismissing=%v: step=%v wait=%v err=%v", dismissing, action, wait, err)
		}
	}
}

// pendingInputRelease has no renderer, host, or application. Once the compact
// commit has been submitted, a hidden output must release without using any of
// those resources again.
func pendingInputRelease(t *testing.T) (*session, *stubCanvas, *bytes.Buffer, time.Time) {
	t.Helper()
	surface := grabbedStub(t)
	warnings := &bytes.Buffer{}
	s := &session{
		options: Options{Surface: SurfaceCanvas}, platform: surface,
		input: input.New(nil), warnings: warnings,
	}
	now := time.Unix(100, 0)
	if s.resolveGrab(surface, now) {
		t.Fatal("an unheld close retained modal input")
	}
	if err := surface.StageCanvas(compactCanvas()); err != nil {
		t.Fatal(err)
	}
	if err := s.finishGrab(surface, false, now); err != nil {
		t.Fatal(err)
	}
	return s, surface, warnings, now
}

func TestInputCommitTimeoutReleasesIdleGrabWithoutRendering(t *testing.T) {
	s, surface, warnings, start := pendingInputRelease(t)
	token := surface.token
	for _, elapsed := range []time.Duration{0, inputCommitFailSafe - time.Nanosecond} {
		action, wait, err := s.step(start.Add(elapsed), false)
		if err != nil || action != loopWait || wait != inputCommitFailSafe-elapsed || !surface.GrabActive() || warnings.Len() != 0 {
			t.Fatalf("before deadline: action=%v wait=%v active=%t warnings=%q err=%v", action, wait, surface.GrabActive(), warnings.String(), err)
		}
	}
	for _, elapsed := range []time.Duration{inputCommitFailSafe, inputCommitFailSafe + time.Hour} {
		action, wait, err := s.step(start.Add(elapsed), false)
		if err != nil || action != loopWait || wait != 0 || surface.GrabActive() {
			t.Fatalf("at/after deadline: action=%v wait=%v active=%t err=%v", action, wait, surface.GrabActive(), err)
		}
	}
	if surface.forced != 1 || surface.waiting() || strings.Count(warnings.String(), "forcing keyboard focus release") != 1 {
		t.Fatalf("timeout cleanup: forced=%d waiting=%t warnings=%q", surface.forced, surface.waiting(), warnings.String())
	}
	// The old callback must neither acknowledge nor release a later open.
	s.canvas.Keyboard = true
	if !s.resolveGrab(surface, start.Add(time.Hour)) {
		t.Fatal("a later open did not acquire")
	}
	if err := surface.StageCanvas(CanvasFrame{Input: Region{Full: true}}); err != nil {
		t.Fatal(err)
	}
	if err := s.finishGrab(surface, true, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	surface.applyInput(token)
	if !surface.GrabActive() || surface.TakeInputApplied() {
		t.Fatal("expired callback affected the later open")
	}
}

func TestInputCommitTimeoutKeepsDeadlineWhenRegionChanges(t *testing.T) {
	s, surface, warnings, start := pendingInputRelease(t)
	for index, height := range []int{10, 30, 40} {
		now := start.Add(time.Duration(index+1) * inputCommitFailSafe / 4)
		frame := compactCanvas()
		frame.Input.Rects[0].Height = height
		if err := surface.StageCanvas(frame); err != nil {
			t.Fatal(err)
		}
		if err := s.finishGrab(surface, s.resolveGrab(surface, now), now); err != nil {
			t.Fatal(err)
		}
	}
	if action, _, err := s.step(start.Add(inputCommitFailSafe), false); err != nil || action != loopWait || surface.GrabActive() || warnings.Len() == 0 {
		t.Fatalf("changing input renewed the release deadline: active=%t action=%v warnings=%q err=%v", surface.GrabActive(), action, warnings.String(), err)
	}
}

func TestInputCommitAcknowledgedAtDeadlineDoesNotForceRelease(t *testing.T) {
	s, surface, warnings, start := pendingInputRelease(t)
	surface.applyInput(surface.token)
	deadline := start.Add(inputCommitFailSafe)
	if action, _, err := s.step(deadline, false); err != nil || action != loopDraw || !surface.GrabActive() {
		t.Fatalf("acknowledgment did not let queued input run before release: action=%v active=%t err=%v", action, surface.GrabActive(), err)
	}
	if err := s.finishGrab(surface, s.resolveGrab(surface, deadline), deadline); err != nil {
		t.Fatal(err)
	}
	if surface.GrabActive() || warnings.Len() != 0 || !s.grabReleaseDeadline.IsZero() {
		t.Fatalf("timely acknowledgment forced or retained release: active=%t warnings=%q deadline=%v", surface.GrabActive(), warnings.String(), s.grabReleaseDeadline)
	}
}

func TestInputCommitTimeoutIsCanceledWithInteractionOwnership(t *testing.T) {
	for _, action := range []string{"reopen", "compositor-cancel", "output-close", "destroy"} {
		t.Run(action, func(t *testing.T) {
			s, surface, warnings, start := pendingInputRelease(t)
			token := surface.token
			switch action {
			case "reopen":
				s.canvas.Keyboard = true
				if err := surface.StageCanvas(CanvasFrame{Input: Region{Full: true}}); err != nil {
					t.Fatal(err)
				}
				if err := s.finishGrab(surface, s.resolveGrab(surface, start), start); err != nil {
					t.Fatal(err)
				}
			case "compositor-cancel":
				surface.cancelGrab()
			case "output-close":
				surface.requestClose = func() { s.ended = true }
				surface.closeOutput()
			case "destroy":
				surface.Close()
			}
			surface.applyInput(token)
			if _, _, err := s.step(start.Add(inputCommitFailSafe+time.Second), false); err != nil {
				t.Fatal(err)
			}
			if surface.GrabActive() != (action == "reopen") || warnings.Len() != 0 || surface.waiting() {
				t.Fatalf("canceled wait affected ownership: active=%t waiting=%t warnings=%q", surface.GrabActive(), surface.waiting(), warnings.String())
			}
		})
	}
}

func TestForcedCanvasFrameCanReopenAtTheInputCommitDeadline(t *testing.T) {
	var warnings bytes.Buffer
	app := &canvasApp{open: true, reserved: 12}
	v := canvasScreen(t, app, &warnings)
	surface := &stubCanvas{}
	v.session.platform = surface
	drawCanvas(t, v)
	app.open = false
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	v.setNow(v.session.grabReleaseDeadline)
	app.open = true
	// Frame intentionally evaluates direct application state even without an
	// input wake. Expiry must not run ahead of this promised layout pass.
	drawCanvas(t, v)
	if !surface.GrabActive() || !v.session.canvasFrame.Input.Full || surface.waiting() || warnings.Len() != 0 {
		t.Fatalf("forced reopen was preempted by expiry: active=%t input=%+v waiting=%t warnings=%q", surface.GrabActive(), v.session.canvasFrame.Input, surface.waiting(), warnings.String())
	}
}

func TestFreshKeyAtInputCommitDeadlineGetsItsOwnHeldInterval(t *testing.T) {
	for _, lostEscape := range []bool{false, true} {
		name := "unheld close"
		if lostEscape {
			name = "expired Escape released in the same batch"
		}
		t.Run(name, func(t *testing.T) {
			var warnings bytes.Buffer
			app := &canvasApp{open: true, reserved: 12}
			v := canvasScreen(t, app, &warnings)
			surface := &stubCanvas{}
			v.session.platform = surface
			drawCanvas(t, v)
			v.Focus()
			if lostEscape {
				v.KeyDown(sdl.K_ESCAPE, 0)
			}
			app.open = false
			if err := v.Settle(); err != nil {
				t.Fatal(err)
			}
			if lostEscape {
				advanceCanvas(t, v, keyboardHoldFailSafe+DefaultFrameInterval)
			}
			oldToken := surface.token
			deadline := v.session.grabReleaseDeadline
			v.setNow(deadline)
			if lostEscape {
				v.KeyUp(sdl.K_ESCAPE, 0)
			}
			v.KeyDown(sdl.K_X, 0)
			drawCanvas(t, v)
			surface.applyInput(oldToken)
			if !surface.GrabActive() || !v.session.canvasFrame.Input.Full || !v.session.grabReleaseDeadline.IsZero() || v.session.grabGate.deadline != deadline.Add(keyboardHoldFailSafe) {
				t.Fatalf("fresh key inherited an expired wait: active=%t input=%+v release=%v key=%v", surface.GrabActive(), v.session.canvasFrame.Input, v.session.grabReleaseDeadline, v.session.grabGate.deadline)
			}
			advanceCanvas(t, v, time.Second)
			if !surface.GrabActive() {
				t.Fatal("fresh key leaked before its own release")
			}
			v.KeyUp(sdl.K_X, 0)
			drawCanvas(t, v)
			surface.applyInput(surface.token)
			drawCanvas(t, v)
			if surface.GrabActive() || strings.Contains(warnings.String(), "forcing keyboard focus release") {
				t.Fatalf("fresh key did not release cleanly: active=%t warnings=%q", surface.GrabActive(), warnings.String())
			}
			wantKeyWarnings := 0
			if lostEscape {
				wantKeyWarnings = 1
			}
			if strings.Count(warnings.String(), "keys still down") != wantKeyWarnings {
				t.Fatalf("fresh key inherited a lost-key warning: %q", warnings.String())
			}
		})
	}
}

func TestNewHeldKeyRearmsTheInputCommitTimeoutAfterRelease(t *testing.T) {
	s, surface, warnings, start := pendingInputRelease(t)
	s.policy.hold.focusGained(nil)
	s.policy.hold.keyDown(sdl.SCANCODE_X)
	if !s.resolveGrab(surface, start.Add(time.Second)) {
		t.Fatal("a newly pressed key did not restore modal ownership")
	}
	if err := surface.StageCanvas(CanvasFrame{Input: Region{Full: true}}); err != nil {
		t.Fatal(err)
	}
	if err := s.finishGrab(surface, true, start.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	s.policy.hold.keyUp(sdl.SCANCODE_X)
	released := start.Add(1500 * time.Millisecond)
	if s.resolveGrab(surface, released) {
		t.Fatal("released key retained modal ownership")
	}
	if err := surface.StageCanvas(compactCanvas()); err != nil {
		t.Fatal(err)
	}
	if err := s.finishGrab(surface, false, released); err != nil {
		t.Fatal(err)
	}
	if _, wait, err := s.step(start.Add(inputCommitFailSafe), false); err != nil || !surface.GrabActive() || wait != 1500*time.Millisecond || warnings.Len() != 0 {
		t.Fatalf("new key inherited the old release deadline: active=%t wait=%v warnings=%q err=%v", surface.GrabActive(), wait, warnings.String(), err)
	}
	if _, _, err := s.step(released.Add(inputCommitFailSafe), false); err != nil || surface.GrabActive() || warnings.Len() == 0 {
		t.Fatalf("new compact commit was not bounded: active=%t warnings=%q err=%v", surface.GrabActive(), warnings.String(), err)
	}
}

func TestLostKeyAndMissingInputCommitEachHaveABoundedWait(t *testing.T) {
	surface := grabbedStub(t)
	var warnings bytes.Buffer
	s := &session{options: Options{Surface: SurfaceCanvas}, platform: surface, warnings: &warnings}
	s.policy.hold.focusGained(nil)
	s.policy.hold.keyDown(sdl.SCANCODE_ESCAPE)
	start := time.Unix(100, 0)
	if !s.resolveGrab(surface, start) || !s.grabReleaseDeadline.IsZero() {
		t.Fatal("input deadline started before the held key gate cleared")
	}
	keyDeadline := start.Add(keyboardHoldFailSafe)
	if s.resolveGrab(surface, keyDeadline) {
		t.Fatal("lost-key fail-safe retained modal input")
	}
	if err := surface.StageCanvas(compactCanvas()); err != nil {
		t.Fatal(err)
	}
	if err := s.finishGrab(surface, false, keyDeadline); err != nil {
		t.Fatal(err)
	}
	if _, wait, err := s.step(keyDeadline.Add(inputCommitFailSafe-time.Nanosecond), false); err != nil || wait != time.Nanosecond || !surface.GrabActive() {
		t.Fatalf("input wait did not follow key wait: wait=%v active=%t err=%v", wait, surface.GrabActive(), err)
	}
	if _, _, err := s.step(keyDeadline.Add(inputCommitFailSafe), false); err != nil || surface.GrabActive() {
		t.Fatalf("lost key and absent callback retained focus forever: active=%t err=%v", surface.GrabActive(), err)
	}
	if strings.Count(warnings.String(), "keys still down") != 1 || strings.Count(warnings.String(), "forcing keyboard focus release") != 1 {
		t.Fatalf("each lost release must warn once: %q", warnings.String())
	}
}

func compactCanvas() CanvasFrame {
	return CanvasFrame{Input: Region{Rects: []Rect{{Width: 320, Height: 20}}}}
}

func TestGrabCanceledDuringPresentationDoesNotReacquireBeforeLayout(t *testing.T) {
	surface := grabbedStub(t)
	s := &session{options: Options{Surface: SurfaceCanvas}, platform: surface,
		input: input.New(nil), canvas: CanvasRequest{Keyboard: true}}
	now := time.Unix(100, 0)
	active := s.resolveGrab(surface, now)
	if !active {
		t.Fatal("open canvas did not request focus")
	}
	// SDL may dispatch native callbacks inside Present, after resolveGrab
	// chose this frame's ownership and before finishGrab submits that choice.
	surface.cancelGrab()
	if err := s.finishGrab(surface, active, now); err != nil {
		t.Fatal(err)
	}
	if surface.GrabActive() || surface.acquired != 1 {
		t.Fatal("the stale frame reacquired focus after compositor cancellation")
	}
	if action, _, err := s.step(now, false); err != nil || action != loopDraw || !s.input.FocusLost() {
		t.Fatalf("next layout missed cancellation: action=%v err=%v focusLost=%v", action, err, s.input.FocusLost())
	}
	if s.resolveGrab(surface, now) {
		t.Fatal("unacknowledged cancellation still requested focus")
	}
	s.canvas.Keyboard = false
	s.resolveGrab(surface, now)
	s.canvas.Keyboard = true
	if err := s.finishGrab(surface, s.resolveGrab(surface, now), now); err != nil || !surface.GrabActive() {
		t.Fatalf("a fresh open could not acquire focus: %v", err)
	}
}

func TestCanvasWaitsForInputCommitWithoutRedrawingOrLosingReopen(t *testing.T) {
	requireHeadless(t)
	app := &canvasApp{open: true, reserved: 12}
	v := canvasScreen(t, app, nil)
	surface := &stubCanvas{}
	v.session.platform = surface
	drawCanvas(t, v)
	app.open = false
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	if !surface.GrabActive() || !surface.waiting() || v.session.canvasFrame.Input.Full {
		t.Fatal("settled close did not wait with compact input for compositor application")
	}
	token := surface.token
	frames := v.Frames()
	advanceCanvas(t, v, time.Second)
	if v.Frames() != frames || surface.token != token {
		t.Fatal("a delayed compositor callback caused redraws or moved the release boundary")
	}
	// Ordinary input can still wake the session while the callback is delayed.
	app.open = true
	drawCanvas(t, v)
	surface.applyInput(token)
	if !surface.GrabActive() || !v.session.canvasFrame.Input.Full {
		t.Fatalf("reopening while waiting lost the grab: active=%t frame=%+v canceled=%t", surface.GrabActive(), v.session.canvasFrame, v.session.grabCanceled)
	}
}

func TestExpiredKeyHoldDoesNotRestartWhileInputCommitWaits(t *testing.T) {
	requireHeadless(t)
	var warnings bytes.Buffer
	app := &canvasApp{open: true, reserved: 12}
	v := canvasScreen(t, app, &warnings)
	surface := &stubCanvas{}
	v.session.platform = surface
	drawCanvas(t, v)
	v.Focus()
	v.KeyDown(sdl.K_ESCAPE, 0)
	app.open = false
	drawCanvas(t, v)
	advanceCanvas(t, v, keyboardHoldFailSafe+DefaultFrameInterval)
	if !surface.GrabActive() || !surface.waiting() || v.session.canvasFrame.Input.Full {
		t.Fatal("expired key hold did not wait for the compact input commit")
	}
	token := surface.token
	for range 4 {
		drawCanvas(t, v)
		if surface.token != token || v.session.canvasFrame.Input.Full {
			t.Fatal("another frame restarted the expired hold and replaced its input commit")
		}
	}
	frames := v.Frames()
	advanceCanvas(t, v, time.Second)
	if v.Frames() != frames || strings.Count(warnings.String(), "keys still down") != 1 {
		t.Fatalf("waiting for input application redrew or repeatedly warned: frames %d -> %d, warnings %q", frames, v.Frames(), warnings.String())
	}
	surface.applyInput(token)
	drawCanvas(t, v)
	if surface.GrabActive() {
		t.Fatal("applied input did not finish the expired key release")
	}
}

func TestInputCommitCompletionAllowsANewKeyToKeepTheGrab(t *testing.T) {
	requireHeadless(t)
	app := &canvasApp{open: true, reserved: 12}
	v := canvasScreen(t, app, nil)
	surface := &stubCanvas{}
	v.session.platform = surface
	drawCanvas(t, v)
	v.Focus()
	app.open = false
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	token := surface.token
	// SDL may deliver the callback while keyboard input is waiting in its
	// event queue. Focus cannot be dropped from that native callback itself.
	surface.applyInput(token)
	v.KeyDown(sdl.K_X, 0)
	if !surface.GrabActive() {
		t.Fatal("native callback released focus before queued key input was handled")
	}
	drawCanvas(t, v)
	if !surface.GrabActive() || !v.session.canvasFrame.Input.Full {
		t.Fatal("new key did not restore the hold and modal input")
	}
	v.KeyUp(sdl.K_X, 0)
	drawCanvas(t, v)
	if !surface.GrabActive() || !surface.waiting() {
		t.Fatal("new key release did not wait for its own contracted input commit")
	}
	surface.applyInput(surface.token)
	drawCanvas(t, v)
	if surface.GrabActive() {
		t.Fatal("acknowledged input did not finish the new key's release")
	}
}

func TestAppliedInputReleasesWhileTheVisualCloseKeepsShrinking(t *testing.T) {
	requireHeadless(t)
	app := &canvasApp{open: true, reserved: 12}
	v := canvasScreen(t, app, nil)
	surface := &stubCanvas{}
	v.session.platform = surface
	drawCanvas(t, v)
	app.open = false
	drawCanvas(t, v)
	if !v.Animating() || !surface.GrabActive() || !surface.waiting() {
		t.Fatal("fixture did not start a shrinking scene with a pending compact input commit")
	}
	surface.applyInput(surface.token)
	drawCanvas(t, v)
	if surface.GrabActive() || !v.Animating() || app.height <= 12 {
		t.Fatalf("applied compact input must release before the remaining visual motion: active=%t animating=%t height=%v", surface.GrabActive(), v.Animating(), app.height)
	}
}
