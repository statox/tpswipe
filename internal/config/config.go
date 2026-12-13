// Package config reads and validates the tpswipe JSON config file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Config is the validated configuration. Callers must not mutate Actions.
type Config struct {
	Device        string
	LibinputPath  string
	MinDistance   float64
	ActionTimeout time.Duration
	Actions       map[string]string
}

// ValidationError lists every problem found in a config file.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "invalid config: " + strings.Join(e.Problems, "; ")
}

const (
	defaultLibinputPath  = "libinput"
	defaultMinDistance   = 50
	defaultActionTimeout = 5 * time.Second
)

var actionKeys = []string{
	"swipe3_n", "swipe3_e", "swipe3_s", "swipe3_w",
	"swipe4_n", "swipe4_e", "swipe4_s", "swipe4_w",
}

type raw struct {
	Device        string            `json:"device"`
	LibinputPath  string            `json:"libinput_path"`
	MinDistance   *float64          `json:"min_distance"`
	ActionTimeout *string           `json:"action_timeout"`
	Actions       map[string]string `json:"actions"`
}

// Parse decodes and validates a config.
func Parse(r io.Reader) (Config, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var in raw
	if err := dec.Decode(&in); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}

	cfg := Config{
		Device:        in.Device,
		LibinputPath:  in.LibinputPath,
		MinDistance:   defaultMinDistance,
		ActionTimeout: defaultActionTimeout,
		Actions:       map[string]string{},
	}
	if cfg.LibinputPath == "" {
		cfg.LibinputPath = defaultLibinputPath
	}

	var problems []string
	switch {
	case in.Device == "":
		problems = append(problems, "device is required")
	case !filepath.IsAbs(in.Device):
		problems = append(problems, "device must be an absolute path")
	}
	if in.MinDistance != nil {
		if *in.MinDistance <= 0 {
			problems = append(problems, "min_distance must be > 0")
		}
		cfg.MinDistance = *in.MinDistance
	}
	if in.ActionTimeout != nil {
		d, err := time.ParseDuration(*in.ActionTimeout)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("action_timeout: %v", err))
		case d <= 0:
			problems = append(problems, "action_timeout must be > 0")
		}
		cfg.ActionTimeout = d
	}
	if len(in.Actions) == 0 {
		problems = append(problems, "at least one action is required")
	}
	for _, key := range sortedKeys(in.Actions) {
		cmd := in.Actions[key]
		switch {
		case !slices.Contains(actionKeys, key):
			problems = append(problems, fmt.Sprintf("unknown action %q (valid: %s)", key, strings.Join(actionKeys, ", ")))
		case strings.TrimSpace(cmd) == "":
			problems = append(problems, fmt.Sprintf("action %q is empty", key))
		default:
			cfg.Actions[key] = cmd
		}
	}

	if len(problems) > 0 {
		return Config{}, &ValidationError{Problems: problems}
	}
	return cfg, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Load reads and parses the config file at path.
func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	defer f.Close()
	cfg, err := Parse(f)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// DefaultPath returns $XDG_CONFIG_HOME/tpswipe/config.json, falling back to
// $HOME/.config/tpswipe/config.json.
func DefaultPath(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "tpswipe", "config.json"), nil
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".config", "tpswipe", "config.json"), nil
	}
	return "", errors.New("cannot find config: neither XDG_CONFIG_HOME nor HOME is set")
}
