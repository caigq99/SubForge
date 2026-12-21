package operator

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
)

// MaxPipelineOperators bounds the number of transformations in one config.
const MaxPipelineOperators = 32

// Registration is deliberately closed: adding a type/version requires code and
// tests. In particular, there is no script or expression execution fallback.
var pipelineOperators = map[string]map[int]Operator{
	"filter": {1: Filter{}},
	"rename": {1: Rename{}},
	"dedupe": {1: Dedupe{}},
	"sort":   {1: Sort{}},
}

type pipelineStep struct {
	operator Operator
	params   json.RawMessage
}

// PipelineError identifies a failed Apply without echoing its parameters.
// Unwrap preserves the original error, including its FieldError coordinates.
// Type is always a registered type, never an untrusted config string.
type PipelineError struct {
	Index int
	Type  string
	cause error
}

func (e *PipelineError) Error() string {
	return fmt.Sprintf("operators[%d] (%s): operator failed", e.Index, e.Type)
}

func (e *PipelineError) Unwrap() error { return e.cause }

// Run checks the entire config structure and registry before applying steps in
// array order. Parameter semantics are checked by each Apply. Failure returns
// nil, never a partial result. Even a pass-through returns deep-copied nodes.
func Run(nodes []node.Node, configJSON json.RawMessage) ([]node.Node, error) {
	steps, err := decodePipeline(configJSON)
	if err != nil {
		return nil, err
	}
	result := make([]node.Node, len(nodes))
	for i, n := range nodes {
		result[i] = cloneNode(n)
	}
	for i, step := range steps {
		result, err = step.operator.Apply(result, step.params)
		if err != nil {
			return nil, &PipelineError{Index: i, Type: step.operator.Type(), cause: err}
		}
	}
	return result, nil
}

// Validate checks structure, registration and parameter semantics without
// touching nodes or storage. All registered operators decode parameters before
// handling empty input, so independent empty-input Apply calls validate them.
// Node-dependent failures (for example an empty generated name) require Run.
func Validate(configJSON json.RawMessage) error {
	steps, err := decodePipeline(configJSON)
	if err != nil {
		return err
	}
	for i, step := range steps {
		if _, err := step.operator.Apply(nil, step.params); err != nil {
			return &PipelineError{Index: i, Type: step.operator.Type(), cause: err}
		}
	}
	return nil
}

func decodePipeline(data json.RawMessage) ([]pipelineStep, error) {
	object, err := decodeObject(data, "config")
	if err != nil {
		return nil, err
	}
	for key := range object {
		if key != "operators" {
			return nil, fieldError("config."+key, "unknown field")
		}
	}
	raw, ok := object["operators"]
	if !ok {
		return nil, nil
	}
	items, err := decodeArray(raw, "operators")
	if err != nil {
		return nil, err
	}
	if len(items) > MaxPipelineOperators {
		return nil, fieldError("operators", fmt.Sprintf("must contain at most %d operators", MaxPipelineOperators))
	}
	steps := make([]pipelineStep, 0, len(items))
	for i, item := range items {
		step, err := decodePipelineStep(item, i)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func decodePipelineStep(data json.RawMessage, index int) (pipelineStep, error) {
	path := fmt.Sprintf("operators[%d]", index)
	object, err := decodeObject(data, path)
	if err != nil {
		return pipelineStep{}, err
	}
	for key := range object {
		if key != "type" && key != "version" && key != "params" {
			return pipelineStep{}, fieldError(path+"."+key, "unknown field")
		}
	}
	typ, err := requiredString(object, "type", path)
	if err != nil {
		return pipelineStep{}, err
	}
	versions, ok := pipelineOperators[typ]
	if !ok {
		types := make([]string, 0, len(pipelineOperators))
		for name := range pipelineOperators {
			types = append(types, name)
		}
		sort.Strings(types)
		return pipelineStep{}, fieldError(path+".type", "unsupported type; supported types: "+strings.Join(types, ", "))
	}
	var version int
	if raw, ok := object["version"]; !ok || json.Unmarshal(raw, &version) != nil || version <= 0 {
		return pipelineStep{}, fieldError(path+".version", "must be a positive integer")
	}
	op, ok := versions[version]
	if !ok {
		supported := make([]int, 0, len(versions))
		for v := range versions {
			supported = append(supported, v)
		}
		sort.Ints(supported)
		return pipelineStep{}, fieldError(path+".version", fmt.Sprintf("unsupported version for %s; supported versions: %v", typ, supported))
	}
	params, ok := object["params"]
	if !ok {
		params = json.RawMessage(`{}`)
	}
	if _, err := decodeObject(params, path+".params"); err != nil {
		return pipelineStep{}, err
	}
	return pipelineStep{operator: op, params: params}, nil
}
