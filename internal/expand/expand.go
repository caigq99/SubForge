// Package expand resolves a collection's ordered subscription and file sources
// into normalized, source-traceable nodes. Subscription parseOptions and
// collection source options are intentionally not interpreted by this package.
// Sources are processed sequentially to keep output order deterministic.
package expand

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/caigq99/SubForge/internal/cache"
	"github.com/caigq99/SubForge/internal/fetcher"
	"github.com/caigq99/SubForge/internal/node"
	"github.com/caigq99/SubForge/internal/parser"
	"github.com/caigq99/SubForge/internal/storage"
)

const (
	DefaultRemoteTTL = 10 * time.Minute
	DefaultMaxNodes  = 100000
)

// Store is the minimum storage surface needed to expand a collection.
type Store interface {
	GetCollection(context.Context, int64) (storage.Collection, error)
	GetSubscription(context.Context, int64) (storage.Subscription, error)
	GetFile(context.Context, int64) (storage.File, error)
}

type sqlStore struct{ db *sql.DB }

// SourceStatus describes whether one collection source contributed nodes.
type SourceStatus string

const (
	StatusOK              SourceStatus = "ok"
	StatusSkippedDisabled SourceStatus = "skipped_disabled"
)

type SourceReport struct {
	Position  int          `json:"position"`
	Type      string       `json:"type"`
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Status    SourceStatus `json:"status"`
	NodeCount int          `json:"nodeCount"`
}

type Result struct {
	Nodes   []node.Node    `json:"nodes"`
	Sources []SourceReport `json:"sources"`
}

// SourceError adds safe source coordinates while preserving the underlying
// error for errors.Is/errors.As. Its message deliberately omits parser/fetcher
// details, which may contain subscription text or credential-bearing URLs.
type SourceError struct {
	Position int
	Type     string
	ID       string
	Name     string
	Index    int // -1 when the error is not tied to an individual node.
	cause    error
}

func (e *SourceError) Error() string {
	message := fmt.Sprintf("collection source position=%d type=%s id=%s name=%q failed", e.Position, e.Type, e.ID, e.Name)
	if e.Index >= 0 {
		message += fmt.Sprintf(" at node index %d", e.Index)
	}
	return message
}
func (e *SourceError) Unwrap() error { return e.cause }

type Options struct {
	Store     Store
	Fetch     cache.FetchFunc
	Cache     *cache.Cache
	Parser    *parser.Parser
	RemoteTTL time.Duration
	MaxNodes  int
}

type Expander struct {
	store    Store
	fetch    cache.FetchFunc
	cache    *cache.Cache
	parser   *parser.Parser
	ttl      time.Duration
	maxNodes int
}

// NewSQLStore adapts the storage package's SQLite functions to Store.
func NewSQLStore(db *sql.DB) Store { return sqlStore{db: db} }

func (s sqlStore) GetCollection(ctx context.Context, id int64) (storage.Collection, error) {
	return storage.GetCollection(ctx, s.db, id)
}
func (s sqlStore) GetSubscription(ctx context.Context, id int64) (storage.Subscription, error) {
	return storage.GetSubscription(ctx, s.db, id)
}
func (s sqlStore) GetFile(ctx context.Context, id int64) (storage.File, error) {
	return storage.GetFile(ctx, s.db, id)
}

// New constructs an expander. Missing fetch/parser dependencies use the
// repository defaults; a nil cache bypasses remote caching.
func New(options Options) *Expander {
	if options.Parser == nil {
		options.Parser = parser.NewDefault()
	}
	if options.Fetch == nil {
		defaultFetcher := fetcher.New(fetcher.Options{})
		options.Fetch = defaultFetcher.Fetch
	}
	if options.RemoteTTL <= 0 {
		options.RemoteTTL = DefaultRemoteTTL
	}
	if options.MaxNodes <= 0 {
		options.MaxNodes = DefaultMaxNodes
	}
	return &Expander{store: options.Store, fetch: options.Fetch, cache: options.Cache, parser: options.Parser, ttl: options.RemoteTTL, maxNodes: options.MaxNodes}
}

func (e *Expander) Expand(ctx context.Context, collectionID int64) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if e == nil || e.store == nil {
		return Result{}, errors.New("expand store is unavailable")
	}
	collection, err := e.store.GetCollection(ctx, collectionID)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return Result{}, ctxErr
	}
	if err != nil {
		return Result{}, err
	}
	result := Result{Nodes: make([]node.Node, 0), Sources: make([]SourceReport, 0, len(collection.Sources))}
	sources := append([]storage.CollectionSource(nil), collection.Sources...)
	sort.SliceStable(sources, func(i, j int) bool { return sources[i].Position < sources[j].Position })
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		report := SourceReport{Position: source.Position, Type: source.Type, Status: StatusOK}
		var parsed []node.Node
		var parseErr error
		var id int64
		if source.Type == "subscription" && source.SubscriptionID != nil {
			id = *source.SubscriptionID
			report.ID = strconv.FormatInt(id, 10)
			sub, getErr := e.store.GetSubscription(ctx, id)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Result{}, ctxErr
			}
			if getErr != nil {
				return Result{}, e.sourceError(report, -1, getErr)
			}
			report.Name = sub.Name
			if !sub.Enabled {
				report.Status = StatusSkippedDisabled
				result.Sources = append(result.Sources, report)
				continue
			}
			var text string
			switch sub.SourceType {
			case "text":
				if sub.Content != nil {
					text = *sub.Content
				}
			case "remote":
				if sub.URL == nil {
					return Result{}, e.sourceError(report, -1, errors.New("remote URL missing"))
				}
				f := func(fetchCtx context.Context, _ string) (*fetcher.Result, error) { return e.fetch(fetchCtx, *sub.URL) }
				var fetched *fetcher.Result
				if e.cache != nil {
					type cacheResult struct {
						value *fetcher.Result
						err   error
					}
					completed := make(chan cacheResult, 1)
					go func() {
						value, _, err := e.cache.GetOrFetch(ctx, "subforge:remote:"+*sub.URL, e.ttl, f)
						completed <- cacheResult{value: value, err: err}
					}()
					select {
					case <-ctx.Done():
						return Result{}, ctx.Err()
					case cached := <-completed:
						fetched, parseErr = cached.value, cached.err
					}
				} else {
					fetched, parseErr = f(ctx, "")
				}
				if parseErr != nil {
					return Result{}, e.sourceError(report, -1, parseErr)
				}
				if err := ctx.Err(); err != nil {
					return Result{}, err
				}
				if fetched == nil {
					return Result{}, e.sourceError(report, -1, errors.New("empty fetch result"))
				}
				text = string(fetched.Body)
			default:
				return Result{}, e.sourceError(report, -1, errors.New("invalid subscription type"))
			}
			parsed, parseErr = e.parser.ParseText(text)
			if parseErr != nil {
				return Result{}, e.sourceError(report, -1, parseErr)
			}
		} else if source.Type == "file" && source.FileID != nil {
			id = *source.FileID
			report.ID = strconv.FormatInt(id, 10)
			file, getErr := e.store.GetFile(ctx, id)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Result{}, ctxErr
			}
			if getErr != nil {
				return Result{}, e.sourceError(report, -1, getErr)
			}
			report.Name = file.Name
			if strings.TrimSpace(file.Content) == "" {
				parsed = make([]node.Node, 0)
			} else {
				parsed, parseErr = e.parser.ParseText(file.Content)
				if parseErr != nil {
					return Result{}, e.sourceError(report, -1, parseErr)
				}
			}
		} else {
			return Result{}, e.sourceError(report, -1, errors.New("invalid collection source"))
		}
		if len(parsed) > e.maxNodes-len(result.Nodes) {
			return Result{}, e.sourceError(report, -1, errors.New("node limit exceeded"))
		}
		for index := range parsed {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			normalized, normalizeErr := parsed[index].Normalize()
			if normalizeErr != nil {
				return Result{}, e.sourceError(report, index, normalizeErr)
			}
			normalized.Source = node.Source{Type: report.Type, ID: report.ID, Name: report.Name, Index: index, HasIndex: true}
			if validateErr := normalized.Validate(); validateErr != nil {
				return Result{}, e.sourceError(report, index, validateErr)
			}
			result.Nodes = append(result.Nodes, normalized)
		}
		report.NodeCount = len(parsed)
		result.Sources = append(result.Sources, report)
	}
	return result, nil
}

func (e *Expander) sourceError(report SourceReport, index int, cause error) error {
	return &SourceError{Position: report.Position, Type: report.Type, ID: report.ID, Name: report.Name, Index: index, cause: cause}
}
