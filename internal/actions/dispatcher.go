package actions

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// QueueSize is how many matched gestures can wait for the worker.
const QueueSize = 8

// Dispatcher queues matched gestures and runs their actions one at a time,
// in order, on a single worker goroutine.
type Dispatcher struct {
	actions map[string]string
	timeout time.Duration
	runner  Runner
	log     *slog.Logger

	queue  chan string
	done   chan struct{}
	base   context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	closed bool
}

// NewDispatcher starts the worker. Call Close to stop it.
func NewDispatcher(actions map[string]string, timeout time.Duration, r Runner, log *slog.Logger) *Dispatcher {
	base, cancel := context.WithCancel(context.Background())
	d := &Dispatcher{
		actions: actions,
		timeout: timeout,
		runner:  r,
		log:     log,
		queue:   make(chan string, QueueSize),
		done:    make(chan struct{}),
		base:    base,
		cancel:  cancel,
	}
	go d.work()
	return d
}

// Dispatch queues the action bound to the gesture name. It never blocks:
// unbound gestures are ignored and a full queue drops the gesture.
func (d *Dispatcher) Dispatch(name string) {
	if _, ok := d.actions[name]; !ok {
		d.log.Debug("no action bound", "gesture", name)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	select {
	case d.queue <- name:
	default:
		d.log.Warn("action queue full, dropping", "gesture", name)
	}
}

// Close stops accepting gestures and waits up to wait for queued and running
// actions. If they do not finish in time it kills them and returns false.
func (d *Dispatcher) Close(wait time.Duration) bool {
	d.mu.Lock()
	if !d.closed {
		d.closed = true
		close(d.queue)
	}
	d.mu.Unlock()

	select {
	case <-d.done:
		d.cancel()
		return true
	case <-time.After(wait):
		d.cancel()
		<-d.done
		return false
	}
}

func (d *Dispatcher) work() {
	defer close(d.done)
	for name := range d.queue {
		d.run(name)
	}
}

func (d *Dispatcher) run(name string) {
	command := d.actions[name]
	ctx, cancel := context.WithTimeout(d.base, d.timeout)
	defer cancel()
	d.log.Info("running action", "gesture", name, "command", command)
	out, err := d.runner.Run(ctx, command)
	if len(out) > 0 {
		d.log.Debug("action output", "gesture", name, "output", string(out))
	}
	if err != nil {
		d.log.Warn("action failed", "gesture", name, "error", err,
			"timed_out", errors.Is(ctx.Err(), context.DeadlineExceeded))
	}
}
