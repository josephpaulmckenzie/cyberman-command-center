package camera

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// awakeTestCam returns a Camera whose capture startup fails
// fast (no ffmpeg), isolating awake-state behavior.
func awakeTestCam() *Camera {
	c := New()
	c.findFFmpegFn = func() string { return "" }
	return c
}

func waitDone(t *testing.T, wg *sync.WaitGroup, what string) {
	t.Helper()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("timeout waiting for %s (deadlock?)", what)
	}
}

// waitArmedIntent blocks until SetArmed records the wanted
// intent (signaled via armedChangedFn), failing with a
// diagnostic instead of hanging or polling Status.
func waitArmedIntent(t *testing.T, ch <-chan bool, want bool, what string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("timeout waiting for armed=%v intent (%s)", want, what)
		}
	}
}

// 1. Concurrent arm: exactly one caffeinate started/owned.
func TestAwakeConcurrentArmSingleStart(t *testing.T) {
	c := awakeTestCam()
	var starts, stops atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	c.AwakeStart = func() error {
		starts.Add(1)
		once.Do(func() { close(entered) })
		<-release // hold first startup open deterministically
		return nil
	}
	c.AwakeStop = func() error { stops.Add(1); return nil }
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.SetArmed(true) }()
	}
	<-entered
	close(release)
	waitDone(t, &wg, "concurrent arm")
	if starts.Load() != 1 || stops.Load() != 0 {
		t.Fatalf("starts=%d stops=%d, want 1/0", starts.Load(), stops.Load())
	}
	if c.Status()["awakeHeld"] != true {
		t.Fatalf("awakeHeld=%v, want true", c.Status()["awakeHeld"])
	}
	c.SetArmed(false)
	if stops.Load() != 1 || c.Status()["awakeHeld"] != false {
		t.Fatalf("after disarm stops=%d held=%v", stops.Load(), c.Status()["awakeHeld"])
	}
}

// 2. Arm/disarm overlap: disarm during paused startup must not
// leave the Mac awake.
func TestAwakeDisarmDuringStartupReleases(t *testing.T) {
	c := awakeTestCam()
	var starts, stops atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	c.AwakeStart = func() error {
		starts.Add(1)
		close(entered)
		<-release
		return nil
	}
	c.AwakeStop = func() error { stops.Add(1); return nil }
	// Deterministic intent signal: SetArmed reports each
	// recorded armed-state update; no Status polling.
	intent := make(chan bool, 4)
	c.armedChangedFn = func(on bool) { intent <- on }
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); c.SetArmed(true) }()
	<-entered // startup in progress, awakeMu held
	waitArmedIntent(t, intent, true, "initial arm")
	go func() { defer wg.Done(); c.SetArmed(false) }()
	// Disarm intent is recorded under c.mu before reconcile
	// blocks on awakeMu; wait for that signal (bounded), then
	// let startup finish. The stale arm must then release.
	waitArmedIntent(t, intent, false, "disarm during startup")
	close(release)
	waitDone(t, &wg, "arm/disarm overlap")
	if c.Status()["awakeHeld"] != false {
		t.Fatalf("stale arm left awakeHeld=true: %v", c.Status())
	}
	if starts.Load() != stops.Load() {
		t.Fatalf("unbalanced starts=%d stops=%d", starts.Load(), stops.Load())
	}
}

// 3. Concurrent disarm: shutdown exactly once.
func TestAwakeConcurrentDisarmSingleStop(t *testing.T) {
	c := awakeTestCam()
	var starts, stops atomic.Int32
	c.AwakeStart = func() error { starts.Add(1); return nil }
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	c.AwakeStop = func() error {
		stops.Add(1)
		once.Do(func() { close(entered) })
		<-release
		return nil
	}
	c.SetArmed(true)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.SetArmed(false) }()
	}
	<-entered
	close(release)
	waitDone(t, &wg, "concurrent disarm")
	if starts.Load() != 1 || stops.Load() != 1 {
		t.Fatalf("starts=%d stops=%d, want 1/1", starts.Load(), stops.Load())
	}
	if c.Status()["awakeHeld"] != false {
		t.Fatalf("awakeHeld=%v, want false", c.Status()["awakeHeld"])
	}
}

// 4. Repeated transitions stay balanced.
func TestAwakeRepeatedTransitionsBalanced(t *testing.T) {
	c := awakeTestCam()
	var starts, stops atomic.Int32
	c.AwakeStart = func() error { starts.Add(1); return nil }
	c.AwakeStop = func() error { stops.Add(1); return nil }
	for i := 0; i < 20; i++ {
		c.SetArmed(true)
		c.SetArmed(false)
	}
	if starts.Load() != 20 || stops.Load() != 20 {
		t.Fatalf("starts=%d stops=%d, want 20/20", starts.Load(), stops.Load())
	}
	if c.Status()["awakeHeld"] != false {
		t.Fatalf("awakeHeld=%v, want false", c.Status()["awakeHeld"])
	}
}

// 5. Startup failure: accurate state, subsequent arm recovers.
func TestAwakeStartupFailureRecovers(t *testing.T) {
	c := awakeTestCam()
	var fail atomic.Bool
	fail.Store(true)
	var starts atomic.Int32
	c.AwakeStart = func() error {
		starts.Add(1)
		if fail.Load() {
			return errors.New("no caffeinate")
		}
		return nil
	}
	c.AwakeStop = func() error { return nil }
	c.SetArmed(true)
	if c.Status()["awakeHeld"] != false {
		t.Fatalf("failed start claimed held: %v", c.Status())
	}
	fail.Store(false)
	c.SetArmed(true) // re-arm retries
	if c.Status()["awakeHeld"] != true || starts.Load() != 2 {
		t.Fatalf("recovery failed starts=%d status=%v", starts.Load(), c.Status())
	}
	c.SetArmed(false)
}

// 6. Shutdown failure: no false cleanup claim; retry succeeds.
func TestAwakeShutdownFailureRetries(t *testing.T) {
	c := awakeTestCam()
	var failStop atomic.Bool
	var stops atomic.Int32
	c.AwakeStart = func() error { return nil }
	c.AwakeStop = func() error {
		stops.Add(1)
		if failStop.Load() {
			return errors.New("kill failed")
		}
		return nil
	}
	c.SetArmed(true)
	failStop.Store(true)
	c.SetArmed(false)
	if c.Status()["awakeHeld"] != true {
		t.Fatalf("failed stop falsely reported released: %v", c.Status())
	}
	failStop.Store(false)
	c.SetArmed(false) // next sync retries the release
	if c.Status()["awakeHeld"] != false || stops.Load() != 2 {
		t.Fatalf("retry failed stops=%d status=%v", stops.Load(), c.Status())
	}
}

// 7. Preview alone never holds; arm does; disarm releases
// (also covered by TestAwakeHoldLifecycle; kept explicit here
// with the race seams).
func TestAwakePreviewDoesNotHold(t *testing.T) {
	c := awakeTestCam()
	var starts, stops atomic.Int32
	c.AwakeStart = func() error { starts.Add(1); return nil }
	c.AwakeStop = func() error { stops.Add(1); return nil }
	c.SetPreview(true)
	c.SetLanPreview(true)
	if starts.Load() != 0 || c.Status()["awakeHeld"] != false {
		t.Fatalf("preview held awake starts=%d", starts.Load())
	}
	c.SetArmed(true)
	if starts.Load() != 1 || c.Status()["awakeHeld"] != true {
		t.Fatalf("arm didn't hold starts=%d", starts.Load())
	}
	c.SetArmed(false) // preview still on: hold must release
	if stops.Load() != 1 || c.Status()["awakeHeld"] != false {
		t.Fatalf("disarm with preview on stops=%d held=%v",
			stops.Load(), c.Status()["awakeHeld"])
	}
	c.SetPreview(false)
	c.SetLanPreview(false)
}

// 8. Re-arm during shutdown: the re-arm must not be lost; the
// awake hold is re-acquired after the blocked stop completes.
func TestAwakeRearmDuringShutdownReacquires(t *testing.T) {
	c := awakeTestCam()
	var starts, stops atomic.Int32
	c.AwakeStart = func() error { starts.Add(1); return nil }
	stopEntered := make(chan struct{})
	releaseStop := make(chan struct{})
	var stopOnce sync.Once
	c.AwakeStop = func() error {
		stops.Add(1)
		// Block only the first shutdown deterministically.
		stopOnce.Do(func() {
			close(stopEntered)
			<-releaseStop
		})
		return nil
	}
	intent := make(chan bool, 8)
	c.armedChangedFn = func(on bool) { intent <- on }

	c.SetArmed(true)
	waitArmedIntent(t, intent, true, "initial arm")
	if starts.Load() != 1 || c.Status()["awakeHeld"] != true {
		t.Fatalf("initial arm starts=%d held=%v, want 1/true",
			starts.Load(), c.Status()["awakeHeld"])
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); c.SetArmed(false) }()
	<-stopEntered // shutdown in progress, awakeMu held
	waitArmedIntent(t, intent, false, "disarm")
	// Re-arm while shutdown is blocked: intent is recorded,
	// reconcile blocks on awakeMu behind the stop.
	go func() { defer wg.Done(); c.SetArmed(true) }()
	waitArmedIntent(t, intent, true, "re-arm during shutdown")
	close(releaseStop)
	waitDone(t, &wg, "disarm/re-arm overlap")

	if c.Status()["armed"] != true || c.Status()["awakeHeld"] != true {
		t.Fatalf("re-arm lost: %v", c.Status())
	}
	if starts.Load() != 2 || stops.Load() != 1 {
		t.Fatalf("starts=%d stops=%d, want 2/1", starts.Load(), stops.Load())
	}
	c.SetArmed(false)
	waitArmedIntent(t, intent, false, "final disarm")
	if starts.Load() != 2 || stops.Load() != 2 {
		t.Fatalf("unbalanced starts=%d stops=%d, want 2/2",
			starts.Load(), stops.Load())
	}
	if c.Status()["awakeHeld"] != false {
		t.Fatalf("awakeHeld=%v, want false", c.Status()["awakeHeld"])
	}
}
