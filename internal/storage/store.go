package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"flowlab/internal/domain"
	_ "modernc.org/sqlite"
)

var Conflict = errors.New("revisão desatualizada")

type Store struct{ *sql.DB }

func Open(path string) (Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return Store{}, err
	}
	db.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			_ = db.Close()
		}
	}()
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;`); err != nil {
		return Store{}, err
	}
	tx, err := db.Begin()
	if err != nil {
		return Store{}, err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return Store{}, err
	}
	if version > 1 {
		return Store{}, errors.New("versão do banco não suportada")
	}
	if version == 0 {
		_, err = tx.Exec(`
			CREATE TABLE workflows(id TEXT PRIMARY KEY, revision INTEGER NOT NULL, body BLOB NOT NULL);
			CREATE TABLE runs(id TEXT PRIMARY KEY, workflow TEXT NOT NULL, state TEXT NOT NULL, snapshot BLOB NOT NULL, created TEXT NOT NULL);
			CREATE INDEX runs_workflow ON runs(workflow, created DESC);
			CREATE TABLE events(seq INTEGER PRIMARY KEY AUTOINCREMENT, run TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE, node TEXT NOT NULL, state TEXT NOT NULL, at TEXT NOT NULL);
			CREATE INDEX events_run ON events(run, seq);
			CREATE TABLE results(run TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE, node TEXT NOT NULL, body BLOB NOT NULL, PRIMARY KEY(run,node));
			PRAGMA user_version=1;
		`)
		if err != nil {
			return Store{}, err
		}
	}
	if _, err = tx.Exec("INSERT INTO events(run,node,state,at) SELECT id,'','interrupted',? FROM runs WHERE state IN ('pending','running')", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return Store{}, err
	}
	if _, err = tx.Exec("UPDATE runs SET state='interrupted' WHERE state IN ('pending','running')"); err != nil {
		return Store{}, err
	}
	if err = tx.Commit(); err != nil {
		return Store{}, err
	}
	ok = true
	return Store{db}, nil
}

func (s Store) Save(workflow *domain.Workflow) error {
	previous := workflow.Revision
	now := time.Now().UTC()
	workflow.Updated = now
	if previous == 0 {
		workflow.Created = now
	}
	workflow.Revision++
	body, err := json.Marshal(workflow)
	if err != nil {
		return err
	}
	if previous == 0 {
		_, err = s.Exec("INSERT INTO workflows VALUES(?,?,?)", workflow.ID, workflow.Revision, body)
		return err
	}
	result, err := s.Exec("UPDATE workflows SET revision=?,body=? WHERE id=? AND revision=?", workflow.Revision, body, workflow.ID, previous)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return Conflict
	}
	return err
}

func (s Store) Workflow(id string) (workflow domain.Workflow, err error) {
	var body []byte
	err = s.QueryRow("SELECT body FROM workflows WHERE id=?", id).Scan(&body)
	if err == nil {
		err = json.Unmarshal(body, &workflow)
	}
	return
}

func readJSONRows[T any](rows *sql.Rows) ([]T, error) {
	defer rows.Close()
	result := make([]T, 0)
	for rows.Next() {
		var body []byte
		var item T
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(body, &item); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s Store) Workflows() ([]domain.Workflow, error) {
	rows, err := s.Query("SELECT body FROM workflows ORDER BY id LIMIT 100")
	if err != nil {
		return nil, err
	}
	return readJSONRows[domain.Workflow](rows)
}

func (s Store) AddRun(run domain.Run) error {
	body, err := json.Marshal(run.Version)
	if err != nil {
		return err
	}
	_, err = s.Exec("INSERT INTO runs VALUES(?,?,?,?,?)", run.ID, run.Version.ID, run.State, body, run.Created.UTC().Format(time.RFC3339Nano))
	return err
}

func (s Store) Event(run, state string, execution *domain.NodeExecution) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var node string
	if execution == nil {
		if _, err = tx.Exec("UPDATE runs SET state=? WHERE id=?", state, run); err != nil {
			return err
		}
	} else {
		node = execution.Node
		if state != "ready" && state != "running" {
			body, err := json.Marshal(execution)
			if err != nil {
				return err
			}
			if _, err = tx.Exec("INSERT OR REPLACE INTO results VALUES(?,?,?)", run, node, body); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("INSERT INTO events(run,node,state,at) VALUES(?,?,?,?)", run, node, state, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) Events(run string, after int64) ([]domain.ExecutionEvent, error) {
	rows, err := s.Query("SELECT seq,node,state,at FROM events WHERE run=? AND seq>? ORDER BY seq LIMIT 100", run, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.ExecutionEvent, 0)
	for rows.Next() {
		event := domain.ExecutionEvent{Run: run}
		var stamp string
		if err := rows.Scan(&event.Sequence, &event.Node, &event.State, &stamp); err != nil {
			return nil, err
		}
		event.Time, _ = time.Parse(time.RFC3339Nano, stamp)
		result = append(result, event)
	}
	return result, rows.Err()
}

func (s Store) Results(run string) ([]domain.NodeExecution, error) {
	rows, err := s.Query("SELECT body FROM results WHERE run=? ORDER BY node", run)
	if err != nil {
		return nil, err
	}
	return readJSONRows[domain.NodeExecution](rows)
}

func (s Store) Runs(workflow string) ([]domain.Run, error) {
	rows, err := s.Query("SELECT id,state,snapshot,created FROM runs WHERE workflow=? ORDER BY created DESC LIMIT 100", workflow)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Run, 0)
	for rows.Next() {
		var run domain.Run
		var snapshot []byte
		var stamp string
		if err := rows.Scan(&run.ID, &run.State, &snapshot, &stamp); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(snapshot, &run.Version); err != nil {
			return nil, err
		}
		run.Created, _ = time.Parse(time.RFC3339Nano, stamp)
		result = append(result, run)
	}
	return result, rows.Err()
}

func (s Store) Prune(keep int) error {
	_, err := s.Exec("DELETE FROM runs WHERE id IN (SELECT id FROM runs WHERE state NOT IN ('pending','running') ORDER BY created DESC LIMIT -1 OFFSET ?)", keep)
	return err
}
