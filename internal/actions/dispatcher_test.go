package actions

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

var bindings = map[string]string{"swipe3_n": "cmd-n", "swipe3_e": "cmd-e", "swipe3_w": "cmd-w"}

type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	block bool // block until ctx is done
}

func (f *fakeRunner) Run(ctx context.Context, command string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, command)
	f.mu.Unlock()
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, nil
}

func (f *fakeRunner) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func TestDispatchRunsInOrder(t *testing.T) {
	r := &fakeRunner{}
	d := NewDispatcher(bindings, time.Second, r, discard)
	d.Dispatch("swipe3_e")
	d.Dispatch("swipe3_w")
	d.Dispatch("swipe3_n")
	if !d.Close(time.Second) {
		t.Fatal("Close did not drain")
	}
	if got := r.Calls(); !slices.Equal(got, []string{"cmd-e", "cmd-w", "cmd-n"}) {
		t.Errorf("calls = %v", got)
	}
}

func TestDispatchUnboundIsIgnored(t *testing.T) {
	r := &fakeRunner{}
	d := NewDispatcher(bindings, time.Second, r, discard)
	d.Dispatch("swipe3_s")
	d.Close(time.Second)
	if got := r.Calls(); len(got) != 0 {
		t.Errorf("calls = %v, want none", got)
	}
}

func TestDispatchDoesNotBlockWhenFull(t *testing.T) {
	r := &fakeRunner{block: true}
	d := NewDispatcher(bindings, time.Hour, r, discard)
	d.Dispatch("swipe3_n")
	waitFor(t, func() bool { return len(r.Calls()) == 1 })

	done := make(chan struct{})
	go func() {
		for range QueueSize + 5 {
			d.Dispatch("swipe3_e")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Dispatch blocked on a full queue")
	}
	if len(r.Calls()) != 1 {
		t.Errorf("calls before Close = %d, want 1", len(r.Calls()))
	}
	if d.Close(50 * time.Millisecond) {
		t.Error("Close reported drained with a blocked action")
	}
	if n := len(r.Calls()); n > QueueSize+1 {
		t.Errorf("calls = %d, want <= %d", n, QueueSize+1)
	}
}

func TestDispatcherTimeoutCancelsAction(t *testing.T) {
	r := &fakeRunner{block: true}
	d := NewDispatcher(bindings, 50*time.Millisecond, r, discard)
	d.Dispatch("swipe3_n")
	d.Dispatch("swipe3_e")
	if !d.Close(time.Second) {
		t.Fatal("Close did not drain")
	}
	if got := r.Calls(); !slices.Equal(got, []string{"cmd-n", "cmd-e"}) {
		t.Errorf("calls = %v", got)
	}
}

func TestDispatcherCloseKillsAfterWait(t *testing.T) {
	d := NewDispatcher(map[string]string{"swipe3_n": "sleep 30"}, 10*time.Second, ShellRunner{}, discard)
	d.Dispatch("swipe3_n")
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	if d.Close(200 * time.Millisecond) {
		t.Error("Close reported drained while sleep 30 was running")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("Close took %v, want < 2s", took)
	}
}

func TestDispatchAfterCloseIsNoop(t *testing.T) {
	r := &fakeRunner{}
	d := NewDispatcher(bindings, time.Second, r, discard)
	d.Close(time.Second)
	d.Dispatch("swipe3_n") // must not panic
	if len(r.Calls()) != 0 {
		t.Error("action ran after Close")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 1s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
