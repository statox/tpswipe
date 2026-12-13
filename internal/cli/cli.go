// Package cli is the tpswipe command-line entrypoint.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"tpswipe/internal/config"
	"tpswipe/internal/display"
	"tpswipe/internal/display/x11"
	"tpswipe/internal/input"
	"tpswipe/internal/live"
	"tpswipe/internal/service"
)

// Version is set at build time with -ldflags "-X tpswipe/internal/cli.Version=...".
var Version = "dev"

const usage = `usage: tpswipe <command> [flags]

commands:
  serve   [--config PATH] [-v]   run the daemon in the foreground
  check   [--config PATH] [-v]   validate config and input availability
  live    [--config PATH] [-v]   show touches and matches in a window
  version                        print the version
`

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// Run executes the command in args and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "version":
		fmt.Fprintf(stdout, "tpswipe %s\n", Version)
		return exitOK
	case "serve", "check", "live":
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s", args[0], usage)
		return exitUsage
	}

	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "config file (default $XDG_CONFIG_HOME/tpswipe/config.json)")
	verbose := fs.Bool("v", false, "verbose (debug) logging")
	if err := fs.Parse(args[1:]); err != nil {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}

	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	if args[0] == "check" {
		return check(cfg, stdout, stderr)
	}
	log := newLogger(stderr, *verbose)
	if args[0] == "live" {
		return runLive(cfg, log, stderr)
	}
	return serve(cfg, log)
}

func runLive(cfg config.Config, log *slog.Logger, stderr io.Writer) int {
	disp := os.Getenv("DISPLAY")
	if disp == "" {
		fmt.Fprintln(stderr, "DISPLAY is not set")
		return exitUsage
	}
	xauth := os.Getenv("XAUTHORITY")
	if xauth == "" {
		xauth = filepath.Join(os.Getenv("HOME"), ".Xauthority")
	}
	deps := live.Deps{Display: func() (display.Display, error) { return x11.Open(disp, xauth, "tpswipe") }}
	if err := live.Run(context.Background(), cfg, log, deps); err != nil {
		log.Error("tpswipe live failed", "error", err)
		return exitFailure
	}
	return exitOK
}

func loadConfig(path string) (config.Config, error) {
	if path == "" {
		var err error
		if path, err = config.DefaultPath(os.Getenv); err != nil {
			return config.Config{}, err
		}
	}
	return config.Load(path)
}

func check(cfg config.Config, stdout, stderr io.Writer) int {
	if err := input.CheckAvailability(cfg.LibinputPath, cfg.Device); err != nil {
		fmt.Fprintf(stderr, "input check failed:\n%v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "ok: device=%s libinput=%s actions=%d\n", cfg.Device, cfg.LibinputPath, len(cfg.Actions))
	return exitOK
}

func serve(cfg config.Config, log *slog.Logger) int {
	err := service.Serve(context.Background(), cfg, log, service.Deps{})
	if err == nil {
		log.Info("tpswipe stopped")
		return exitOK
	}
	log.Error("tpswipe failed", "error", err)
	return exitFailure
}

func newLogger(w io.Writer, verbose bool) *slog.Logger {
	level := slog.LevelInfo
	if verbose {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}
