package node

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/quick"
)

func TestNodeJSONRoundTripProtocols(t *testing.T) {
	protocols := []Protocol{ProtocolSS, ProtocolVMess, ProtocolVLESS, ProtocolTrojan, ProtocolHysteria2, ProtocolTUIC, ProtocolSOCKS5, ProtocolHTTP}
	for _, protocol := range protocols {
		t.Run(string(protocol), func(t *testing.T) {
			udp := true
			want := Node{ID: "node-1", Name: "test", Protocol: protocol, Server: "example.invalid", Port: 443,
				Auth:            Auth{UUID: "fake-uuid", Password: "fake-password", Username: "fake-user", Cipher: "aes-128-gcm", AlterID: 7, Flow: "xtls-rprx-vision"},
				Transport:       Transport{Type: "ws", Path: "/edge", Host: "cdn.invalid", ServiceName: "svc", Headers: map[string]string{"x-test": "value"}},
				TLS:             TLS{Enabled: true, ServerName: "sni.invalid", Insecure: true, ALPN: []string{"h2", "http/1.1"}, Fingerprint: "chrome", Reality: &Reality{PublicKey: "fake-key", ShortID: "a1b2", SpiderX: "/"}},
				ProtocolOptions: ProtocolOptions{Plugin: "obfs-local", PluginOpts: "mode=websocket", Obfs: "salamander", ObfsPassword: "fake-obfs", CongestionControl: "bbr", UDP: &udp},
				Source:          Source{Type: "subscription", ID: "sub-1", Name: "fixture", Index: 2, HasIndex: true}, Extensions: map[string]json.RawMessage{"vendorOption": json.RawMessage(`{"enabled":true}`)}}
			data, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			var got Node
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip mismatch\n got: %#v\nwant: %#v", got, want)
			}
			data2, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, data2) {
				t.Fatalf("marshal is not stable:\n%s\n%s", data, data2)
			}
		})
	}
}

func TestNodeValidate(t *testing.T) {
	valid := Node{Name: "valid", Protocol: ProtocolSS, Server: "example.invalid", Port: 1, Auth: Auth{Cipher: "aes-128-gcm", Password: "secret-password", UUID: "secret-uuid"}}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid node: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*Node)
		field  string
	}{
		{"name", func(n *Node) { n.Name = " " }, "name"},
		{"server", func(n *Node) { n.Server = "" }, "server"},
		{"port-low", func(n *Node) { n.Port = 0 }, "port"},
		{"port-high", func(n *Node) { n.Port = 65536 }, "port"},
		{"protocol", func(n *Node) { n.Protocol = "unknown" }, "protocol"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := valid
			tt.mutate(&n)
			err := n.Validate()
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("error %q does not name field %q", err, tt.field)
			}
			if strings.Contains(err.Error(), "secret-password") || strings.Contains(err.Error(), "secret-uuid") {
				t.Fatalf("error leaked credentials: %v", err)
			}
		})
	}
}

func TestNodeRedacted(t *testing.T) {
	n := Node{Name: "redact", Protocol: ProtocolVLESS, Server: "example.invalid", Port: 443,
		Auth:            Auth{UUID: "fictional-uuid", Password: "fictional-password", Username: "fictional-user", Flow: "fictional-flow"},
		TLS:             TLS{Reality: &Reality{PublicKey: "fictional-public-key", ShortID: "fictional-short-id"}},
		ProtocolOptions: ProtocolOptions{ObfsPassword: "fictional-obfs-password"},
		Extensions:      map[string]json.RawMessage{"extra": json.RawMessage(`{"apiToken":"fictional-token","nested":[{"password":"fictional-nested-password"}],"label":"safe"}`)}}
	before, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	redacted, err := n.RedactedJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"fictional-uuid", "fictional-password", "fictional-user", "fictional-flow", "fictional-public-key", "fictional-short-id", "fictional-obfs-password", "fictional-token", "fictional-nested-password"} {
		if bytes.Contains(redacted, []byte(secret)) {
			t.Errorf("redacted output contains %q: %s", secret, redacted)
		}
	}
	after, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("Redacted modified original node")
	}
}

func TestNodeUnknownTopLevelFieldsGoToExtensions(t *testing.T) {
	input := []byte(`{"name":"legacy","protocol":"ss","server":"example.invalid","port":8388,"future":{"flag":true},"opaque":"keep-me"}`)
	var n Node
	if err := json.Unmarshal(input, &n); err != nil {
		t.Fatal(err)
	}
	if string(n.Extensions["future"]) != `{"flag":true}` || string(n.Extensions["opaque"]) != `"keep-me"` {
		t.Fatalf("unknown fields not preserved in Extensions: %#v", n.Extensions)
	}
	output, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(output, &object); err != nil {
		t.Fatal(err)
	}
	if _, ok := object["future"]; ok {
		t.Fatal("unknown top-level field unexpectedly emitted at top level")
	}
	if _, ok := object["opaque"]; ok {
		t.Fatal("unknown top-level field unexpectedly emitted at top level")
	}
	var extensions map[string]json.RawMessage
	if err := json.Unmarshal(object["extensions"], &extensions); err != nil {
		t.Fatal(err)
	}
	if string(extensions["future"]) != `{"flag":true}` || string(extensions["opaque"]) != `"keep-me"` {
		t.Fatalf("extensions changed: %s", object["extensions"])
	}
}

func protocolFixture(p Protocol) Node {
	n := Node{Name: " fixture ", Protocol: p, Server: " EXAMPLE.INVALID ", Port: 443}
	switch p {
	case ProtocolSS:
		n.Auth.Cipher, n.Auth.Password = "aes-128-gcm", "fictional-password"
	case ProtocolVMess:
		n.Auth.UUID = "123e4567-e89b-12d3-a456-426614174000"
	case ProtocolVLESS:
		n.Auth.UUID = "123e4567-e89b-12d3-a456-426614174000"
		n.TLS.Reality = &Reality{PublicKey: "fictional-public-key"}
	case ProtocolTrojan, ProtocolHysteria2:
		n.Auth.Password = "fictional-password"
	case ProtocolTUIC:
		n.Auth.UUID, n.Auth.Password = "123e4567-e89b-12d3-a456-426614174000", "fictional-password"
	}
	return n
}

func TestNodeNormalize(t *testing.T) {
	protocols := []Protocol{ProtocolSS, ProtocolVMess, ProtocolVLESS, ProtocolTrojan, ProtocolHysteria2, ProtocolTUIC, ProtocolSOCKS5, ProtocolHTTP}
	for _, protocol := range protocols {
		t.Run(string(protocol), func(t *testing.T) {
			n := protocolFixture(protocol)
			n.Protocol = Protocol(" " + strings.ToUpper(string(protocol)) + " ")
			n.Transport = Transport{Type: " WS ", Headers: map[string]string{"hOsT": " cdn.invalid "}}
			n.TLS = TLS{ALPN: []string{" h2 ", "", "h2", "http/1.1"}}
			if protocol == ProtocolHTTP {
				n.TLS.ServerName, n.TLS.Fingerprint = " sni.invalid ", " CHROME "
			}
			if protocol == ProtocolVLESS {
				n.TLS.Reality = &Reality{PublicKey: "fictional-public-key"}
			}
			got, err := n.Normalize()
			if err != nil {
				t.Fatal(err)
			}
			if got.Protocol != protocol || got.Server != "example.invalid" || got.Name != "fixture" {
				t.Fatalf("not normalized: %#v", got)
			}
			if protocol == ProtocolSOCKS5 {
				if !reflect.DeepEqual(got.Transport, Transport{}) || !reflect.DeepEqual(got.TLS, TLS{}) {
					t.Fatal("SOCKS5 retained transport/TLS")
				}
			} else if protocol == ProtocolHTTP {
				if !reflect.DeepEqual(got.Transport, Transport{}) || !got.TLS.Enabled || got.TLS.ServerName != "sni.invalid" || got.TLS.Fingerprint != "chrome" || !reflect.DeepEqual(got.TLS.ALPN, []string{"h2", "http/1.1"}) {
					t.Fatalf("HTTP transport/TLS normalization: %#v", got)
				}
			} else {
				if got.Transport.Type != "ws" || got.Transport.Path != "/" || got.Transport.Headers["Host"] != "cdn.invalid" {
					t.Fatalf("transport defaults: %#v", got.Transport)
				}
				wantTLS := protocol == ProtocolTrojan || protocol == ProtocolHysteria2 || protocol == ProtocolTUIC || protocol == ProtocolVLESS
				if got.TLS.Enabled != wantTLS {
					t.Fatalf("TLS enabled=%v want %v", got.TLS.Enabled, wantTLS)
				}
				if !reflect.DeepEqual(got.TLS.ALPN, []string{"h2", "http/1.1"}) {
					t.Fatalf("ALPN: %#v", got.TLS.ALPN)
				}
			}
			again, err := got.Normalize()
			if err != nil || !reflect.DeepEqual(got, again) {
				t.Fatalf("not idempotent: %v", err)
			}
			if n.Name != " fixture " {
				t.Fatal("Normalize modified original")
			}
		})
	}
}

func TestNodeValidateProtocol(t *testing.T) {
	tests := []struct {
		p       Protocol
		invalid []func(*Node)
	}{
		{ProtocolSS, []func(*Node){func(n *Node) { n.Auth.Cipher = "" }, func(n *Node) { n.Auth.Password = "" }}},
		{ProtocolVMess, []func(*Node){func(n *Node) { n.Auth.UUID = "bad-secret-uuid" }, func(n *Node) { n.Auth.AlterID = -1 }}},
		{ProtocolVLESS, []func(*Node){func(n *Node) { n.Auth.UUID = "bad-secret-uuid" }, func(n *Node) { n.Auth.Flow = "unknown-flow" }}},
		{ProtocolTrojan, []func(*Node){func(n *Node) { n.Auth.Password = "" }, func(n *Node) { n.Transport.Type = "bogus" }}},
		{ProtocolHysteria2, []func(*Node){func(n *Node) { n.Auth.Password = "" }, func(n *Node) { n.ProtocolOptions.Obfs = "unknown" }}},
		{ProtocolTUIC, []func(*Node){func(n *Node) { n.Auth.UUID = "bad-secret-uuid" }, func(n *Node) { n.ProtocolOptions.CongestionControl = "unknown" }}},
		{ProtocolSOCKS5, []func(*Node){func(n *Node) { n.Auth.Password = "fictional-password" }, func(n *Node) { n.Name = " " }}},
		{ProtocolHTTP, []func(*Node){func(n *Node) { n.Auth.Password = "fictional-password" }, func(n *Node) { n.Port = 0 }}},
	}
	for _, tt := range tests {
		t.Run(string(tt.p), func(t *testing.T) {
			n, err := protocolFixture(tt.p).Normalize()
			if err != nil {
				t.Fatalf("valid fixture: %v", err)
			}
			if err := n.Validate(); err != nil {
				t.Fatalf("normalized fixture failed validation: %v", err)
			}
			for i, mutate := range tt.invalid {
				bad := n
				mutate(&bad)
				err := bad.Validate()
				if err == nil {
					t.Fatalf("invalid case %d passed", i)
				}
				for _, secret := range []string{"fictional-password", "123e4567", "bad-secret-uuid"} {
					if strings.Contains(err.Error(), secret) {
						t.Fatalf("error leaked secret: %v", err)
					}
				}
			}
		})
	}

	invalid := []Node{
		{Name: "x", Protocol: ProtocolVLESS, Server: "x", Port: 1, Auth: Auth{UUID: "123e4567-e89b-12d3-a456-426614174000"}, TLS: TLS{Reality: &Reality{}}},
		{Name: "x", Protocol: ProtocolHysteria2, Server: "x", Port: 1, Auth: Auth{Password: "fictional-password"}, ProtocolOptions: ProtocolOptions{Obfs: "salamander"}},
		{Name: "x", Protocol: ProtocolVMess, Server: "x", Port: 1, Auth: Auth{UUID: "123e4567-e89b-12d3-a456-426614174000"}, TLS: TLS{Reality: &Reality{PublicKey: "fictional-key"}}},
	}
	for _, n := range invalid {
		if err := n.Validate(); err == nil {
			t.Fatal("expected reality/obfs validation failure")
		} else if strings.Contains(err.Error(), "fictional-password") || strings.Contains(err.Error(), "fictional-key") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}

func TestNodeNormalizeQuick(t *testing.T) {
	err := quick.Check(func(seed uint64) bool {
		protocols := []Protocol{ProtocolSS, ProtocolVMess, ProtocolVLESS, ProtocolTrojan, ProtocolHysteria2, ProtocolTUIC, ProtocolSOCKS5, ProtocolHTTP}
		n := protocolFixture(protocols[seed%uint64(len(protocols))])
		first, err := n.Normalize()
		if err != nil {
			return false
		}
		second, err := first.Normalize()
		if err != nil || !reflect.DeepEqual(first, second) {
			return false
		}
		n.Port = 0
		switch n.Protocol {
		case ProtocolSS:
			n.Auth.Password = ""
		case ProtocolVMess, ProtocolVLESS, ProtocolTUIC:
			n.Auth.UUID = ""
		case ProtocolTrojan, ProtocolHysteria2:
			n.Auth.Password = ""
		}
		return n.Validate() != nil
	}, &quick.Config{MaxCount: 100})
	if err != nil {
		t.Fatal(err)
	}
}
