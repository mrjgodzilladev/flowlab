package graph

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"flowlab/internal/domain"
	"flowlab/internal/nodes"
)

var identifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type Issue struct {
	Node    string `json:"node,omitempty"`
	Message string `json:"message"`
	Warning bool   `json:"warning"`
}

type Plan struct {
	Order    []string
	Nodes    map[string]domain.Node
	Incoming map[string][]domain.Edge
	Outgoing map[string][]domain.Edge
	Trigger  string
}

func Compile(workflow domain.Workflow) (Plan, []Issue) {
	var issues []Issue
	add := func(node, message string) { issues = append(issues, Issue{Node: node, Message: message}) }
	p := Plan{Nodes: map[string]domain.Node{}, Incoming: map[string][]domain.Edge{}, Outgoing: map[string][]domain.Edge{}}
	if len(workflow.Nodes) > domain.MaxNodes || len(workflow.Edges) > domain.MaxEdges {
		add("", fmt.Sprintf("Limite de %d blocos e %d conexões", domain.MaxNodes, domain.MaxEdges))
		return p, issues
	}
	if workflow.Schema != 1 || strings.TrimSpace(workflow.Name) == "" || len(workflow.Name) > 160 || len(workflow.Description) > 4096 {
		add("", "Nome, descrição ou versão do esquema inválidos")
	}
	for _, node := range workflow.Nodes {
		if _, exists := p.Nodes[node.ID]; exists || !identifier.MatchString(node.ID) {
			add(node.ID, "Identificador inválido ou duplicado")
			continue
		}
		p.Nodes[node.ID] = node
		if _, err := nodes.Parse(node); err != nil {
			add(node.ID, err.Error())
		}
		if node.Type == "manual" || node.Type == "webhook" {
			if p.Trigger != "" {
				add(node.ID, "Apenas um gatilho é permitido")
			}
			p.Trigger = node.ID
		}
	}
	if p.Trigger == "" {
		add("", "Adicione um gatilho")
	}
	seen := map[domain.Edge]bool{}
	for _, edge := range workflow.Edges {
		source, sourceOK := p.Nodes[edge.Source]
		target, targetOK := p.Nodes[edge.Target]
		if !sourceOK || !targetOK {
			add(edge.Target, "Conexão referencia um bloco inexistente")
			continue
		}
		validPort := edge.Port == "out"
		if source.Type == "condition" {
			validPort = edge.Port == "true" || edge.Port == "false"
		}
		if !validPort || source.Type == "result" || target.Type == "manual" || target.Type == "webhook" {
			add(edge.Target, "Portas incompatíveis")
			continue
		}
		if seen[edge] {
			add(edge.Target, "Conexão duplicada")
			continue
		}
		seen[edge] = true
		p.Incoming[edge.Target] = append(p.Incoming[edge.Target], edge)
		p.Outgoing[edge.Source] = append(p.Outgoing[edge.Source], edge)
	}
	degree := map[string]int{}
	var ready []string
	for id, node := range p.Nodes {
		degree[id] = len(p.Incoming[id])
		if degree[id] == 0 {
			ready = append(ready, id)
		}
		if degree[id] > 1 && node.Type != "join" {
			add(id, "Use uma junção para conectar múltiplas entradas")
		}
	}
	sort.Strings(ready)
	reachable := map[string]bool{p.Trigger: true}
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		p.Order = append(p.Order, id)
		for _, edge := range p.Outgoing[id] {
			reachable[edge.Target] = reachable[edge.Target] || reachable[id]
			degree[edge.Target]--
			if degree[edge.Target] == 0 {
				ready = append(ready, edge.Target)
			}
		}
	}
	if len(p.Order) != len(p.Nodes) {
		for id, remaining := range degree {
			if remaining > 0 {
				add(id, "Ciclo ou dependência de um ciclo")
			}
		}
	}
	for _, id := range p.Order {
		if !reachable[id] {
			issues = append(issues, Issue{Node: id, Message: "Bloco inalcançável", Warning: true})
		}
	}
	return p, issues
}

func HasErrors(issues []Issue) bool {
	for _, issue := range issues {
		if !issue.Warning {
			return true
		}
	}
	return false
}
