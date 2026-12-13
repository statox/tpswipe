// Package service is the long-running `serve` endpoint used under systemd.
package service

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"tpswipe/internal/actions"
	"tpswipe/internal/config"
	"tpswipe/internal/controller"
	"tpswipe/internal/input"
	"tpswipe/internal/matcher"
)

// Deps lets tests replace the real input check, source and runner.
// Nil fields use the real implementations.
type Deps struct {
	Check  func(libinputPath, device string) error
	Source controller.Source
	Runner actions.Runner
}

// Serve runs until SIGINT/SIGTERM or ctx cancellation (returns nil), or until
// the libinput stream ends (returns an error wrapping input.ErrStreamEnded).
// Either way it waits up to 2×ActionTimeout for queued actions first.
func Serve(ctx context.Context, cfg config.Config, log *slog.Logger, deps Deps) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps = withDefaults(deps, cfg, log)
	if err := deps.Check(cfg.LibinputPath, cfg.Device); err != nil {
		return fmt.Errorf("input unavailable: %w", err)
	}
	log.Info("tpswipe started", "device", cfg.Device, "actions", len(cfg.Actions), "min_distance", cfg.MinDistance)

	d := actions.NewDispatcher(cfg.Actions, cfg.ActionTimeout, deps.Runner, log)
	err := controller.Run(ctx, deps.Source, matcher.New(cfg.MinDistance), d, log)
	if !d.Close(2 * cfg.ActionTimeout) {
		log.Warn("shutdown: killed actions that did not finish in time")
	}
	return err
}

func withDefaults(deps Deps, cfg config.Config, log *slog.Logger) Deps {
	if deps.Check == nil {
		deps.Check = input.CheckAvailability
	}
	if deps.Source == nil {
		deps.Source = input.Command{LibinputPath: cfg.LibinputPath, Device: cfg.Device, Log: log}
	}
	if deps.Runner == nil {
		deps.Runner = actions.ShellRunner{}
	}
	return deps
}
