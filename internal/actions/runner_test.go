package actions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShellRunnerOutputAndError(t *testing.T) {
	out, err := ShellRunner{}.Run(context.Background(), "echo hi")
	if err != nil || string(out) != "hi\n" {
		t.Errorf("echo: out=%q err=%v", out, err)
	}
	if _, err := (ShellRunner{}).Run(context.Background(), "exit 3"); err == nil {
		t.Error("exit 3: expected error")
	}
}

func TestShellRunnerTimeoutKillsGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := ShellRunner{}.Run(ctx, "sleep 30 & sleep 30; wait")
	if err == nil {
		t.Error("expected error on timeout")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v, want < 2s", d)
	}
}

func TestShellRunnerBackgroundChildDoesNotBlock(t *testing.T) {
	start := time.Now()
	out, err := ShellRunner{}.Run(context.Background(), "sleep 5 & echo started")
	if err != nil || !strings.Contains(string(out), "started") {
		t.Errorf("out=%q err=%v", out, err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("took %v, want < 1.5s", d)
	}
}

func TestShellRunnerBackgroundChildSurvivesWrites(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "alive")
	cmd := "(sleep 0.8; echo warning >&2; echo out; sleep 0.2; touch " + marker + ") &"
	if _, err := (ShellRunner{}).Run(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("backgrounded child died after writing output")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
