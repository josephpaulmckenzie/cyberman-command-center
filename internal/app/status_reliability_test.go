package app

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cyberman-command-center/internal/apiclient"
)

// Independent sources run concurrently: three tasks that each
// block until all have started can only finish if parallel.
func TestCollectStatusConcurrent(t *testing.T) {
	var started atomic.Int32
	release := make(chan struct{})
	task := func(ctx context.Context) apiclient.Section {
		if started.Add(1) == 3 {
			close(release)
		}
		select {
		case <-release:
			return apiclient.Section{Connected: true}
		case <-ctx.Done():
			return apiclient.Section{Connected: false, Reason: "cancelled"}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := collectStatusSections(ctx, map[string]statusTask{
		"phone": task, "mac": task, "server": task,
	}, 4)
	for name, sec := range out {
		if !sec.Connected {
			t.Fatalf("%s not connected (serial collection?): %+v", name, sec)
		}
	}
}

// One hung source must not block partial results past the deadline.
func TestCollectStatusDeadlinePartial(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	out := collectStatusSections(ctx, map[string]statusTask{
		"fast": func(ctx context.Context) apiclient.Section {
			return apiclient.Section{Connected: true, Data: map[string]any{"ok": true}}
		},
		"hung": func(ctx context.Context) apiclient.Section {
			<-ctx.Done()
			return apiclient.Section{Connected: false, Reason: "cancelled"}
		},
	}, 4)
	if !out["fast"].Connected {
		t.Fatalf("fast source lost: %+v", out["fast"])
	}
	if out["hung"].Connected || out["hung"].Reason == "" {
		t.Fatalf("hung source should be partial timeout: %+v", out["hung"])
	}
}

// Cancellation propagates to in-flight sources.
func TestCollectStatusCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	sawCancel := make(chan struct{})
	done := make(chan map[string]apiclient.Section, 1)
	go func() {
		done <- collectStatusSections(ctx, map[string]statusTask{
			"x": func(ctx context.Context) apiclient.Section {
				close(started)
				<-ctx.Done()
				close(sawCancel)
				return apiclient.Section{Connected: false, Reason: "cancelled"}
			},
		}, 2)
	}()
	// Wait until the task is actually running before cancelling:
	// cancelling first lets collection observe the cancelled
	// context before the task starts, so sawCancel never closes
	// even though cancellation handling is correct.
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("status task never started")
	}
	cancel()
	select {
	case <-sawCancel:
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not reach status task")
	}
	out := <-done
	if out["x"].Connected {
		t.Fatalf("cancelled source connected: %+v", out["x"])
	}
}

// Concurrency is bounded: never more than maxConcurrent at once.
func TestCollectStatusBounded(t *testing.T) {
	var inFlight, peak atomic.Int32
	task := func(ctx context.Context) apiclient.Section {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		inFlight.Add(-1)
		return apiclient.Section{Connected: true}
	}
	tasks := map[string]statusTask{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		tasks[name] = task
	}
	collectStatusSections(context.Background(), tasks, 2)
	if peak.Load() > 2 {
		t.Fatalf("peak concurrency %d exceeds bound 2", peak.Load())
	}
}

// Frontend refresh guard is present in the rendered dashboard.
func TestRefreshGuardWiring(t *testing.T) {
	html := renderUI()
	for _, want := range []string{
		"refreshInFlight", "refreshQueued", "refreshSeq",
		"if(seq!==refreshSeq)return",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("dashboard missing refresh guard piece %q", want)
		}
	}
}
