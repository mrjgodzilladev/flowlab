package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"flowlab/internal/domain"
	"flowlab/internal/engine"
	"flowlab/internal/graph"
	"flowlab/internal/storage"
)

var Full = errors.New("fila de execução cheia")

type job struct {
	run     domain.Run
	plan    graph.Plan
	input   json.RawMessage
	context context.Context
}

type Limits struct {
	Workers   int
	Parallel  int
	Capacity  int
	Seconds   int
	Retention int
}

func DefaultLimits() Limits {
	return Limits{Workers: 2, Parallel: 4, Capacity: 20, Seconds: 60, Retention: 25}
}

type Scheduler struct {
	store   storage.Store
	queue   chan job
	mu      sync.Mutex
	cancel  map[string]context.CancelFunc
	closed  bool
	workers sync.WaitGroup
	limits  Limits
}

func New(store storage.Store, limits Limits) *Scheduler {
	limits.Workers = max(1, min(2, limits.Workers))
	limits.Parallel = max(1, min(4, limits.Parallel))
	limits.Capacity = max(1, min(20, limits.Capacity))
	limits.Seconds = max(1, min(60, limits.Seconds))
	limits.Retention = max(1, min(100, limits.Retention))
	s := &Scheduler{store: store, queue: make(chan job, limits.Capacity), cancel: map[string]context.CancelFunc{}, limits: limits}
	for range limits.Workers {
		s.workers.Go(s.work)
	}
	return s
}

func (s *Scheduler) Submit(run domain.Run, plan graph.Plan, input json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || len(s.queue) == cap(s.queue) {
		return Full
	}
	if err := s.store.AddRun(run); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel[run.ID] = cancel
	s.queue <- job{run: run, plan: plan, input: input, context: ctx}
	return nil
}

func (s *Scheduler) Cancel(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cancel, exists := s.cancel[id]
	if exists {
		cancel()
	}
	return exists
}

func (s *Scheduler) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
		for _, cancel := range s.cancel {
			cancel()
		}
	}
	s.mu.Unlock()
	s.workers.Wait()
}

func (s *Scheduler) work() {
	for job := range s.queue {
		s.execute(job)
		s.mu.Lock()
		s.cancel[job.run.ID]()
		delete(s.cancel, job.run.ID)
		s.mu.Unlock()
	}
}

func (s *Scheduler) execute(job job) {
	ctx, cancel := context.WithTimeout(job.context, time.Duration(s.limits.Seconds)*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		s.record(job.run.ID, "cancelled", nil)
		return
	}
	if !s.record(job.run.ID, "running", nil) {
		return
	}
	persistenceFailed := false
	state := engine.Run(ctx, job.plan, job.input, s.limits.Parallel, func(execution domain.NodeExecution) {
		if !s.record(job.run.ID, execution.State, &execution) {
			persistenceFailed = true
			cancel()
		}
	})
	if persistenceFailed {
		state = "failed"
	}
	s.record(job.run.ID, state, nil)
	if err := s.store.Prune(s.limits.Retention); err != nil {
		log.Print("Falha ao aplicar a retenção de execuções")
	}
}

func (s *Scheduler) record(id, state string, execution *domain.NodeExecution) bool {
	if err := s.store.Event(id, state, execution); err != nil {
		log.Print("Falha ao persistir estado da execução")
		return false
	}
	return true
}
