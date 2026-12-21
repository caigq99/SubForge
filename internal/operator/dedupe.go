package operator

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
)

// Dedupe is the version 1 deterministic node deduplication operator.
type Dedupe struct{}

func (Dedupe) Type() string { return "dedupe" }
func (Dedupe) Version() int { return 1 }

func (Dedupe) Apply(nodes []node.Node, params json.RawMessage) ([]node.Node, error) {
	cfg, err := decodeDedupeParams(params)
	if err != nil {
		return nil, err
	}
	result := make([]node.Node, 0, len(nodes))
	seen := make(map[string]int, len(nodes))
	for i, original := range nodes {
		n, err := original.Normalize()
		if err != nil {
			return nil, fieldError(fmt.Sprintf("nodes[%d]", i), "invalid node")
		}
		key, err := dedupeKey(n, cfg.mode)
		if err != nil {
			return nil, fieldError(fmt.Sprintf("nodes[%d]", i), "could not construct comparison key")
		}
		if position, ok := seen[key]; ok {
			if cfg.keep == "last" {
				result[position] = cloneNode(original)
			}
			continue
		}
		seen[key] = len(result)
		result = append(result, cloneNode(original))
	}
	return result, nil
}

type dedupeParams struct{ mode, keep string }

func decodeDedupeParams(data json.RawMessage) (dedupeParams, error) {
	cfg := dedupeParams{mode: "connection", keep: "first"}
	if data == nil {
		return cfg, nil
	}
	object, err := decodeObject(data, "params")
	if err != nil {
		return cfg, err
	}
	for key := range object {
		if key != "mode" && key != "keep" {
			return cfg, fieldError("params."+key, "unknown field")
		}
	}
	if raw, ok := object["mode"]; ok {
		cfg.mode, err = decodeString(raw, "params.mode")
		if err != nil {
			return cfg, err
		}
	}
	if cfg.mode != "connection" && cfg.mode != "name" && cfg.mode != "connectionAndName" {
		return cfg, fieldError("params.mode", "must be connection, name, or connectionAndName")
	}
	if raw, ok := object["keep"]; ok {
		cfg.keep, err = decodeString(raw, "params.keep")
		if err != nil {
			return cfg, err
		}
	}
	if cfg.keep != "first" && cfg.keep != "last" {
		return cfg, fieldError("params.keep", "must be first or last")
	}
	return cfg, nil
}

// Fixed field order makes the JSON encoding a deterministic hash-map key.
type connectionKey struct {
	Protocol        node.Protocol        `json:"protocol"`
	Server          string               `json:"server"`
	Port            int                  `json:"port"`
	Auth            node.Auth            `json:"auth"`
	Transport       node.Transport       `json:"transport"`
	TLS             node.TLS             `json:"tls"`
	ProtocolOptions node.ProtocolOptions `json:"protocolOptions"`
}

func dedupeKey(n node.Node, mode string) (string, error) {
	if mode == "name" {
		return "name:" + strings.TrimSpace(n.Name), nil
	}
	connection := connectionKey{Protocol: n.Protocol, Server: strings.TrimSuffix(n.Server, "."), Port: n.Port, Auth: n.Auth, Transport: n.Transport, TLS: n.TLS, ProtocolOptions: n.ProtocolOptions}
	b, err := json.Marshal(connection)
	if err != nil {
		return "", err
	}
	key := "connection:" + string(b)
	if mode == "connectionAndName" {
		key += "\x00name:" + strings.TrimSpace(n.Name)
	}
	return key, nil
}
