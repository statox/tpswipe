package input

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
)

// CheckAvailability reports every reason the libinput stream cannot start:
// a missing libinput or stdbuf executable, or a missing/unreadable device.
func CheckAvailability(libinputPath, device string) error {
	var errs []error
	for _, bin := range []string{libinputPath, "stdbuf"} {
		if _, err := exec.LookPath(bin); err != nil {
			errs = append(errs, fmt.Errorf("executable %s: %w", bin, err))
		}
	}
	f, err := os.Open(device)
	switch {
	case errors.Is(err, fs.ErrPermission):
		errs = append(errs, fmt.Errorf("device: %w (is the udev uaccess rule installed?)", err))
	case err != nil:
		errs = append(errs, fmt.Errorf("device: %w", err))
	default:
		f.Close()
	}
	return errors.Join(errs...)
}
