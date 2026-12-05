package storage

import (
	"context"

	"flowlab/internal/domain"
)

const eventPageSize = 100

type EventSnapshot struct {
	Sequence int64                   `json:"sequence"`
	State    string                  `json:"state"`
	Gap      bool                    `json:"gap"`
	Nodes    []domain.ExecutionEvent `json:"nodes"`
}

type EventPage struct {
	Events   []domain.ExecutionEvent
	Snapshot *EventSnapshot
	More     bool
	Done     bool
}

// EventPage reads the watermark, run state and events from one SQLite snapshot.
// The transaction ends before the caller writes to a socket.
func (s Store) EventPage(ctx context.Context, run string, after int64) (EventPage, error) {
	var page EventPage
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var state string
	var latest int64
	var cursorExists bool
	err = tx.QueryRowContext(ctx, `
		SELECT state,
			COALESCE((SELECT MAX(seq) FROM events WHERE run=runs.id), 0),
			EXISTS(SELECT 1 FROM events WHERE run=runs.id AND seq=?)
		FROM runs WHERE id=?`, after, run).Scan(&state, &latest, &cursorExists)
	if err != nil {
		return page, err
	}
	active := domain.Active(state)
	gap := after > 0 && !cursorExists
	if gap || (!active && after == latest) {
		rows, err := tx.QueryContext(ctx, `
			SELECT seq,node,state,at FROM events WHERE seq IN (
				SELECT MAX(seq) FROM events WHERE run=? AND node<>'' GROUP BY node
			) ORDER BY seq`, run)
		if err != nil {
			return page, err
		}
		nodes, err := scanEvents(rows, run)
		if err != nil {
			return page, err
		}
		page.Snapshot = &EventSnapshot{Sequence: latest, State: state, Gap: gap, Nodes: nodes}
		page.Done = !active
		return page, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT seq,node,state,at FROM events WHERE run=? AND seq>? ORDER BY seq LIMIT ?`, run, after, eventPageSize)
	if err != nil {
		return page, err
	}
	page.Events, err = scanEvents(rows, run)
	if err != nil {
		return page, err
	}
	if len(page.Events) != 0 {
		page.More = page.Events[len(page.Events)-1].Sequence < latest
	}
	page.Done = !active && !page.More
	return page, nil
}
