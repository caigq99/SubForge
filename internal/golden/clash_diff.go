// Package golden provides semantic comparisons for rendered golden files.
//
// ClashDiff is intended for sanitized golden samples only. Its differences can
// contain node values; never log diffs for real subscription output or secrets.
package golden

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Difference describes one semantic difference between two YAML values.
type Difference struct {
	Path     string
	Kind     string
	Expected string
	Actual   string
}

// DiffClashYAML compares two single-document Clash YAML values semantically.
// Mapping order is ignored, while sequence order is significant. Empty
// documents are treated as null documents. Top-level values of any YAML type
// are accepted and compared without panicking.
func DiffClashYAML(expected, actual []byte) ([]Difference, error) {
	expectedNode, err := parseSingleDocument(expected, "expected")
	if err != nil {
		return nil, err
	}
	actualNode, err := parseSingleDocument(actual, "actual")
	if err != nil {
		return nil, err
	}

	var differences []Difference
	compareNodes(&differences, "$", expectedNode, actualNode)
	return differences, nil
}

// FormatDifferences renders differences as deterministic, human-readable lines.
// It returns an empty string when differences is empty.
func FormatDifferences(differences []Difference) string {
	if len(differences) == 0 {
		return ""
	}

	lines := make([]string, 0, len(differences))
	for _, difference := range differences {
		lines = append(lines, fmt.Sprintf("%s: %s (expected=%s, actual=%s)",
			difference.Path,
			difference.Kind,
			formatField(difference.Expected),
			formatField(difference.Actual),
		))
	}
	return strings.Join(lines, "\n")
}

func parseSingleDocument(data []byte, side string) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	var document yaml.Node
	decodeErr := decoder.Decode(&document)
	if decodeErr != nil && decodeErr != io.EOF {
		return nil, fmt.Errorf("parse %s YAML: %w", side, decodeErr)
	}

	if decodeErr == io.EOF || document.Kind == 0 {
		document = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	}
	if document.Kind == yaml.DocumentNode {
		if len(document.Content) == 0 {
			document = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
		} else {
			document = *document.Content[0]
		}
	}
	if err := validateUniqueKeys(&document); err != nil {
		return nil, fmt.Errorf("parse %s YAML: %w", side, err)
	}

	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("parse %s YAML: multiple documents are not supported", side)
		}
		return nil, fmt.Errorf("parse %s YAML: %w", side, err)
	}
	return &document, nil
}

func validateUniqueKeys(node *yaml.Node) error {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.MappingNode {
		seen := make(map[string]struct{}, len(node.Content)/2)
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index]
			identity := keyIdentity(key)
			if _, exists := seen[identity]; exists {
				return fmt.Errorf("duplicate mapping key %q", key.Value)
			}
			seen[identity] = struct{}{}
			if err := validateUniqueKeys(node.Content[index+1]); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range node.Content {
		if err := validateUniqueKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func compareNodes(differences *[]Difference, path string, expected, actual *yaml.Node) {
	if expected == nil {
		*differences = append(*differences, Difference{
			Path: path, Kind: "extra", Actual: nodeString(actual),
		})
		return
	}
	if actual == nil {
		*differences = append(*differences, Difference{
			Path: path, Kind: "missing", Expected: nodeString(expected),
		})
		return
	}

	if expected.Kind != actual.Kind {
		*differences = append(*differences, Difference{
			Path: path, Kind: "type_mismatch", Expected: nodeString(expected), Actual: nodeString(actual),
		})
		return
	}

	switch expected.Kind {
	case yaml.DocumentNode:
		compareDocumentNodes(differences, path, expected, actual)
	case yaml.MappingNode:
		compareMappingNodes(differences, path, expected, actual)
	case yaml.SequenceNode:
		compareSequenceNodes(differences, path, expected, actual)
	case yaml.ScalarNode:
		if expected.Tag != actual.Tag {
			*differences = append(*differences, Difference{
				Path: path, Kind: "type_mismatch", Expected: nodeString(expected), Actual: nodeString(actual),
			})
		} else if expected.Value != actual.Value {
			*differences = append(*differences, Difference{
				Path: path, Kind: "value_mismatch", Expected: nodeString(expected), Actual: nodeString(actual),
			})
		}
	}
}

func compareDocumentNodes(differences *[]Difference, path string, expected, actual *yaml.Node) {
	if len(expected.Content) == 0 || len(actual.Content) == 0 {
		compareNodes(differences, path, documentContent(expected), documentContent(actual))
		return
	}
	compareNodes(differences, path, expected.Content[0], actual.Content[0])
}

func compareMappingNodes(differences *[]Difference, path string, expected, actual *yaml.Node) {
	actualFields := make(map[string]*yaml.Node, len(actual.Content)/2)
	for index := 0; index+1 < len(actual.Content); index += 2 {
		actualFields[keyIdentity(actual.Content[index])] = actual.Content[index+1]
	}

	seen := make(map[string]struct{}, len(expected.Content)/2)
	for index := 0; index+1 < len(expected.Content); index += 2 {
		key := expected.Content[index]
		identity := keyIdentity(key)
		seen[identity] = struct{}{}
		fieldPath := joinPath(path, key.Value)
		actualValue, ok := actualFields[identity]
		if !ok {
			*differences = append(*differences, Difference{
				Path: fieldPath, Kind: "missing", Expected: nodeString(expected.Content[index+1]),
			})
			continue
		}
		compareNodes(differences, fieldPath, expected.Content[index+1], actualValue)
	}

	for index := 0; index+1 < len(actual.Content); index += 2 {
		key := actual.Content[index]
		if _, ok := seen[keyIdentity(key)]; ok {
			continue
		}
		*differences = append(*differences, Difference{
			Path: joinPath(path, key.Value), Kind: "extra", Actual: nodeString(actual.Content[index+1]),
		})
	}
}

func compareSequenceNodes(differences *[]Difference, path string, expected, actual *yaml.Node) {
	commonLength := len(expected.Content)
	if len(actual.Content) < commonLength {
		commonLength = len(actual.Content)
	}
	for index := 0; index < commonLength; index++ {
		compareNodes(differences, fmt.Sprintf("%s[%d]", path, index), expected.Content[index], actual.Content[index])
	}
	for index := commonLength; index < len(expected.Content); index++ {
		*differences = append(*differences, Difference{
			Path: fmt.Sprintf("%s[%d]", path, index), Kind: "missing", Expected: nodeString(expected.Content[index]),
		})
	}
	for index := commonLength; index < len(actual.Content); index++ {
		*differences = append(*differences, Difference{
			Path: fmt.Sprintf("%s[%d]", path, index), Kind: "extra", Actual: nodeString(actual.Content[index]),
		})
	}
}

func documentContent(node *yaml.Node) *yaml.Node {
	if node != nil && len(node.Content) > 0 {
		return node.Content[0]
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}

func keyIdentity(node *yaml.Node) string {
	return node.Tag + "\x00" + node.Value
}

func joinPath(parent, key string) string {
	if isSimplePathKey(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func isSimplePathKey(key string) bool {
	if key == "" {
		return false
	}
	for index, character := range key {
		if !(character == '_' || character == '-' || character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || index > 0 && character >= '0' && character <= '9') {
			return false
		}
	}
	return true
}

func nodeString(node *yaml.Node) string {
	if node == nil {
		return ""
	}
	if node.Kind == yaml.ScalarNode {
		if node.Tag == "!!null" {
			return "null"
		}
		return node.Value
	}
	data, err := yaml.Marshal(node)
	if err != nil {
		return fmt.Sprintf("<%d>", node.Kind)
	}
	return strings.TrimSpace(string(data))
}

func formatField(value string) string {
	if value == "" {
		return "<missing>"
	}
	return strconv.Quote(value)
}
