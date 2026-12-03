package scheduler_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"flowlab/internal/domain"
	"flowlab/internal/graph"
	"flowlab/internal/scheduler"
	"flowlab/internal/storage"
)

func TestQueueCapacityAndShutdown(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	limits := scheduler.DefaultLimits()
	limits.Retention = 100
	queue := scheduler.New(store, limits)
	defer queue.Close()
	w := domain.Workflow{ID: "workflow", Name: "test", Schema: 1, Nodes: []domain.Node{
		{ID: "manual", Type: "manual"},
		{ID: "wait", Type: "wait", Config: json.RawMessage(`{"milliseconds":30000}`)},
	}, Edges: []domain.Edge{{Source: "manual", Port: "out", Target: "wait"}}}
	plan, issues := graph.Compile(w)
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	submit := func(i int) error {
		return queue.Submit(domain.Run{ID: fmt.Sprint(i), Version: domain.WorkflowVersion{Workflow: w}, State: "pending", Created: time.Now()}, plan, json.RawMessage("{}"))
	}
	if err := submit(0); err != nil {
		t.Fatal(err)
	}
	if err := submit(1); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(3 * time.Second)
	for {
		var running int
		if err := store.QueryRow("SELECT COUNT(*) FROM runs WHERE state='running'").Scan(&running); err != nil {
			t.Fatal(err)
		}
		if running == 2 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("workers did not start")
		}
		time.Sleep(time.Millisecond)
	}
	for i := 2; i < 22; i++ {
		if err := submit(i); err != nil {
			t.Fatal(err)
		}
	}
	if err := submit(22); !errors.Is(err, scheduler.Full) {
		t.Fatalf("wanted full queue, got %v", err)
	}
	queue.Close()
	runs, err := store.Runs(w.ID)
	if err != nil || len(runs) != 22 {
		t.Fatalf("runs=%d, err=%v", len(runs), err)
	}
	for _, run := range runs {
		if run.State != "cancelled" {
			t.Fatalf("run %s has state %s", run.ID, run.State)
		}
	}
}
