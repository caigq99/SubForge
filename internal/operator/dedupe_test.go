package operator

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func dedupeBase(protocol node.Protocol) node.Node {
	n := node.Node{Name: "first", Protocol: protocol, Server: "Example.COM.", Port: 443, Auth: node.Auth{UUID: "12345678-1234-1234-1234-123456789abc", Password: "secret", Username: "user", Cipher: "aes-128-gcm", Flow: "xtls-rprx-vision", AlterID: 1}, Transport: node.Transport{Type: "ws", Path: "/path", Host: "cdn", Headers: map[string]string{"X-Test": "value"}}, TLS: node.TLS{Enabled: true, ServerName: "tls.example", Insecure: true, ALPN: []string{"h2", "http/1.1"}, Fingerprint: "chrome", Reality: &node.Reality{PublicKey: "pk", ShortID: "sid", SpiderX: "/"}}, ProtocolOptions: node.ProtocolOptions{Plugin: "plug", PluginOpts: "opts", Obfs: "salamander", ObfsPassword: "obfs-secret", CongestionControl: "bbr"}}
	return n
}
func applyDedupe(in []node.Node, p string) ([]node.Node, error) {
	return (Dedupe{}).Apply(in, json.RawMessage(p))
}
func TestDedupeTypeVersionAndProtocols(t *testing.T) {
	d := Dedupe{}
	if d.Type() != "dedupe" || d.Version() != 1 {
		t.Fatalf("%s v%d", d.Type(), d.Version())
	}
	for _, protocol := range []node.Protocol{node.ProtocolSS, node.ProtocolVMess, node.ProtocolVLESS, node.ProtocolTrojan, node.ProtocolHysteria2, node.ProtocolTUIC, node.ProtocolSOCKS5, node.ProtocolHTTP} {
		t.Run(string(protocol), func(t *testing.T) {
			a := dedupeBase(protocol)
			if protocol != node.ProtocolVLESS {
				a.TLS.Reality = nil
			}
			if protocol == node.ProtocolSS {
				a.Auth.Cipher = "aes-128-gcm"
			}
			if protocol == node.ProtocolSOCKS5 || protocol == node.ProtocolHTTP {
				a.Auth = node.Auth{Username: "u", Password: "p"}
				a.TLS = node.TLS{}
				a.ProtocolOptions = node.ProtocolOptions{}
				a.Transport = node.Transport{}
			}
			if protocol == node.ProtocolTrojan || protocol == node.ProtocolHysteria2 {
				a.Auth.Password = "pw"
			}
			if protocol == node.ProtocolTUIC {
				a.Auth.Password = "pw"
			}
			if protocol == node.ProtocolVMess || protocol == node.ProtocolVLESS {
				a.Auth.UUID = "12345678-1234-1234-1234-123456789abc"
			}
			b := a
			b.Name = "second"
			got, e := applyDedupe([]node.Node{a, b}, "{}")
			if e != nil || len(got) != 1 {
				t.Fatalf("count=%d err=%v", len(got), e)
			}
		})
	}
}
func TestDedupeConnectionFieldMatrix(t *testing.T) {
	base := dedupeBase(node.ProtocolVLESS)
	falseValue := false
	trueValue := true
	tests := []struct {
		name   string
		mutate func(*node.Node)
	}{
		{"port", func(n *node.Node) { n.Port++ }}, {"password", func(n *node.Node) { n.Auth.Password += "x" }}, {"uuid", func(n *node.Node) { n.Auth.UUID = "22345678-1234-1234-1234-123456789abc" }},
		{"username", func(n *node.Node) { n.Auth.Username += "x" }}, {"cipher", func(n *node.Node) { n.Auth.Cipher += "x" }}, {"flow", func(n *node.Node) { n.Auth.Flow = "" }}, {"alterID", func(n *node.Node) { n.Auth.AlterID++ }},
		{"transport.path", func(n *node.Node) { n.Transport.Path += "x" }}, {"transport.host", func(n *node.Node) { n.Transport.Host += "x" }}, {"transport.serviceName", func(n *node.Node) { n.Transport.Type = "grpc"; n.Transport.ServiceName = "svc" }},
		{"tls.serverName", func(n *node.Node) { n.TLS.ServerName += "x" }}, {"tls.insecure", func(n *node.Node) { n.TLS.Insecure = false }}, {"tls.alpn", func(n *node.Node) { n.TLS.ALPN = []string{"http/1.1", "h2"} }}, {"tls.fingerprint", func(n *node.Node) { n.TLS.Fingerprint = "firefox" }},
		{"reality.publicKey", func(n *node.Node) { n.TLS.Reality.PublicKey += "x" }}, {"reality.shortId", func(n *node.Node) { n.TLS.Reality.ShortID += "x" }}, {"reality.spiderX", func(n *node.Node) { n.TLS.Reality.SpiderX += "x" }},
		{"plugin", func(n *node.Node) { n.ProtocolOptions.Plugin += "x" }}, {"pluginOpts", func(n *node.Node) { n.ProtocolOptions.PluginOpts += "x" }}, {"obfs", func(n *node.Node) { n.ProtocolOptions.Obfs = "" }}, {"obfsPassword", func(n *node.Node) { n.ProtocolOptions.ObfsPassword += "x" }}, {"congestionControl", func(n *node.Node) { n.ProtocolOptions.CongestionControl = "cubic" }},
		{"udp nil-false", func(n *node.Node) { n.ProtocolOptions.UDP = &falseValue }}, {"udp false-true", func(n *node.Node) { n.ProtocolOptions.UDP = &trueValue }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := base
			b := base
			if a.TLS.Reality != nil {
				ar, br := *a.TLS.Reality, *b.TLS.Reality
				a.TLS.Reality, b.TLS.Reality = &ar, &br
			}
			tt.mutate(&b)
			got, e := applyDedupe([]node.Node{a, b}, "{}")
			if e != nil || len(got) != 2 {
				t.Fatalf("count=%d err=%v", len(got), e)
			}
		})
	}
}
func TestDedupeNormalizationAndIgnoredMetadata(t *testing.T) {
	a := dedupeBase(node.ProtocolVLESS)
	b := a
	b.Name = "other"
	b.ID = "id"
	b.Source = node.Source{Name: "else"}
	b.Extensions = map[string]json.RawMessage{"x": json.RawMessage(`1`)}
	b.Server = "example.com"
	b.Auth.UUID = strings.ToUpper(b.Auth.UUID)
	b.Transport.Headers = map[string]string{"x-test": "value"}
	got, err := applyDedupe([]node.Node{a, b}, "{}")
	if err != nil || len(got) != 1 || got[0].Name != a.Name {
		t.Fatalf("got=%#v err=%v", got, err)
	}
	a.Transport.Type = ""
	b = a
	b.Transport.Type = "tcp"
	got, err = applyDedupe([]node.Node{a, b}, "{}")
	if err != nil || len(got) != 1 {
		t.Fatalf("normalized transport: %d %v", len(got), err)
	}
	a.TLS.ALPN = []string{"h2", "http/1.1"}
	b = a
	b.TLS.ALPN = []string{"http/1.1", "h2"}
	got, err = applyDedupe([]node.Node{a, b}, "{}")
	if err != nil || len(got) != 2 {
		t.Fatalf("ALPN order: %d %v", len(got), err)
	}
}
func TestDedupeModesAndKeepPosition(t *testing.T) {
	a := dedupeBase(node.ProtocolVLESS)
	b := a
	b.Name = "other"
	c := a
	c.Port++
	for _, tt := range []struct {
		mode string
		want int
	}{{"connection", 2}, {"name", 2}, {"connectionAndName", 3}} {
		got, e := applyDedupe([]node.Node{a, b, c}, `{"mode":"`+tt.mode+`"}`)
		if e != nil || len(got) != tt.want {
			t.Errorf("%s count=%d err=%v", tt.mode, len(got), e)
		}
	}
	x := a
	y := a
	y.Name = "last"
	z := c
	first, e := applyDedupe([]node.Node{x, z, y}, `{"keep":"first"}`)
	if e != nil || len(first) != 2 || first[0].Name != "first" || first[1].Port != z.Port {
		t.Fatalf("first=%#v err=%v", first, e)
	}
	last, e := applyDedupe([]node.Node{x, z, y}, `{"keep":"last"}`)
	if e != nil || len(last) != 2 || last[0].Name != "last" || last[1].Port != z.Port {
		t.Fatalf("last=%#v err=%v", last, e)
	}
}
func TestDedupeParamsAndInvalidNode(t *testing.T) {
	if got, err := (Dedupe{}).Apply(nil, nil); err != nil || got == nil {
		t.Fatalf("omitted params: %#v %v", got, err)
	}
	for _, tt := range []struct{ p, path string }{{`null`, "params"}, {``, "params"}, {`[]`, "params"}, {`{"x":1}`, "params.x"}, {`{"mode":3}`, "params.mode"}, {`{"mode":"bad"}`, "params.mode"}, {`{"keep":false}`, "params.keep"}, {`{"keep":"bad"}`, "params.keep"}} {
		_, e := applyDedupe(nil, tt.p)
		if e == nil || !strings.Contains(e.Error(), tt.path) {
			t.Errorf("%q err=%v", tt.p, e)
		}
	}
	bad := dedupeBase(node.ProtocolVLESS)
	bad.Auth.UUID = "credential-secret"
	_, e := applyDedupe([]node.Node{bad}, `{}`)
	if e == nil || !strings.Contains(e.Error(), "nodes[0]") || strings.Contains(e.Error(), "credential-secret") {
		t.Fatalf("invalid error=%v", e)
	}
}
func TestDedupeImmutabilityEmptyAndLarge(t *testing.T) {
	input := []node.Node{dedupeBase(node.ProtocolVLESS), dedupeBase(node.ProtocolVLESS)}
	input[1].Name = "second"
	before, _ := json.Marshal(input)
	got, e := applyDedupe(input, `{"keep":"last"}`)
	after, _ := json.Marshal(input)
	if e != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("mutated or errored: %v", e)
	}
	got[0].Transport.Headers["X-Test"] = "changed"
	if input[0].Transport.Headers["X-Test"] != "value" {
		t.Fatal("shallow copy")
	}
	empty, e := applyDedupe(nil, `{}`)
	if e != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty=%v err=%v", empty, e)
	}
	many := make([]node.Node, 10000)
	for i := range many {
		many[i] = dedupeBase(node.ProtocolVLESS)
		many[i].Port = 1000 + i%500
	}
	out, e := applyDedupe(many, `{}`)
	if e != nil || len(out) != 500 {
		t.Fatalf("count=%d err=%v", len(out), e)
	}
}
func TestDedupeNameTrimCaseAndOrder(t *testing.T) {
	a := dedupeBase(node.ProtocolVLESS)
	b := a
	b.Name = " first "
	c := a
	c.Name = "First"
	got, e := applyDedupe([]node.Node{a, b, c}, `{"mode":"name"}`)
	if e != nil || len(got) != 2 {
		t.Fatalf("got=%d err=%v", len(got), e)
	}
	if fmt.Sprint(got[0].Name, got[1].Name) != "firstFirst" {
		t.Fatalf("order/names=%q %q", got[0].Name, got[1].Name)
	}
}
