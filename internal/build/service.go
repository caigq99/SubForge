// Package build assembles and atomically publishes collection snapshots.
package build

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/caigq99/SubForge/internal/expand"
	"github.com/caigq99/SubForge/internal/operator"
	"github.com/caigq99/SubForge/internal/renderer"
	"github.com/caigq99/SubForge/internal/storage"
)

// Service builds snapshots from the current persisted collection state.
type Service struct {
	db       *sql.DB
	expander *expand.Expander
	mu       sync.Mutex
}

func New(db *sql.DB) *Service {
	return &Service{db: db, expander: expand.New(expand.Options{Store: expand.NewSQLStore(db)})}
}

// Build serializes builds and publishes both producers in one transaction.
func (s *Service) Build(ctx context.Context, collectionID int64) error {
	if s == nil || s.db == nil {
		return errors.New("snapshot builder unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.expander.Expand(ctx, collectionID)
	if err != nil {
		return s.fail(ctx, collectionID, "collection expansion failed")
	}
	collection, err := storage.GetCollection(ctx, s.db, collectionID)
	if err != nil {
		return s.fail(ctx, collectionID, "collection configuration read failed")
	}
	nodes, err := operator.Run(result.Nodes, collection.Config)
	if err != nil {
		return s.fail(ctx, collectionID, "collection pipeline failed")
	}
	outputs, err := renderer.RenderAll(nodes)
	if err != nil {
		return s.fail(ctx, collectionID, "snapshot rendering failed")
	}
	builds := make([]storage.SnapshotBuild, 0, len(outputs))
	for _, output := range outputs {
		producer := storage.SnapshotProducer(output.Target)
		builds = append(builds, storage.SnapshotBuild{Producer: producer, Content: string(output.Body)})
	}
	if _, err := storage.PublishSnapshotBatch(ctx, s.db, collectionID, builds); err != nil {
		return fmt.Errorf("publish collection snapshot: %w", err)
	}
	return nil
}

func (s *Service) fail(ctx context.Context, collectionID int64, safeMessage string) error {
	if err := storage.RecordSnapshotBatchFailure(ctx, s.db, collectionID, safeMessage); err != nil {
		return fmt.Errorf("collection build failed; could not record failure: %w", err)
	}
	return errors.New(safeMessage)
}
