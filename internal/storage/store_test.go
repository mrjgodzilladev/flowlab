package storage_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"flowlab/internal/domain"
	"flowlab/internal/storage"
)

func TestSnapshotRevisionAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	w := domain.Workflow{ID: "one", Name: "original", Schema: 1}
	if err = store.Save(&w); err != nil {
		t.Fatal(err)
	}
	stale := w
	run := domain.Run{ID: "run", State: "pending", Version: domain.WorkflowVersion{Workflow: w}, Created: time.Now()}
	if err = store.AddRun(run); err != nil {
		t.Fatal(err)
	}
	if err = store.Event(run.ID, "running", nil); err != nil {
		t.Fatal(err)
	}
	w.Name = "edited"
	if err = store.Save(&w); err != nil {
		t.Fatal(err)
	}
	if err = store.Save(&stale); !errors.Is(err, storage.Conflict) {
		t.Fatalf("wanted revision conflict, got %v", err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	runs, err := reopened.Runs(w.ID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%v, err=%v", runs, err)
	}
	if runs[0].State != "interrupted" || runs[0].Version.Name != "original" || runs[0].Version.Revision != 1 {
		t.Fatalf("run=%+v", runs[0])
	}
	event, err := reopened.Events(run.ID, 0)
	if err != nil || len(event) != 2 || event[1].State != "interrupted" {
		t.Fatalf("events=%v, err=%v", event, err)
	}
	after, err := reopened.Events(run.ID, event[1].Sequence)
	if err != nil || len(after) != 0 {
		t.Fatalf("replayed=%v, err=%v", after, err)
	}
}
