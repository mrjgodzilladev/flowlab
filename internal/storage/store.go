package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"flowlab/internal/domain"
	_ "modernc.org/sqlite"
)

var Conflict = errors.New("revisão desatualizada")

type Store struct {
	*sql.DB
	streams *streamPins
}

type streamPins struct {
	mu   sync.Mutex
	runs map[string]int
}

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
	if version > 2 {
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
	if version < 2 {
		_, err = tx.Exec(`
			ALTER TABLE runs ADD COLUMN debug INTEGER NOT NULL DEFAULT 0 CHECK(debug IN (0,1));
			CREATE TABLE webhooks(
				workflow TEXT PRIMARY KEY REFERENCES workflows(id) ON DELETE CASCADE,
				digest BLOB NOT NULL CHECK(length(digest)=32),
				snapshot BLOB NOT NULL
			);
			CREATE TABLE workflow_revisions(
				workflow TEXT NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
				revision INTEGER NOT NULL,
				body BLOB NOT NULL,
				PRIMARY KEY(workflow,revision)
			);
			INSERT INTO workflow_revisions SELECT id,revision,body FROM workflows;
			INSERT OR IGNORE INTO workflow_revisions
				SELECT workflow, json_extract(snapshot,'$.revision'), snapshot
				FROM runs WHERE workflow IN (SELECT id FROM workflows)
				AND json_extract(snapshot,'$.revision') > 0 ORDER BY created DESC, id DESC;
			PRAGMA user_version=2;
		`)
		if err != nil {
			return Store{}, err
		}
	}
	if _, err = tx.Exec("INSERT INTO events(run,node,state,at) SELECT id,'','interrupted',? FROM runs WHERE state IN ('pending','running','paused')", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return Store{}, err
	}
	if _, err = tx.Exec("UPDATE runs SET state='interrupted' WHERE state IN ('pending','running','paused')"); err != nil {
		return Store{}, err
	}
	if err = tx.Commit(); err != nil {
		return Store{}, err
	}
	ok = true
	return Store{DB: db, streams: &streamPins{runs: make(map[string]int)}}, nil
}

const revisionRetention = 30

func (s Store) Save(workflow *domain.Workflow) error {
	next := *workflow
	previous := next.Revision
	now := time.Now().UTC()
	next.Updated = now
	if previous == 0 {
		next.Created = now
	}
	next.Revision++
	body, err := json.Marshal(next)
	if err != nil {
		return err
	}

	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if previous == 0 {
		_, err = tx.Exec("INSERT INTO workflows VALUES(?,?,?)", next.ID, next.Revision, body)
	} else {
		var result sql.Result
		result, err = tx.Exec("UPDATE workflows SET revision=?,body=? WHERE id=? AND revision=?", next.Revision, body, next.ID, previous)
		if err == nil {
			var count int64
			count, err = result.RowsAffected()
			if err == nil && count == 0 {
				return Conflict
			}
		}
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO workflow_revisions VALUES(?,?,?)", next.ID, next.Revision, body); err != nil {
		return err
	}
	if _, err = tx.Exec(`
		DELETE FROM workflow_revisions WHERE workflow=? AND revision IN (
			SELECT revision FROM workflow_revisions WHERE workflow=? ORDER BY revision DESC LIMIT -1 OFFSET ?
		)`, next.ID, next.ID, revisionRetention); err != nil {
		return err
	}
	if next.Archived {
		if _, err = tx.Exec("DELETE FROM webhooks WHERE workflow=?", next.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*workflow = next
	return nil
}

func (s Store) Revisions(id string) ([]domain.Workflow, error) {
	rows, err := s.Query("SELECT body FROM workflow_revisions WHERE workflow=? ORDER BY revision DESC LIMIT ?", id, revisionRetention)
	if err != nil {
		return nil, err
	}
	return readJSONRows[domain.Workflow](rows)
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
	_, err = s.Exec("INSERT INTO runs(id,workflow,state,snapshot,created,debug) VALUES(?,?,?,?,?,?)", run.ID, run.Version.ID, run.State, body, run.Created.UTC().Format(time.RFC3339Nano), run.Debug)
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
		result, err := tx.Exec(`UPDATE runs SET state=? WHERE id=? AND (
			(state='pending' AND ?='running') OR
			(state='running' AND ?='paused') OR
			(state='paused' AND ?='running') OR
			(state IN ('pending','running','paused') AND ? IN ('completed','failed','cancelled','expired','interrupted'))
		)`, state, run, state, state, state, state)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			return Conflict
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
	return scanEvents(rows, run)
}

func scanEvents(rows *sql.Rows, run string) ([]domain.ExecutionEvent, error) {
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

type HistoryFilter struct {
	State, From, To string
	Offset, Limit   int
}

func (s Store) Runs(workflow string) ([]domain.Run, error) {
	return s.History(workflow, HistoryFilter{Limit: 100})
}

func (s Store) History(workflow string, filter HistoryFilter) ([]domain.Run, error) {
	rows, err := s.Query(`
		SELECT id,state,snapshot,created,debug,
			COALESCE((SELECT MIN(at) FROM events WHERE run=runs.id AND node='' AND state='running'),''),
			COALESCE((SELECT at FROM events WHERE run=runs.id AND node='' AND state=runs.state ORDER BY seq DESC LIMIT 1),'')
		FROM runs WHERE workflow=?
		AND (?='' OR state=?) AND (?='' OR created>=?) AND (?='' OR created<?)
		ORDER BY created DESC,id DESC LIMIT ? OFFSET ?`,
		workflow, filter.State, filter.State, filter.From, filter.From, filter.To, filter.To, filter.Limit, filter.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Run, 0)
	for rows.Next() {
		var run domain.Run
		var snapshot []byte
		var stamp, started, finished string
		if err := rows.Scan(&run.ID, &run.State, &snapshot, &stamp, &run.Debug, &started, &finished); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(snapshot, &run.Version); err != nil {
			return nil, err
		}
		run.Created, _ = time.Parse(time.RFC3339Nano, stamp)
		if start, err := time.Parse(time.RFC3339Nano, started); err == nil {
			run.Started = &start
		}
		if end, err := time.Parse(time.RFC3339Nano, finished); err == nil && !domain.Active(run.State) {
			run.Finished = &end
		}
		result = append(result, run)
	}
	return result, rows.Err()
}

// PinEvents protects an open stream from automatic retention until its handler exits.
func (s Store) PinEvents(run string) func() {
	s.streams.mu.Lock()
	s.streams.runs[run]++
	s.streams.mu.Unlock()
	return func() {
		s.streams.mu.Lock()
		s.streams.runs[run]--
		if s.streams.runs[run] == 0 {
			delete(s.streams.runs, run)
		}
		s.streams.mu.Unlock()
	}
}

func (s Store) Prune(keep int) error {
	s.streams.mu.Lock()
	defer s.streams.mu.Unlock()
	query := `DELETE FROM runs WHERE id IN (
		SELECT id FROM runs WHERE state NOT IN ('pending','running','paused')
		ORDER BY created DESC,id DESC LIMIT -1 OFFSET ?
	)`
	arguments := []any{keep}
	if total := len(s.streams.runs); total != 0 {
		query += " AND id NOT IN (" + strings.Repeat("?,", total-1) + "?)"
		for run := range s.streams.runs {
			arguments = append(arguments, run)
		}
	}
	_, err := s.Exec(query, arguments...)
	return err
}
