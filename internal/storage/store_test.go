package storage_test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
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

func TestV1MigrationAndWebhookRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE workflows(id TEXT PRIMARY KEY, revision INTEGER NOT NULL, body BLOB NOT NULL);
		CREATE TABLE runs(id TEXT PRIMARY KEY, workflow TEXT NOT NULL, state TEXT NOT NULL, snapshot BLOB NOT NULL, created TEXT NOT NULL);
		CREATE TABLE events(seq INTEGER PRIMARY KEY AUTOINCREMENT, run TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE, node TEXT NOT NULL, state TEXT NOT NULL, at TEXT NOT NULL);
		CREATE TABLE results(run TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE, node TEXT NOT NULL, body BLOB NOT NULL, PRIMARY KEY(run,node));
		INSERT INTO workflows VALUES('one',2,'{"id":"one","name":"current","schema":1,"revision":2}');
		INSERT INTO runs VALUES('run','one','completed','{"id":"one","name":"old","schema":1,"revision":1}','2026-12-01T00:00:00Z');
		PRAGMA user_version=1;
	`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	revisions, err := store.Revisions("one")
	if err != nil || len(revisions) != 2 || revisions[1].Name != "old" {
		t.Fatalf("revisions=%+v, err=%v", revisions, err)
	}
	if err := store.Event("run", "cancelled", nil); !errors.Is(err, storage.Conflict) {
		t.Fatalf("terminal run was not protected: %v", err)
	}
	digest := sha256.Sum256([]byte("test-webhook"))
	if err := store.EnableWebhook(revisions[0], digest); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	version, actual, err := store.Webhook("one")
	if err != nil || version.Revision != 2 || !bytes.Equal(actual, digest[:]) {
		t.Fatalf("webhook revision=%d, err=%v", version.Revision, err)
	}
	version.Archived = true
	if err := store.Save(&version.Workflow); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Webhook("one"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("archive left an enabled webhook: %v", err)
	}
}

func TestRetentionPreservesActiveRunsAndNewestTerminal(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "retention.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i, id := range []string{"old", "new", "active"} {
		run := domain.Run{ID: id, State: "pending", Created: time.Unix(int64(i+1), 0)}
		if err := store.AddRun(run); err != nil {
			t.Fatal(err)
		}
		if id != "active" {
			if err := store.Event(id, "cancelled", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	release := store.PinEvents("old")
	if err := store.Prune(1); err != nil {
		t.Fatal(err)
	}
	pinned, err := store.Events("old", 0)
	if err != nil || len(pinned) != 1 {
		t.Fatalf("pinned terminal event lost: %+v, %v", pinned, err)
	}
	release()
	if err := store.Prune(1); err != nil {
		t.Fatal(err)
	}
	runs, err := store.Runs("")
	if err != nil || len(runs) != 2 || runs[0].ID != "active" || runs[1].ID != "new" {
		t.Fatalf("unexpected retention: %+v, %v", runs, err)
	}
	events, err := store.Events("old", 0)
	if err != nil || len(events) != 0 {
		t.Fatalf("expired events: %+v, %v", events, err)
	}
}
