package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"flowlab/internal/storage"
)

const (
	streamLimit        = 8
	streamLease        = 30 * time.Second
	streamPoll         = 300 * time.Millisecond
	streamWriteTimeout = 3 * time.Second
	streamHeartbeat    = 10 * time.Second
)

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, http.StatusMethodNotAllowed, "Use GET")
		return
	}
	cursor := r.Header.Get("Last-Event-ID")
	if cursor == "" {
		cursor = r.URL.Query().Get("after")
	}
	var after int64
	if cursor != "" {
		var err error
		after, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil || after < 0 {
			fail(w, http.StatusBadRequest, "Identificador de evento inválido")
			return
		}
	}

	select {
	case s.streams <- struct{}{}:
		defer func() { <-s.streams }()
	default:
		fail(w, http.StatusServiceUnavailable, "Limite de assinaturas atingido")
		return
	}

	run := r.PathValue("id")
	defer s.store.PinEvents(run)()

	ctx, cancel := context.WithTimeout(r.Context(), streamLease)
	defer cancel()
	end, _ := ctx.Deadline()
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(end); err != nil {
		fail(w, http.StatusInternalServerError, "Streaming indisponível")
		return
	}

	ticker := time.NewTicker(streamPoll)
	defer ticker.Stop()
	var lastWrite time.Time
	for ctx.Err() == nil {
		page, err := s.store.EventPage(ctx, run, after)
		if err != nil {
			if lastWrite.IsZero() && ctx.Err() == nil {
				result(w, nil, err)
			}
			return
		}
		if lastWrite.IsZero() || len(page.Events) != 0 || page.Snapshot != nil || time.Since(lastWrite) >= streamHeartbeat {
			if lastWrite.IsZero() {
				w.Header().Set("Content-Type", "text/event-stream")
			}
			if err := rc.SetWriteDeadline(minTime(end, time.Now().Add(streamWriteTimeout))); err != nil {
				return
			}
			if err := writeEventPage(w, page); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
			// Keep idle time outside the write deadline. The next batch sets a fresh one.
			if err := rc.SetWriteDeadline(time.Time{}); err != nil {
				return
			}
			lastWrite = time.Now()
		}
		if page.Done {
			return
		}
		if len(page.Events) != 0 {
			after = page.Events[len(page.Events)-1].Sequence
		}
		if page.Snapshot != nil {
			after = page.Snapshot.Sequence
		}
		if page.More {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func writeEventPage(w http.ResponseWriter, page storage.EventPage) error {
	if snapshot := page.Snapshot; snapshot != nil {
		body, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "id: %d\nevent: snapshot\ndata: %s\n\n", snapshot.Sequence, body)
		return err
	}
	for _, event := range page.Events {
		body, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", event.Sequence, body); err != nil {
			return err
		}
	}
	if len(page.Events) == 0 {
		_, err := fmt.Fprint(w, ": heartbeat\n\n")
		return err
	}
	return nil
}
