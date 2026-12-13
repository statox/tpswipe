package input

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeExec writes an executable shell script and returns its path.
func writeExec(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func tempDevice(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "event4")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckAvailabilityOK(t *testing.T) {
	libinput := writeExec(t, t.TempDir(), "libinput", "exit 0")
	if err := CheckAvailability(libinput, tempDevice(t)); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCheckAvailabilityReportsAll(t *testing.T) {
	err := CheckAvailability("/nonexistent/libinput", "/nonexistent/event4")
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"/nonexistent/libinput", "/nonexistent/event4"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestCheckAvailabilityUnreadableDevice(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read any file")
	}
	device := tempDevice(t)
	if err := os.Chmod(device, 0o000); err != nil {
		t.Fatal(err)
	}
	libinput := writeExec(t, t.TempDir(), "libinput", "exit 0")
	err := CheckAvailability(libinput, device)
	if err == nil || !strings.Contains(err.Error(), "permission denied") || !strings.Contains(err.Error(), "uaccess") {
		t.Errorf("err = %v, want permission denied + uaccess hint", err)
	}
}
