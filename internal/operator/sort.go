package operator

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/caigq99/SubForge/internal/node"
)

const (
	sortType    = "sort"
	sortVersion = 1
	maxSortKeys = 8
)

// Sort is the version 1 deterministic, stable node sort operator.
type Sort struct{}

func (Sort) Type() string { return sortType }
func (Sort) Version() int { return sortVersion }

// Apply returns a deep-copied, stably sorted node slice. An omitted params
// value, or {}, defaults to name ascending. An explicit keys array must have
// one to eight unique fields. String fields use byte-wise UTF-8 lexicographic
// order (which is code-point order for valid UTF-8); comparison is case-
// sensitive and does not perform locale, pinyin, or natural-number sorting.
// port and sourceIndex compare numerically. A missing sourceIndex is -1, so it
// sorts first in ascending order and last in descending order. Descending only
// reverses the comparison for that key; equal keys remain in input order.
func (Sort) Apply(nodes []node.Node, params json.RawMessage) ([]node.Node, error) {
	config, err := decodeSortParams(params)
	if err != nil {
		return nil, err
	}

	result := make([]node.Node, len(nodes))
	for i, item := range nodes {
		result[i] = cloneNode(item)
	}
	sort.SliceStable(result, func(i, j int) bool {
		return sortLess(result[i], result[j], config.keys)
	})
	return result, nil
}

type sortParams struct {
	keys []sortKey
}

type sortKey struct {
	field string
	order string
}

func decodeSortParams(data json.RawMessage) (sortParams, error) {
	config := sortParams{keys: []sortKey{{field: "name", order: "asc"}}}
	if data == nil {
		return config, nil
	}
	object, err := decodeObject(data, "params")
	if err != nil {
		return config, err
	}
	for key := range object {
		if key != "keys" {
			return config, fieldError("params."+key, "unknown field")
		}
	}
	rawKeys, ok := object["keys"]
	if !ok {
		return config, nil
	}
	items, err := decodeArray(rawKeys, "params.keys")
	if err != nil {
		return config, err
	}
	if len(items) == 0 {
		return config, fieldError("params.keys", "must contain at least one key")
	}
	if len(items) > maxSortKeys {
		return config, fieldError("params.keys", fmt.Sprintf("must contain at most %d keys", maxSortKeys))
	}

	config.keys = make([]sortKey, 0, len(items))
	seen := make(map[string]bool, len(items))
	for i, rawKey := range items {
		key, err := decodeSortKey(rawKey, i)
		if err != nil {
			return config, err
		}
		if seen[key.field] {
			return config, fieldError(fmt.Sprintf("params.keys[%d].field", i), "duplicate field")
		}
		seen[key.field] = true
		config.keys = append(config.keys, key)
	}
	return config, nil
}

func decodeSortKey(data json.RawMessage, index int) (sortKey, error) {
	prefix := fmt.Sprintf("params.keys[%d]", index)
	object, err := decodeObject(data, prefix)
	if err != nil {
		return sortKey{}, err
	}
	for key := range object {
		if key != "field" && key != "order" {
			return sortKey{}, fieldError(prefix+"."+key, "unknown field")
		}
	}
	field, err := requiredString(object, "field", prefix)
	if err != nil {
		return sortKey{}, err
	}
	if !isSortField(field) {
		return sortKey{}, fieldError(prefix+".field", "must be name, protocol, server, port, sourceName, sourceType, or sourceIndex")
	}
	order := "asc"
	if raw, ok := object["order"]; ok {
		order, err = decodeString(raw, prefix+".order")
		if err != nil {
			return sortKey{}, err
		}
	}
	if order != "asc" && order != "desc" {
		return sortKey{}, fieldError(prefix+".order", "must be asc or desc")
	}
	return sortKey{field: field, order: order}, nil
}

func isSortField(field string) bool {
	switch field {
	case "name", "protocol", "server", "port", "sourceName", "sourceType", "sourceIndex":
		return true
	default:
		return false
	}
}

func sortLess(left, right node.Node, keys []sortKey) bool {
	for _, key := range keys {
		comparison := compareSortField(left, right, key.field)
		if comparison == 0 {
			continue
		}
		if key.order == "desc" {
			return comparison > 0
		}
		return comparison < 0
	}
	return false
}

func compareSortField(left, right node.Node, field string) int {
	switch field {
	case "port":
		return compareInts(left.Port, right.Port)
	case "sourceIndex":
		leftIndex, rightIndex := left.Source.Index, right.Source.Index
		if !left.Source.HasIndex {
			leftIndex = -1
		}
		if !right.Source.HasIndex {
			rightIndex = -1
		}
		return compareInts(leftIndex, rightIndex)
	default:
		return compareStrings(sortFieldValue(left, field), sortFieldValue(right, field))
	}
}

func sortFieldValue(n node.Node, field string) string {
	switch field {
	case "name":
		return n.Name
	case "protocol":
		return string(n.Protocol)
	case "server":
		return n.Server
	case "sourceName":
		return n.Source.Name
	case "sourceType":
		return n.Source.Type
	default:
		return ""
	}
}

func compareStrings(left, right string) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

func compareInts(left, right int) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}
