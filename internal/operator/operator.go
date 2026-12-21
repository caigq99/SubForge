package operator

import (
	"encoding/json"
	"fmt"

	"github.com/caigq99/SubForge/internal/node"
)

// Operator is the common contract used by the pipeline executor.
type Operator interface {
	Type() string
	Version() int
	Apply(nodes []node.Node, params json.RawMessage) ([]node.Node, error)
}

// FieldError locates an operator/config validation error. Its message preserves
// the existing Apply error contract and may contain parameter details. Callers
// exposing errors to clients should use the pipeline's sanitized outer error.
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Message) }
