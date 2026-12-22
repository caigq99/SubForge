package renderer

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
)

type Target string

const (
	TargetClash  Target = "clash"
	TargetV2rayN Target = "v2rayn"
)

func (t Target) Valid() bool {
	return t == TargetClash || t == TargetV2rayN
}

func ParseTarget(s string) (Target, error) {
	target := Target(s)
	if !target.Valid() {
		return "", fmt.Errorf("unknown render target %q", s)
	}
	return target, nil
}

type Output struct {
	Target      Target
	ContentType string
	Body        []byte
	NodeCount   int
}

// RenderError identifies a producer failure without replacing its underlying error.
type RenderError struct {
	Target Target
	Index  int
	Err    error
}

func (e *RenderError) Error() string {
	if e.Index >= 0 {
		return fmt.Sprintf("%s render failed at node %d: %v", e.Target, e.Index, e.Err)
	}
	return fmt.Sprintf("%s render failed: %v", e.Target, e.Err)
}

func (e *RenderError) Unwrap() error { return e.Err }

// Render sets ContentType as the response contract for the future subscription output API.
func Render(target Target, nodes []node.Node) (Output, error) {
	var body []byte
	var contentType string
	var err error
	switch target {
	case TargetClash:
		contentType = "text/yaml; charset=utf-8"
		body, err = RenderClash(nodes)
	case TargetV2rayN:
		contentType = "text/plain; charset=utf-8"
		body, err = RenderV2rayN(nodes)
	default:
		return Output{}, fmt.Errorf("unknown render target %q", target)
	}
	if err != nil {
		return Output{}, &RenderError{Target: target, Index: producerErrorIndex(err), Err: err}
	}
	return Output{Target: target, ContentType: contentType, Body: body, NodeCount: len(nodes)}, nil
}

// RenderAll renders both formats from the same input snapshot. It is atomic: on
// either producer's failure it returns no partial outputs. Output order is fixed.
func RenderAll(nodes []node.Node) ([]Output, error) {
	outputs := make([]Output, 0, 2)
	for _, target := range []Target{TargetClash, TargetV2rayN} {
		output, err := Render(target, nodes)
		if err != nil {
			return nil, err
		}
		outputs = append(outputs, output)
	}
	return outputs, nil
}

func producerErrorIndex(err error) int {
	const prefix = "node "
	message := err.Error()
	if !strings.HasPrefix(message, prefix) {
		return -1
	}
	rest := strings.TrimPrefix(message, prefix)
	number, _, ok := strings.Cut(rest, ":")
	if !ok {
		return -1
	}
	index, parseErr := strconv.Atoi(number)
	if parseErr != nil || index < 0 {
		return -1
	}
	return index
}
