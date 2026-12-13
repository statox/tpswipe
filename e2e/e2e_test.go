// Package e2e runs the built tpswipe binary against a fake libinput that
// replays recorded `libinput debug-events` output.
package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tpswipe-e2e")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "tpswipe")
	if out, err := exec.Command("go", "build", "-o", binary, "../cmd/tpswipe").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build failed: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

const fakeLibinput = `#!/bin/sh
cat "$TPSWIPE_FIXTURE"
if [ -n "$TPSWIPE_HOLD" ]; then echo $$ > "$TPSWIPE_HOLD"; exec sleep 30; fi
`

type env struct {
	dir     string
	config  string
	outFile string
	fixture string
}

// setup writes a fake libinput, a device file and a config whose actions
// append the gesture name to outFile. Extra JSON fields override defaults.
func setup(t *testing.T, fixture string, configJSON string) env {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o755))
	must(t, os.WriteFile(filepath.Join(bin, "libinput"), []byte(fakeLibinput), 0o755))
	device := filepath.Join(dir, "event4")
	must(t, os.WriteFile(device, nil, 0o644))
	e := env{dir: dir, outFile: filepath.Join(dir, "out"), config: filepath.Join(dir, "config.json")}
	abs, err := filepath.Abs(filepath.Join("..", "testdata", fixture))
	must(t, err)
	e.fixture = abs

	if configJSON == "" {
		var actions []string
		for _, f := range []string{"3", "4"} {
			for _, d := range []string{"n", "e", "s", "w"} {
				name := "swipe" + f + "_" + d
				actions = append(actions, fmt.Sprintf(`%q:"echo %s >> %s"`, name, name, e.outFile))
			}
		}
		configJSON = fmt.Sprintf(`{"device":%q,"actions":{%s}}`, device, strings.Join(actions, ","))
	}
	must(t, os.WriteFile(e.config, []byte(configJSON), 0o644))
	return e
}

func (e env) command(ctx context.Context, extraEnv []string, args ...string) (*exec.Cmd, *bytes.Buffer) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = append(os.Environ(),
		"PATH="+filepath.Join(e.dir, "bin")+":"+os.Getenv("PATH"),
		"TPSWIPE_FIXTURE="+e.fixture)
	cmd.Env = append(cmd.Env, extraEnv...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	return cmd, &stderr
}

// run runs tpswipe to completion and returns its exit code and stderr.
func (e env) run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd, stderr := e.command(ctx, nil, args...)
	err := cmd.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("run %v: %v", args, err)
	}
	return cmd.ProcessState.ExitCode(), stderr.String()
}

func (e env) actionsRun() []string {
	data, err := os.ReadFile(e.outFile)
	if err != nil {
		return nil
	}
	return strings.Fields(string(data))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestServeHostCapture(t *testing.T) {
	e := setup(t, "host-capture.txt", "")
	code, stderr := e.run(t, "serve", "--config", e.config)
	if code != 1 {
		t.Errorf("exit = %d, want 1 (stream ended)\n%s", code, stderr)
	}
	want := []string{"swipe3_n", "swipe3_e", "swipe3_s", "swipe3_w"}
	if got := e.actionsRun(); !slices.Equal(got, want) {
		t.Errorf("actions = %v, want %v\n%s", got, want, stderr)
	}
}

func TestServeFourFingerCapture(t *testing.T) {
	e := setup(t, "host-capture-4f.txt", "")
	code, stderr := e.run(t, "serve", "--config", e.config)
	if code != 1 {
		t.Errorf("exit = %d, want 1 (stream ended)\n%s", code, stderr)
	}
	want := []string{"swipe4_n", "swipe4_e", "swipe4_s", "swipe4_w"}
	if got := e.actionsRun(); !slices.Equal(got, want) {
		t.Errorf("actions = %v, want %v\n%s", got, want, stderr)
	}
}

func TestServeIgnoresNonMatches(t *testing.T) {
	for _, fixture := range []string{"short-swipe.txt", "two-finger.txt"} {
		t.Run(fixture, func(t *testing.T) {
			e := setup(t, fixture, "")
			if code, stderr := e.run(t, "serve", "--config", e.config); code != 1 {
				t.Errorf("exit = %d, want 1\n%s", code, stderr)
			}
			if got := e.actionsRun(); len(got) != 0 {
				t.Errorf("actions = %v, want none", got)
			}
		})
	}
}

func TestServeOrphanEnd(t *testing.T) {
	e := setup(t, "orphan-end.txt", "")
	e.run(t, "serve", "--config", e.config)
	if got := e.actionsRun(); !slices.Equal(got, []string{"swipe3_e"}) {
		t.Errorf("actions = %v, want [swipe3_e]", got)
	}
}

func TestCheckLibinputMissing(t *testing.T) {
	e := setup(t, "host-capture.txt", "")
	cfg := fmt.Sprintf(`{"device":%q,"libinput_path":"/nonexistent/libinput","actions":{"swipe3_n":"true"}}`,
		filepath.Join(e.dir, "event4"))
	must(t, os.WriteFile(e.config, []byte(cfg), 0o644))
	if code, stderr := e.run(t, "check", "--config", e.config); code != 1 {
		t.Errorf("exit = %d, want 1\n%s", code, stderr)
	}
}

func TestInvalidConfig(t *testing.T) {
	e := setup(t, "host-capture.txt", `{"device":"rel"}`)
	if code, stderr := e.run(t, "serve", "--config", e.config); code != 2 {
		t.Errorf("exit = %d, want 2\n%s", code, stderr)
	}
}

func TestServeSIGTERM(t *testing.T) {
	e := setup(t, "host-capture.txt", "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd, stderr := e.command(ctx, []string{"TPSWIPE_HOLD=" + filepath.Join(e.dir, "libinput.pid")}, "serve", "--config", e.config)
	must(t, cmd.Start())

	deadline := time.Now().Add(5 * time.Second)
	for len(e.actionsRun()) < 4 {
		if time.Now().After(deadline) {
			t.Fatalf("actions = %v after 5s\n%s", e.actionsRun(), stderr)
		}
		time.Sleep(20 * time.Millisecond)
	}
	must(t, cmd.Process.Signal(syscall.SIGTERM))

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("exit: %v, want 0\n%s", err, stderr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tpswipe did not exit within 5s of SIGTERM")
	}
}

// systemd's default KillMode=control-group sends SIGTERM to every process in
// the unit, in no particular order. libinput dying first must still be a
// clean exit.
func TestServeSIGTERMLibinputFirst(t *testing.T) {
	e := setup(t, "host-capture.txt", "")
	pidFile := filepath.Join(e.dir, "libinput.pid")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd, stderr := e.command(ctx, []string{"TPSWIPE_HOLD=" + pidFile}, "serve", "--config", e.config)
	must(t, cmd.Start())
	for len(e.actionsRun()) < 4 {
		time.Sleep(10 * time.Millisecond)
	}
	data, err := os.ReadFile(pidFile)
	must(t, err)
	var pid int
	_, err = fmt.Sscan(string(data), &pid)
	must(t, err)

	must(t, syscall.Kill(pid, syscall.SIGTERM))
	time.Sleep(20 * time.Millisecond)
	must(t, cmd.Process.Signal(syscall.SIGTERM))
	if err := cmd.Wait(); err != nil {
		t.Fatalf("exit: %v, want 0\n%s", err, stderr)
	}
}
