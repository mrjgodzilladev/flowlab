package scheduler

import (
	"context"
	"errors"
	"sync"
	"time"
)

const debugIdleLimit = 20 * time.Second

type debugSession struct {
	mu      sync.Mutex
	pause   bool
	waiting bool
	wake    chan struct{}
	idle    time.Duration
}

func newDebugSession() *debugSession {
	return &debugSession{pause: true, wake: make(chan struct{}, 1), idle: debugIdleLimit}
}

func (d *debugSession) command(command string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch command {
	case "pause":
		d.pause = true
	case "step", "continue":
		if !d.waiting {
			return false
		}
		d.waiting = false
		d.pause = command == "step"
		d.wake <- struct{}{}
	default:
		return false
	}
	return true
}

func (d *debugSession) await(ctx context.Context, record func(string) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	if !d.pause {
		d.mu.Unlock()
		return nil
	}
	// Publish the paused state before accepting a step or continue command.
	if !record("paused") {
		d.mu.Unlock()
		return errors.New("falha ao persistir pausa")
	}
	d.waiting = true
	d.mu.Unlock()

	timer := time.NewTimer(d.idle)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return context.DeadlineExceeded
	case <-d.wake:
		if err := ctx.Err(); err != nil {
			return err
		}
		if !record("running") {
			return errors.New("falha ao persistir retomada")
		}
		return nil
	}
}
