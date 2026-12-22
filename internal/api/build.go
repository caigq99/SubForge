package api

import (
	"context"
	"database/sql"
	"log/slog"
	"sort"

	"github.com/caigq99/SubForge/internal/build"
)

func affectedCollections(ctx context.Context, db *sql.DB, sourceType string, sourceID int64) ([]int64, error) {
	column := "subscription_id"
	if sourceType == "file" {
		column = "file_id"
	}
	rows, err := db.QueryContext(ctx, `SELECT collection_id FROM collection_sources WHERE source_type=? AND `+column+`=? ORDER BY collection_id`, sourceType, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func rebuildCollections(ctx context.Context, builder *build.Service, ids []int64) {
	for _, id := range ids {
		if err := builder.Build(ctx, id); err != nil {
			slog.Warn("collection snapshot rebuild failed", "collection_id", id, "error", err)
		}
	}
}
