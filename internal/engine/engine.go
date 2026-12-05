package engine

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"flowlab/internal/domain"
	"flowlab/internal/graph"
	"flowlab/internal/nodes"
)

type Observer func(domain.NodeExecution)

type Gate func(context.Context) error

func Run(ctx context.Context, plan graph.Plan, input json.RawMessage, parallel int, observe Observer) string {
	return RunControlled(ctx, plan, input, parallel, observe, nil)
}

func RunControlled(ctx context.Context, plan graph.Plan, input json.RawMessage, parallel int, observe Observer, gate Gate) string {
	parallel = max(1, min(4, parallel))
	if gate != nil {
		parallel = 1
	}
	done := make(chan domain.NodeExecution, parallel)
	results := make(map[string]domain.NodeExecution, len(plan.Nodes))
	started := make(map[string]bool, len(plan.Nodes))
	ready := make(map[string]time.Time, len(plan.Nodes))
	active := 0
	failed := false
	dataBytes := 0
	for len(results) < len(plan.Nodes) {
		for _, id := range plan.Order {
			if started[id] {
				continue
			}
			allDone := true
			available := make([]json.RawMessage, 0)
			blocked := false
			size := 2
			for _, edge := range plan.Incoming[id] {
				parent, exists := results[edge.Source]
				allDone = allDone && exists
				switch parent.State {
				case "failed", "cancelled", "expired":
					blocked = true
				case "completed":
					if parent.Port == edge.Port {
						if plan.Nodes[id].Type == "join" {
							size += len(parent.Output) + 1
						}
						if size <= domain.MaxPayload {
							available = append(available, parent.Output)
						}
					}
				}
			}
			if ctx.Err() == nil && !allDone {
				continue
			}
			execution := domain.NodeExecution{Node: id}
			node := plan.Nodes[id]
			switch {
			case ctx.Err() != nil:
				execution.State = contextState(ctx.Err())
			case blocked || (id != plan.Trigger && len(available) == 0 && size <= domain.MaxPayload):
				execution.State = "skipped"
			case size > domain.MaxPayload:
				execution.State = "failed"
				execution.Error = "Entradas agregadas excedem 256 KiB"
				failed = true
			}
			if execution.State != "" {
				started[id] = true
				results[id] = execution
				observe(execution)
				continue
			}
			if _, exists := ready[id]; !exists {
				ready[id] = time.Now()
				execution.State = "ready"
				observe(execution)
			}
			if active == parallel {
				continue
			}
			if gate != nil {
				if err := gate(ctx); err != nil {
					return contextState(err)
				}
			}
			started[id] = true
			active++
			execution.Input = input
			switch {
			case node.Type == "join":
				execution.Input, _ = json.Marshal(available)
			case id != plan.Trigger:
				execution.Input = available[0]
			}
			execution.State = "running"
			execution.Started = time.Now()
			execution.QueueDelay = execution.Started.Sub(ready[id])
			observe(execution)
			go func(node domain.Node, execution domain.NodeExecution) {
				config, _ := nodes.Parse(node)
				nodeCtx := ctx
				if config.TimeoutMS > 0 {
					var cancel context.CancelFunc
					nodeCtx, cancel = context.WithTimeout(ctx, time.Duration(config.TimeoutMS)*time.Millisecond)
					defer cancel()
				}
				output, port, log, err := nodes.Execute(nodeCtx, node, execution.Input)
				if nodeCtx.Err() != nil {
					err = nodeCtx.Err()
				}
				execution.Duration = time.Since(execution.Started)
				execution.State = "completed"
				if err != nil {
					execution.State = contextState(err)
					execution.Error = err.Error()
				} else {
					if len(output) > domain.MaxPayload {
						execution.State = "failed"
						execution.Error = "Saída excede 256 KiB"
					} else {
						execution.Output, execution.Port, execution.Log = output, port, log
					}
				}
				done <- execution
			}(node, execution)
		}
		if active > 0 {
			execution := <-done
			active--
			dataBytes += len(execution.Input) + len(execution.Output)
			if dataBytes > domain.MaxRunData {
				dataBytes -= len(execution.Input) + len(execution.Output)
				execution.Input, execution.Output = nil, nil
				execution.State = "failed"
				execution.Error = "Orçamento de dados da execução excedido (8 MiB)"
			}
			results[execution.Node] = execution
			observe(execution)
			failed = failed || execution.State == "failed" || execution.State == "expired"
		}
	}
	if err := ctx.Err(); err != nil {
		return contextState(err)
	}
	if failed {
		return "failed"
	}
	return "completed"
}

func contextState(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "expired"
	default:
		return "failed"
	}
}
