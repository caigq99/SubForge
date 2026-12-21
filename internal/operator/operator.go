package operator

import (
	"encoding/json"

	"github.com/caigq99/SubForge/internal/node"
)

// Operator is the common contract used by the future pipeline executor.
type Operator interface {
	Type() string
	Version() int
	Apply(nodes []node.Node, params json.RawMessage) ([]node.Node, error)
}
