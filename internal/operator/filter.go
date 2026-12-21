package operator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/caigq99/SubForge/internal/node"
)

const (
	filterType          = "filter"
	filterVersion       = 1
	maxFilterRules      = 64
	maxFilterValueRunes = 512
)

// Filter is the version 1 structured node filter operator.
type Filter struct{}

// Type returns the stable pipeline operator type.
func (Filter) Type() string { return filterType }

// Version returns the filter parameter version.
func (Filter) Version() int { return filterVersion }

// Apply keeps nodes that satisfy the configured rules. The returned nodes are
// deep copies, so changing a returned node (including nested reference-valued
// fields) cannot change the input nodes.
func (Filter) Apply(nodes []node.Node, params json.RawMessage) ([]node.Node, error) {
	config, err := decodeFilterParams(params)
	if err != nil {
		return nil, err
	}

	result := make([]node.Node, 0, len(nodes))
	for _, item := range nodes {
		keep := config.logic == filterLogicAll
		for _, rule := range config.rules {
			matched := rule.matches(item)
			if config.logic == filterLogicAll {
				keep = keep && matched
				if !keep {
					break
				}
			} else {
				keep = keep || matched
				if keep {
					break
				}
			}
		}
		if keep {
			result = append(result, cloneNode(item))
		}
	}
	return result, nil
}

const (
	filterLogicAll = "all"
	filterLogicAny = "any"
)

type filterParams struct {
	logic string
	rules []filterRule
}

type filterRule struct {
	field         string
	match         string
	value         string
	caseSensitive bool
	invert        bool
	regex         *regexp.Regexp
}

func (r filterRule) matches(n node.Node) bool {
	value := filterFieldValue(n, r.field)
	matched := false
	if r.match == "regex" {
		matched = r.regex.MatchString(value)
	} else {
		left, right := value, r.value
		if !r.caseSensitive {
			left = strings.ToLower(left)
			right = strings.ToLower(right)
		}
		switch r.match {
		case "contains":
			matched = strings.Contains(left, right)
		case "prefix":
			matched = strings.HasPrefix(left, right)
		case "suffix":
			matched = strings.HasSuffix(left, right)
		case "equals":
			matched = left == right
		}
	}
	if r.invert {
		return !matched
	}
	return matched
}

func filterFieldValue(n node.Node, field string) string {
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

func decodeFilterParams(data json.RawMessage) (filterParams, error) {
	var result filterParams
	object, err := decodeObject(data, "params")
	if err != nil {
		return result, err
	}

	for key := range object {
		if key != "rules" && key != "logic" {
			return result, fieldError("params."+key, "unknown field")
		}
	}

	result.logic = filterLogicAll
	if raw, ok := object["logic"]; ok {
		logic, err := decodeString(raw, "params.logic")
		if err != nil {
			return result, err
		}
		if logic != filterLogicAll && logic != filterLogicAny {
			return result, fieldError("params.logic", "must be all or any")
		}
		result.logic = logic
	}

	rawRules, ok := object["rules"]
	if !ok {
		return result, fieldError("params.rules", "is required")
	}
	rules, err := decodeArray(rawRules, "params.rules")
	if err != nil {
		return result, err
	}
	if len(rules) == 0 {
		return result, fieldError("params.rules", "must contain at least one rule")
	}
	if len(rules) > maxFilterRules {
		return result, fieldError("params.rules", fmt.Sprintf("must contain at most %d rules", maxFilterRules))
	}

	result.rules = make([]filterRule, 0, len(rules))
	for i, rawRule := range rules {
		rule, err := decodeFilterRule(rawRule, i)
		if err != nil {
			return result, err
		}
		result.rules = append(result.rules, rule)
	}
	return result, nil
}

func decodeFilterRule(data json.RawMessage, index int) (filterRule, error) {
	var result filterRule
	prefix := fmt.Sprintf("params.rules[%d]", index)
	object, err := decodeObject(data, prefix)
	if err != nil {
		return result, err
	}
	for key := range object {
		switch key {
		case "field", "match", "value", "caseSensitive", "invert":
		default:
			return result, fieldError(prefix+"."+key, "unknown field")
		}
	}

	result.field, err = requiredString(object, "field", prefix)
	if err != nil {
		return result, err
	}
	if !isFilterField(result.field) {
		return result, fieldError(prefix+".field", "must be name, protocol, server, sourceName, or sourceType")
	}
	result.match, err = requiredString(object, "match", prefix)
	if err != nil {
		return result, err
	}
	if !isFilterMatch(result.match) {
		return result, fieldError(prefix+".match", "must be contains, prefix, suffix, equals, or regex")
	}
	result.value, err = requiredString(object, "value", prefix)
	if err != nil {
		return result, err
	}
	if result.value == "" {
		return result, fieldError(prefix+".value", "must not be empty")
	}
	if utf8.RuneCountInString(result.value) > maxFilterValueRunes {
		return result, fieldError(prefix+".value", fmt.Sprintf("must be at most %d characters", maxFilterValueRunes))
	}
	for _, r := range result.value {
		if r < 0x20 || r == 0x7f {
			return result, fieldError(prefix+".value", "must not contain control characters")
		}
	}

	if raw, ok := object["caseSensitive"]; ok {
		result.caseSensitive, err = decodeBool(raw, prefix+".caseSensitive")
		if err != nil {
			return result, err
		}
	}
	if raw, ok := object["invert"]; ok {
		result.invert, err = decodeBool(raw, prefix+".invert")
		if err != nil {
			return result, err
		}
	}
	if result.match == "regex" {
		pattern := result.value
		if !result.caseSensitive {
			// A leading flag group remains valid after the global (?i) prefix;
			// this avoids rewriting or otherwise changing the user's expression.
			pattern = "(?i)" + pattern
		}
		result.regex, err = regexp.Compile(pattern)
		if err != nil {
			return result, fieldError(prefix+".value", "invalid regex: "+err.Error())
		}
	}
	return result, nil
}

func isFilterField(value string) bool {
	switch value {
	case "name", "protocol", "server", "sourceName", "sourceType":
		return true
	default:
		return false
	}
}

func isFilterMatch(value string) bool {
	switch value {
	case "contains", "prefix", "suffix", "equals", "regex":
		return true
	default:
		return false
	}
}

func decodeObject(data []byte, path string) (map[string]json.RawMessage, error) {
	if len(bytes.TrimSpace(data)) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, fieldError(path, "must be an object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var object map[string]json.RawMessage
	if err := decoder.Decode(&object); err != nil || object == nil {
		return nil, fieldError(path, "must be an object")
	}
	if err := ensureEOF(decoder); err != nil {
		return nil, fieldError(path, "must contain exactly one JSON object")
	}
	return object, nil
}

func decodeArray(data []byte, path string) ([]json.RawMessage, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, fieldError(path, "must be an array")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var array []json.RawMessage
	if err := decoder.Decode(&array); err != nil || array == nil {
		return nil, fieldError(path, "must be an array")
	}
	if err := ensureEOF(decoder); err != nil {
		return nil, fieldError(path, "must contain exactly one JSON array")
	}
	return array, nil
}

func requiredString(object map[string]json.RawMessage, name, prefix string) (string, error) {
	raw, ok := object[name]
	if !ok {
		return "", fieldError(prefix+"."+name, "is required")
	}
	return decodeString(raw, prefix+"."+name)
}

func decodeString(data []byte, path string) (string, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return "", fieldError(path, "must be a string")
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return "", fieldError(path, "must be a string")
	}
	return value, nil
}

func decodeBool(data []byte, path string) (bool, error) {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return false, fieldError(path, "must be a boolean")
	}
	var value bool
	if err := json.Unmarshal(data, &value); err != nil {
		return false, fieldError(path, "must be a boolean")
	}
	return value, nil
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("trailing JSON")
	}
	return nil
}

func fieldError(path, message string) error {
	return &FieldError{Field: path, Message: message}
}

func cloneNode(n node.Node) node.Node {
	cloned := n
	if n.Transport.Headers != nil {
		cloned.Transport.Headers = make(map[string]string, len(n.Transport.Headers))
		for key, value := range n.Transport.Headers {
			cloned.Transport.Headers[key] = value
		}
	}
	if n.TLS.ALPN != nil {
		cloned.TLS.ALPN = make([]string, len(n.TLS.ALPN))
		copy(cloned.TLS.ALPN, n.TLS.ALPN)
	}
	if n.TLS.Reality != nil {
		reality := *n.TLS.Reality
		cloned.TLS.Reality = &reality
	}
	if n.ProtocolOptions.UDP != nil {
		udp := *n.ProtocolOptions.UDP
		cloned.ProtocolOptions.UDP = &udp
	}
	if n.Extensions != nil {
		cloned.Extensions = make(map[string]json.RawMessage, len(n.Extensions))
		for key, value := range n.Extensions {
			if value == nil {
				cloned.Extensions[key] = nil
				continue
			}
			cloned.Extensions[key] = make(json.RawMessage, len(value))
			copy(cloned.Extensions[key], value)
		}
	}
	return cloned
}
