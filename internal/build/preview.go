package build

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/caigq99/SubForge/internal/expand"
	"github.com/caigq99/SubForge/internal/node"
	"github.com/caigq99/SubForge/internal/operator"
	"github.com/caigq99/SubForge/internal/renderer"
	"github.com/caigq99/SubForge/internal/storage"
)

// PreviewOutput describes a producer that successfully rendered in memory.
// Content is deliberately not retained: producer output contains credentials.
type PreviewOutput struct {
	Target      renderer.Target `json:"target"`
	ContentType string          `json:"contentType"`
	NodeCount   int             `json:"nodeCount"`
}

// Preview is the non-persistent result of expanding and running a collection.
type Preview struct {
	Nodes   []node.Node           `json:"nodes"`
	Sources []expand.SourceReport `json:"sources"`
	Outputs []PreviewOutput       `json:"outputs"`
}

// Preview expands and runs a collection without publishing snapshots or
// recording failures. operatorsOverride replaces only config.operators when it
// is non-nil; the caller must provide a JSON array already bounded by the API.
func (s *Service) Preview(ctx context.Context, collectionID int64, operatorsOverride json.RawMessage) (Preview, error) {
	if s == nil || s.db == nil || s.expander == nil {
		return Preview{}, errors.New("preview service unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	result, err := s.expander.Expand(ctx, collectionID)
	if err != nil {
		return Preview{}, err
	}
	collection, err := storage.GetCollection(ctx, s.db, collectionID)
	if err != nil {
		return Preview{}, err
	}
	config := collection.Config
	if operatorsOverride != nil {
		config, err = json.Marshal(struct {
			Operators json.RawMessage `json:"operators"`
		}{Operators: operatorsOverride})
		if err != nil {
			return Preview{}, err
		}
	}
	nodes, err := operator.Run(result.Nodes, config)
	if err != nil {
		return Preview{}, err
	}
	outputs, err := renderer.RenderAll(nodes)
	if err != nil {
		return Preview{}, err
	}
	previewOutputs := make([]PreviewOutput, 0, len(outputs))
	for _, output := range outputs {
		previewOutputs = append(previewOutputs, PreviewOutput{
			Target: output.Target, ContentType: output.ContentType, NodeCount: output.NodeCount,
		})
	}
	return Preview{Nodes: nodes, Sources: result.Sources, Outputs: previewOutputs}, nil
}
