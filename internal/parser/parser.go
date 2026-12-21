package parser

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
)

var (
	// ErrEmptyURI reports an empty or whitespace-only URI input.
	ErrEmptyURI = errors.New("empty URI")
	// ErrMissingScheme reports a URI that does not contain a scheme.
	ErrMissingScheme = errors.New("URI scheme is missing")
	// ErrInvalidURI reports URI syntax that cannot be parsed safely.
	ErrInvalidURI = errors.New("invalid URI")
	// ErrUnsupportedScheme reports a URI scheme without a registered parser.
	ErrUnsupportedScheme = errors.New("unsupported URI scheme")
)

// SchemeParser parses one URI whose scheme has been registered with Parser.
// The callback must return the protocol-independent node model. Parser applies
// node normalization and validation after the callback returns.
type SchemeParser func(*url.URL) (node.Node, error)

// Parser dispatches URI parsing to registered per-scheme parsers.
//
// ParseURIs is deliberately fail-fast: it stops at the first failing input and
// returns a BatchError containing that input's zero-based index. No partial
// result is returned on failure.
type Parser struct {
	parsers map[string]SchemeParser
}

// New returns an empty URI parser registry. Protocol implementations register
// themselves as they are added in later tasks.
func New() *Parser {
	return &Parser{parsers: make(map[string]SchemeParser)}
}

// Register associates a URI scheme with its parser. Scheme matching is
// case-insensitive and surrounding whitespace is ignored.
func (p *Parser) Register(scheme string, parse SchemeParser) error {
	if p == nil {
		return errors.New("parser is nil")
	}
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if !validScheme(scheme) {
		return errors.New("invalid URI scheme")
	}
	if parse == nil {
		return errors.New("URI parser is nil")
	}
	if p.parsers == nil {
		p.parsers = make(map[string]SchemeParser)
	}
	p.parsers[scheme] = parse
	return nil
}

// ParseURI parses and normalizes one URI. Its error text never contains the
// input URI, userinfo, or parser-provided error text.
func (p *Parser) ParseURI(input string) (node.Node, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return node.Node{}, ErrEmptyURI
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return node.Node{}, ErrInvalidURI
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme == "" {
		return node.Node{}, ErrMissingScheme
	}
	parse, ok := p.parsers[scheme]
	if !ok {
		return node.Node{}, fmt.Errorf("%w: %s", ErrUnsupportedScheme, scheme)
	}

	parsed, err := parse(u)
	if err != nil {
		return node.Node{}, &parseError{scheme: scheme, cause: err}
	}
	normalized, err := parsed.Normalize()
	if err != nil {
		return node.Node{}, &parseError{scheme: scheme, cause: err}
	}
	return normalized, nil
}

// ParseURIs parses inputs in order and stops at the first error. The returned
// BatchError identifies the zero-based input index that failed.
func (p *Parser) ParseURIs(inputs []string) ([]node.Node, error) {
	parsed := make([]node.Node, 0, len(inputs))
	for index, input := range inputs {
		item, err := p.ParseURI(input)
		if err != nil {
			return nil, &BatchError{Index: index, Err: err}
		}
		parsed = append(parsed, item)
	}
	return parsed, nil
}

// BatchError reports the first failed input in ParseURIs.
type BatchError struct {
	Index int
	Err   error
}

func (e *BatchError) Error() string {
	return fmt.Sprintf("parse URI at index %d failed: %v", e.Index, e.Err)
}

func (e *BatchError) Unwrap() error { return e.Err }

type parseError struct {
	scheme string
	cause  error
}

func (e *parseError) Error() string {
	return fmt.Sprintf("parse %s URI failed", e.scheme)
}

func (e *parseError) Unwrap() error { return e.cause }

func validScheme(scheme string) bool {
	if scheme == "" || !isAlpha(scheme[0]) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		char := scheme[i]
		if !isAlpha(char) && (char < '0' || char > '9') && char != '+' && char != '-' && char != '.' {
			return false
		}
	}
	return true
}

func isAlpha(char byte) bool {
	return (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z')
}
