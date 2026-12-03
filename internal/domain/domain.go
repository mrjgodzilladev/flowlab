package domain

import (
	"encoding/json"
	"time"
)

const MaxPayload = 256 << 10

type Workflow struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Schema      int       `json:"schema"`
	Revision    int       `json:"revision"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
	Nodes       []Node    `json:"nodes"`
	Edges       []Edge    `json:"edges"`
}

type WorkflowVersion struct {
	Workflow
}

type Node struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	Config json.RawMessage `json:"config"`
	X      float64         `json:"x"`
	Y      float64         `json:"y"`
}

type Port struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type Edge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Port   string `json:"port"`
}

type Run struct {
	ID      string          `json:"id"`
	Version WorkflowVersion `json:"version"`
	State   string          `json:"state"`
	Created time.Time       `json:"created"`
}

type NodeExecution struct {
	Node       string          `json:"node"`
	State      string          `json:"state"`
	Input      json.RawMessage `json:"input,omitempty"`
	Output     json.RawMessage `json:"output,omitempty"`
	Port       string          `json:"port,omitempty"`
	Error      string          `json:"error,omitempty"`
	Log        string          `json:"log,omitempty"`
	Started    time.Time       `json:"started"`
	QueueDelay time.Duration   `json:"queueDelay"`
	Duration   time.Duration   `json:"duration"`
}

type ExecutionEvent struct {
	Sequence int64     `json:"sequence"`
	Run      string    `json:"run"`
	Node     string    `json:"node,omitempty"`
	State    string    `json:"state"`
	Time     time.Time `json:"time"`
}
