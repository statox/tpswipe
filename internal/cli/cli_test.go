package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

// validConfig returns a config JSON whose device and libinput exist.
func validConfig(t *testing.T, libinputPath string) string {
	dir := t.TempDir()
	device := writeFile(t, filepath.Join(dir, "event4"), "", 0o644)
	if libinputPath == "" {
		libinputPath = writeFile(t, filepath.Join(dir, "libinput"), "#!/bin/sh\n", 0o755)
	}
	return `{"device":"` + device + `","libinput_path":"` + libinputPath + `","actions":{"swipe3_n":"true"}}`
}

func TestRunVersion(t *testing.T) {
	code, out, _ := run("version")
	if code != 0 || out != "tpswipe dev\n" {
		t.Errorf("code=%d out=%q", code, out)
	}
}

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"bogus"}} {
		code, _, errOut := run(args...)
		if code != 2 || !strings.Contains(errOut, "usage") {
			t.Errorf("%v: code=%d stderr=%q", args, code, errOut)
		}
	}
}

func TestRunCheckInvalidConfig(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "c.json"), `{}`, 0o644)
	code, _, errOut := run("check", "--config", path)
	if code != 2 || !strings.Contains(errOut, "device is required") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestRunCheckMissingConfig(t *testing.T) {
	if code, _, _ := run("check", "--config", "/nonexistent.json"); code != 2 {
		t.Errorf("code=%d, want 2", code)
	}
}

func TestRunCheckDefaultPath(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	writeFile(t, filepath.Join(xdg, "tpswipe", "config.json"), validConfig(t, ""), 0o644)
	code, out, errOut := run("check")
	if code != 0 || !strings.HasPrefix(out, "ok:") {
		t.Errorf("code=%d out=%q stderr=%q", code, out, errOut)
	}
}

func TestRunCheckUnavailable(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "c.json"), validConfig(t, "/nonexistent/libinput"), 0o644)
	code, _, errOut := run("check", "--config", path)
	if code != 1 || !strings.Contains(errOut, "/nonexistent/libinput") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestRunLiveNoDisplay(t *testing.T) {
	t.Setenv("DISPLAY", "")
	path := writeFile(t, filepath.Join(t.TempDir(), "c.json"), validConfig(t, ""), 0o644)
	code, _, stderr := run("live", "--config", path)
	if code != 2 || !strings.Contains(stderr, "DISPLAY is not set") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestRunLiveInvalidConfig(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "c.json"), `{}`, 0o644)
	if code, _, _ := run("live", "--config", path); code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestRunUsageMentionsLive(t *testing.T) {
	_, _, stderr := run()
	if !strings.Contains(stderr, "live") {
		t.Fatalf("stderr=%q", stderr)
	}
}
