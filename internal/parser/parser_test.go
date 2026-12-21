package parser

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func TestParseURIContractOrderPreservation(t *testing.T) {
	p := New()
	if err := p.Register("fake", func(uri *url.URL) (node.Node, error) {
		return node.Node{
			Name:     uri.Hostname(),
			Protocol: node.ProtocolHTTP,
			Server:   uri.Hostname(),
			Port:     80,
		}, nil
	}); err != nil {
		t.Fatal(err)
	}

	got, err := p.ParseURIs([]string{"fake://first", "fake://second", "fake://third"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("parsed %d nodes, want 3", len(got))
	}
	for index, want := range []string{"first", "second", "third"} {
		if got[index].Name != want {
			t.Errorf("node %d name = %q, want %q", index, got[index].Name, want)
		}
	}
}

func TestParseURIContractBatchErrorIndex(t *testing.T) {
	p := New()
	if err := p.Register("fake", func(uri *url.URL) (node.Node, error) {
		return node.Node{Name: uri.Hostname(), Protocol: node.ProtocolHTTP, Server: uri.Hostname(), Port: 80}, nil
	}); err != nil {
		t.Fatal(err)
	}

	_, err := p.ParseURIs([]string{"fake://first", "missing-scheme", "fake://never-reached"})
	if err == nil {
		t.Fatal("ParseURIs succeeded, want an error")
	}
	var batchErr *BatchError
	if !errors.As(err, &batchErr) {
		t.Fatalf("error type = %T, want *BatchError", err)
	}
	if batchErr.Index != 1 {
		t.Fatalf("failure index = %d, want 1", batchErr.Index)
	}
}

func TestParseURIContractNoCredentialLeakage(t *testing.T) {
	const secret = "FAKE-SECRET-URI-CREDENTIAL"
	p := New()
	if err := p.Register("fake", func(*url.URL) (node.Node, error) {
		return node.Node{}, errors.New("delegate rejected " + secret)
	}); err != nil {
		t.Fatal(err)
	}

	_, err := p.ParseURI("fake://user:" + secret + "@example.invalid:80")
	if err == nil {
		t.Fatal("ParseURI succeeded, want an error")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "user:") {
		t.Fatalf("error leaked credentials: %q", err.Error())
	}
}

func TestParseURIContractUnsupportedScheme(t *testing.T) {
	p := New()
	_, err := p.ParseURI("unknown://user:FAKE-SECRET@example.invalid:80")
	if err == nil {
		t.Fatal("ParseURI succeeded, want an error")
	}
	if !errors.Is(err, ErrUnsupportedScheme) {
		t.Fatalf("error = %v, want ErrUnsupportedScheme", err)
	}
	if strings.Contains(err.Error(), "FAKE-SECRET") || strings.Contains(err.Error(), "user:") {
		t.Fatalf("error leaked credentials: %q", err.Error())
	}
}

func TestParseURIContractEmptyInput(t *testing.T) {
	p := New()
	for _, input := range []string{"", "   ", "\t\n"} {
		_, err := p.ParseURI(input)
		if !errors.Is(err, ErrEmptyURI) {
			t.Errorf("input %q: error = %v, want ErrEmptyURI", input, err)
		}
	}
}

func TestParseURIContractNormalization(t *testing.T) {
	p := New()
	if err := p.Register("fake", func(*url.URL) (node.Node, error) {
		return node.Node{Name: "  fixture  ", Protocol: node.ProtocolHTTP, Server: " EXAMPLE.INVALID ", Port: 80}, nil
	}); err != nil {
		t.Fatal(err)
	}

	got, err := p.ParseURI("fake://example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "fixture" || got.Server != "example.invalid" {
		t.Fatalf("node was not normalized: %#v", got)
	}
}
