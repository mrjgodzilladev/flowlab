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
	debug   *debugSession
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
	active  map[string]control
	closed  bool
	running int
	workers sync.WaitGroup
	limits  Limits
}

func New(store storage.Store, limits Limits) *Scheduler {
	limits.Workers = max(1, min(2, limits.Workers))
	limits.Parallel = max(1, min(4, limits.Parallel))
	limits.Capacity = max(1, min(20, limits.Capacity))
	limits.Seconds = max(1, min(60, limits.Seconds))
	limits.Retention = max(1, min(100, limits.Retention))
	s := &Scheduler{store: store, queue: make(chan job, limits.Capacity), active: map[string]control{}, limits: limits}
	for range limits.Workers {
		s.workers.Go(s.work)
	}
	return s
}

type control struct {
	cancel context.CancelFunc
	debug  *debugSession
}

func (s *Scheduler) Submit(run domain.Run, plan graph.Plan, input json.RawMessage) error {
	return s.submit(run, plan, input, nil)
}

func (s *Scheduler) SubmitDebug(run domain.Run, plan graph.Plan, input json.RawMessage) error {
	return s.submit(run, plan, input, newDebugSession())
}

func (s *Scheduler) submit(run domain.Run, plan graph.Plan, input json.RawMessage, debug *debugSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || len(s.queue) == cap(s.queue) {
		return Full
	}
	if debug != nil {
		for _, current := range s.active {
			if current.debug != nil {
				return Full
			}
		}
	}
	if err := s.store.AddRun(run); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.active[run.ID] = control{cancel: cancel, debug: debug}
	s.queue <- job{run: run, plan: plan, input: input, context: ctx, debug: debug}
	return nil
}

func (s *Scheduler) Cancel(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, exists := s.active[id]
	if exists {
		current.cancel()
	}
	return exists
}

func (s *Scheduler) Debug(id, command string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.active[id]
	return current.debug != nil && current.debug.command(command)
}

func (s *Scheduler) Counts() (running, queued int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running, len(s.active) - s.running
}

func (s *Scheduler) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
		for _, current := range s.active {
			current.cancel()
		}
	}
	s.mu.Unlock()
	s.workers.Wait()
}

func (s *Scheduler) work() {
	for job := range s.queue {
		s.mu.Lock()
		s.running++
		s.mu.Unlock()
		state := s.execute(job)
		s.mu.Lock()
		if job.context.Err() != nil {
			state = "cancelled"
		}
		s.record(job.run.ID, state, nil)
		s.active[job.run.ID].cancel()
		delete(s.active, job.run.ID)
		s.running--
		s.mu.Unlock()
		if err := s.store.Prune(s.limits.Retention); err != nil {
			log.Print("Falha ao aplicar a retenção de execuções")
		}
	}
}

func (s *Scheduler) execute(job job) string {
	ctx, cancel := context.WithTimeout(job.context, time.Duration(s.limits.Seconds)*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return "cancelled"
	}
	if !s.record(job.run.ID, "running", nil) {
		return "failed"
	}
	persistenceFailed := false
	var gate engine.Gate
	if job.debug != nil {
		gate = func(ctx context.Context) error {
			return job.debug.await(ctx, func(state string) bool { return s.record(job.run.ID, state, nil) })
		}
	}
	state := engine.RunControlled(ctx, job.plan, job.input, s.limits.Parallel, func(execution domain.NodeExecution) {
		if !s.record(job.run.ID, execution.State, &execution) {
			persistenceFailed = true
			cancel()
		}
	}, gate)
	if persistenceFailed {
		return "failed"
	}
	return state
}

func (s *Scheduler) record(id, state string, execution *domain.NodeExecution) bool {
	if err := s.store.Event(id, state, execution); err != nil {
		log.Print("Falha ao persistir estado da execução")
		return false
	}
	return true
}
