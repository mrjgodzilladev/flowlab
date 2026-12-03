package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
	"strings"
	"time"

	"flowlab/internal/domain"
)

var Types = []string{"manual", "webhook", "constant", "transform", "condition", "filter", "validate", "join", "wait", "http", "log", "result"}

func Decode(raw json.RawMessage) (any, error) {
	if len(raw) > domain.MaxPayload {
		return nil, errors.New("JSON excede 256 KiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, errors.New("JSON inválido")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("JSON deve conter um único valor")
	}
	count := 0
	var check func(any, int) bool
	check = func(value any, depth int) bool {
		count++
		if depth > 32 || count > 10000 {
			return false
		}
		switch value := value.(type) {
		case map[string]any:
			for _, item := range value {
				if !check(item, depth+1) {
					return false
				}
			}
		case []any:
			for _, item := range value {
				if !check(item, depth+1) {
					return false
				}
			}
		}
		return true
	}
	if !check(value, 0) {
		return nil, errors.New("JSON excede os limites de profundidade ou elementos")
	}
	return value, nil
}

type Predicate struct {
	Path  string          `json:"path"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

type Config struct {
	Value        json.RawMessage   `json:"value"`
	Fields       map[string]string `json:"fields"`
	Required     map[string]string `json:"required"`
	Predicate    Predicate         `json:"predicate"`
	Milliseconds int               `json:"milliseconds"`
	Message      string            `json:"message"`
	TimeoutMS    int               `json:"timeoutMs"`
}

func Parse(node domain.Node) (Config, error) {
	var config Config
	if !slices.Contains(Types, node.Type) {
		return config, errors.New("tipo de bloco desconhecido")
	}
	if len(node.Config) > 0 {
		if len(node.Config) > 32768 || len(bytes.TrimSpace(node.Config)) == 0 || bytes.TrimSpace(node.Config)[0] != '{' {
			return config, errors.New("configuração deve ser um objeto JSON de até 32 KiB")
		}
		decoder := json.NewDecoder(bytes.NewReader(node.Config))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&config) != nil || decoder.Decode(new(any)) != io.EOF {
			return config, errors.New("configuração inválida")
		}
	}
	if config.TimeoutMS < 0 || config.TimeoutMS > 60000 || config.Milliseconds < 0 || config.Milliseconds > 30000 || len(config.Message) > 512 {
		return config, errors.New("configuração excede os limites")
	}
	switch node.Type {
	case "constant", "http":
		if _, err := Decode(config.Value); err != nil {
			return config, err
		}
	case "condition", "filter":
		switch config.Predicate.Op {
		case "exists":
		case "eq", "ne", "gt", "lt":
			if _, err := Decode(config.Predicate.Value); err != nil {
				return config, err
			}
		default:
			return config, errors.New("operador inválido")
		}
	case "validate":
		for _, kind := range config.Required {
			if !slices.Contains([]string{"null", "string", "number", "boolean", "object", "array"}, kind) {
				return config, errors.New("tipo de validação inválido")
			}
		}
	}
	return config, nil
}

func lookup(value any, path string) (any, bool) {
	if path == "" {
		return value, true
	}
	for _, key := range strings.Split(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = object[key]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func project(value any, fields map[string]string) map[string]any {
	result := make(map[string]any, len(fields))
	for field, path := range fields {
		if item, found := lookup(value, path); found {
			result[field] = item
		}
	}
	return result
}

func number(value any) (*big.Rat, bool) {
	n, ok := value.(json.Number)
	if !ok || len(n) > 128 {
		return nil, false
	}
	if index := strings.IndexAny(string(n), "eE"); index >= 0 {
		var exponent int
		if _, err := fmt.Sscan(string(n[index+1:]), &exponent); err != nil || exponent > 1000 || exponent < -1000 {
			return nil, false
		}
	}
	return new(big.Rat).SetString(string(n))
}

func matches(value any, predicate Predicate, expected any) bool {
	actual, present := lookup(value, predicate.Path)
	if predicate.Op == "exists" || !present {
		return present
	}
	left, leftNumber := number(actual)
	right, rightNumber := number(expected)
	if leftNumber && rightNumber {
		comparison := left.Cmp(right)
		switch predicate.Op {
		case "eq":
			return comparison == 0
		case "ne":
			return comparison != 0
		case "lt":
			return comparison < 0
		case "gt":
			return comparison > 0
		}
	}
	if predicate.Op == "eq" || predicate.Op == "ne" {
		a, _ := json.Marshal(actual)
		b, _ := json.Marshal(expected)
		return bytes.Equal(a, b) == (predicate.Op == "eq")
	}
	return false
}

func valueType(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case json.Number:
		return "number"
	case bool:
		return "boolean"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	default:
		return ""
	}
}

func Execute(ctx context.Context, node domain.Node, input json.RawMessage) (output json.RawMessage, port, log string, err error) {
	config, err := Parse(node)
	if err != nil {
		return nil, "", "", err
	}
	value, err := Decode(input)
	if err != nil {
		return nil, "", "", err
	}
	port = "out"
	switch node.Type {
	case "constant", "http":
		return config.Value, port, "", nil
	case "transform":
		value = project(value, config.Fields)
	case "condition":
		expected, _ := Decode(config.Predicate.Value)
		port = "false"
		if matches(value, config.Predicate, expected) {
			port = "true"
		}
	case "filter":
		array, ok := value.([]any)
		if !ok {
			return nil, "", "", errors.New("filtro requer um array")
		}
		result := make([]any, 0)
		expected, _ := Decode(config.Predicate.Value)
		for _, item := range array {
			if matches(item, config.Predicate, expected) {
				if config.Fields != nil {
					item = project(item, config.Fields)
				}
				result = append(result, item)
			}
		}
		value = result
	case "validate":
		for path, kind := range config.Required {
			item, found := lookup(value, path)
			if !found || valueType(item) != kind {
				return nil, "", "", errors.New("um campo obrigatório está ausente ou tem tipo incompatível")
			}
		}
	case "wait":
		timer := time.NewTimer(time.Duration(config.Milliseconds) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, "", "", ctx.Err()
		case <-timer.C:
		}
	case "log":
		log = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 {
				return -1
			}
			return r
		}, config.Message)
	}
	output, err = json.Marshal(value)
	if err == nil {
		_, err = Decode(output)
	}
	return output, port, log, err
}
