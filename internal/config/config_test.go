package config

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"
)

const fullExample = `{
  "device": "/dev/input/event4",
  "libinput_path": "libinput",
  "min_distance": 50,
  "action_timeout": "5s",
  "actions": {
    "swipe3_n": "i3-msg workspace prev",
    "swipe3_e": "i3-msg workspace next",
    "swipe3_s": "~/bin/my-script.sh down",
    "swipe3_w": "i3-msg workspace prev"
  }
}`

func TestParseValidFull(t *testing.T) {
	got, err := Parse(strings.NewReader(fullExample))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Device:        "/dev/input/event4",
		LibinputPath:  "libinput",
		MinDistance:   50,
		ActionTimeout: 5 * time.Second,
		Actions: map[string]string{
			"swipe3_n": "i3-msg workspace prev",
			"swipe3_e": "i3-msg workspace next",
			"swipe3_s": "~/bin/my-script.sh down",
			"swipe3_w": "i3-msg workspace prev",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseDefaults(t *testing.T) {
	got, err := Parse(strings.NewReader(`{"device":"/dev/input/event4","actions":{"swipe3_n":"true"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.LibinputPath != "libinput" || got.MinDistance != 50 || got.ActionTimeout != 5*time.Second {
		t.Errorf("defaults not applied: %+v", got)
	}
}

func TestParseInvalid(t *testing.T) {
	const actions = `"actions":{"swipe3_n":"true"}`
	tests := []struct {
		name, json, want string
	}{
		{"unknown field", `{"device":"/d","foo":1,` + actions + `}`, "foo"},
		{"missing device", `{` + actions + `}`, "device is required"},
		{"relative device", `{"device":"dev/input/event4",` + actions + `}`, "device must be an absolute path"},
		{"zero distance", `{"device":"/d","min_distance":0,` + actions + `}`, "min_distance must be > 0"},
		{"bad timeout", `{"device":"/d","action_timeout":"abc",` + actions + `}`, "action_timeout"},
		{"zero timeout", `{"device":"/d","action_timeout":"0s",` + actions + `}`, "action_timeout must be > 0"},
		{"no actions", `{"device":"/d"}`, "at least one action"},
		{"unknown action", `{"device":"/d","actions":{"swipe5_n":"true"}}`, `unknown action "swipe5_n"`},
		{"valid keys listed", `{"device":"/d","actions":{"swipe5_n":"true"}}`, "swipe4_w"},
		{"empty action", `{"device":"/d","actions":{"swipe3_n":"  "}}`, `action "swipe3_n" is empty`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.json))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestParseFourFingerActions(t *testing.T) {
	var actions []string
	for _, f := range []string{"3", "4"} {
		for _, d := range []string{"n", "e", "s", "w"} {
			actions = append(actions, `"swipe`+f+`_`+d+`":"true"`)
		}
	}
	cfg, err := Parse(strings.NewReader(`{"device":"/d","actions":{` + strings.Join(actions, ",") + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Actions) != 8 {
		t.Errorf("actions = %d, want 8", len(cfg.Actions))
	}
}

func TestParseOnlyFourFingerActions(t *testing.T) {
	if _, err := Parse(strings.NewReader(`{"device":"/d","actions":{"swipe4_n":"true"}}`)); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestParseReportsAllProblems(t *testing.T) {
	_, err := Parse(strings.NewReader(`{"min_distance":-1,"actions":{}}`))
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	if len(verr.Problems) != 3 {
		t.Errorf("problems = %q, want 3", verr.Problems)
	}
}

func TestDefaultPath(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if p, err := DefaultPath(env(map[string]string{"XDG_CONFIG_HOME": "/x", "HOME": "/h"})); err != nil || p != "/x/tpswipe/config.json" {
		t.Errorf("XDG: got %q, %v", p, err)
	}
	if p, err := DefaultPath(env(map[string]string{"HOME": "/h"})); err != nil || p != "/h/.config/tpswipe/config.json" {
		t.Errorf("HOME: got %q, %v", p, err)
	}
	if _, err := DefaultPath(env(nil)); err == nil {
		t.Error("expected error with neither variable set")
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load("/nonexistent/config.json")
	if err == nil || !strings.Contains(err.Error(), "/nonexistent/config.json") || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v", err)
	}
}
