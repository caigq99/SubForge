package operator

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/caigq99/SubForge/internal/node"
)

const (
	renameType        = "rename"
	renameVersion     = 1
	maxRenameTemplate = 256
	maxRenamePattern  = 512
	maxRenameResult   = 256
)

// Rename is the version 1 structured node rename operator.
type Rename struct{}

func (Rename) Type() string { return renameType }
func (Rename) Version() int { return renameVersion }

type renameParams struct {
	mode, template, prefix, suffix string
	pattern, replacement           string
	caseSensitive, trim            bool
	regex                          *regexp.Regexp
}

func (Rename) Apply(nodes []node.Node, params json.RawMessage) ([]node.Node, error) {
	cfg, err := decodeRenameParams(params)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return []node.Node{}, nil
	}

	names := make([]string, len(nodes))
	for i, n := range nodes {
		name := n.Name
		if cfg.mode == "template" {
			name, err = expandRenameTemplate(cfg.template, n, i)
		} else {
			name = cfg.regex.ReplaceAllString(n.Name, cfg.replacement)
		}
		if err != nil {
			return nil, fieldError(fmt.Sprintf("nodes[%d].name", i), err.Error())
		}
		name = cfg.prefix + name + cfg.suffix
		if hasControl(name) {
			return nil, fieldError(fmt.Sprintf("nodes[%d].name", i), "result must not contain control characters")
		}
		if cfg.trim {
			name = strings.TrimSpace(name)
		}
		if name == "" {
			return nil, fieldError(fmt.Sprintf("nodes[%d].name", i), "result must not be empty")
		}
		if utf8.RuneCountInString(name) > maxRenameResult {
			return nil, fieldError(fmt.Sprintf("nodes[%d].name", i), fmt.Sprintf("result must be at most %d characters", maxRenameResult))
		}
		if hasControl(name) {
			return nil, fieldError(fmt.Sprintf("nodes[%d].name", i), "result must not contain control characters")
		}
		names[i] = name
	}

	// Future natural names are reserved so a generated suffix cannot steal one.
	used := make(map[string]bool, len(names))
	result := make([]node.Node, len(nodes))
	for i, n := range nodes {
		name := names[i]
		if used[name] {
			for suffix := 2; ; suffix++ {
				candidate := fmt.Sprintf("%s %d", name, suffix)
				blocked := used[candidate]
				for j := i + 1; !blocked && j < len(names); j++ {
					blocked = names[j] == candidate
				}
				if !blocked {
					name = candidate
					break
				}
			}
		}
		if utf8.RuneCountInString(name) > maxRenameResult {
			return nil, fieldError(fmt.Sprintf("nodes[%d].name", i), fmt.Sprintf("result must be at most %d characters", maxRenameResult))
		}
		used[name] = true
		result[i] = cloneNode(n)
		result[i].Name = name
	}
	return result, nil
}

func decodeRenameParams(data json.RawMessage) (renameParams, error) {
	var c renameParams
	o, err := decodeObject(data, "params")
	if err != nil {
		return c, err
	}
	for k := range o {
		switch k {
		case "mode", "template", "pattern", "replacement", "caseSensitive", "prefix", "suffix", "trim":
		default:
			return c, fieldError("params."+k, "unknown field")
		}
	}
	c.mode = "template"
	if raw, ok := o["mode"]; ok {
		c.mode, err = decodeString(raw, "params.mode")
		if err != nil {
			return c, err
		}
	}
	if c.mode != "template" && c.mode != "replace" {
		return c, fieldError("params.mode", "must be template or replace")
	}
	if c.mode == "template" {
		c.template, err = requiredString(o, "template", "params")
		if err != nil {
			return c, err
		}
		if strings.TrimSpace(c.template) == "" {
			return c, fieldError("params.template", "must not be empty or whitespace")
		}
		if utf8.RuneCountInString(c.template) > maxRenameTemplate {
			return c, fieldError("params.template", fmt.Sprintf("must be at most %d characters", maxRenameTemplate))
		}
		if _, err := expandRenameTemplate(c.template, node.Node{}, 0); err != nil {
			return c, fieldError("params.template", err.Error())
		}
	} else {
		c.pattern, err = requiredString(o, "pattern", "params")
		if err != nil {
			return c, err
		}
		c.replacement, err = requiredString(o, "replacement", "params")
		if err != nil {
			return c, err
		}
		if utf8.RuneCountInString(c.pattern) > maxRenamePattern {
			return c, fieldError("params.pattern", fmt.Sprintf("must be at most %d characters", maxRenamePattern))
		}
		pattern := c.pattern
		if raw, ok := o["caseSensitive"]; ok {
			c.caseSensitive, err = decodeBool(raw, "params.caseSensitive")
			if err != nil {
				return c, err
			}
		}
		if !c.caseSensitive {
			pattern = "(?i)" + pattern
		}
		c.regex, err = regexp.Compile(pattern)
		if err != nil {
			return c, fieldError("params.pattern", "invalid regex: "+err.Error())
		}
	}
	for _, field := range []struct {
		name string
		dest *string
	}{{"prefix", &c.prefix}, {"suffix", &c.suffix}} {
		if raw, ok := o[field.name]; ok {
			*field.dest, err = decodeString(raw, "params."+field.name)
			if err != nil {
				return c, err
			}
		}
	}
	if raw, ok := o["trim"]; ok {
		c.trim, err = decodeBool(raw, "params.trim")
		if err != nil {
			return c, err
		}
	} else {
		c.trim = true
	}
	return c, nil
}

func expandRenameTemplate(template string, n node.Node, index int) (string, error) {
	var b strings.Builder
	for i := 0; i < len(template); {
		if strings.HasPrefix(template[i:], "{{") {
			b.WriteByte('{')
			i += 2
			continue
		}
		if strings.HasPrefix(template[i:], "}}") {
			b.WriteByte('}')
			i += 2
			continue
		}
		if template[i] == '{' {
			end := strings.IndexByte(template[i+1:], '}')
			if end < 0 {
				return "", fmt.Errorf("unclosed placeholder")
			}
			key := template[i+1 : i+1+end]
			var value string
			switch key {
			case "name":
				value = n.Name
			case "index":
				value = fmt.Sprint(index + 1)
			case "index0":
				value = fmt.Sprint(index)
			case "protocol":
				value = string(n.Protocol)
			case "server":
				value = n.Server
			case "port":
				value = fmt.Sprint(n.Port)
			case "sourceName":
				value = n.Source.Name
			case "sourceType":
				value = n.Source.Type
			default:
				return "", fmt.Errorf("unknown placeholder {%s}", key)
			}
			b.WriteString(value)
			i += end + 2
			continue
		}
		if template[i] == '}' {
			return "", fmt.Errorf("unescaped closing brace")
		}
		_, size := utf8.DecodeRuneInString(template[i:])
		b.WriteString(template[i : i+size])
		i += size
	}
	return b.String(), nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
