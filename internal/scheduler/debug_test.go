package scheduler

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestDebugPauseStepContinueAndExpiry(t *testing.T) {
	d := newDebugSession()
	d.idle = 500 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	calls := make(chan string, 4)
	record := func(state string) bool {
		calls <- state
		return true
	}
	var got []string
	for _, command := range []string{"step", "continue"} {
		done := make(chan error, 1)
		go func() { done <- d.await(ctx, record) }()
		select {
		case state := <-calls:
			got = append(got, state)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if !d.command(command) {
			t.Fatalf("rejected %s", command)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, <-calls)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if err := d.await(ctx, record); err != nil {
		t.Fatal(err)
	}
	if want := []string{"paused", "running", "paused", "running"}; !reflect.DeepEqual(got, want) || len(calls) != 0 {
		t.Fatalf("states=%v, want %v", got, want)
	}
	d.command("pause")
	d.idle = 10 * time.Millisecond
	if err := d.await(ctx, record); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want idle expiration, got %v", err)
	}
}
