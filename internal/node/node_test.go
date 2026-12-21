package node

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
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
	valid := Node{Name: "valid", Protocol: ProtocolSS, Server: "example.invalid", Port: 1, Auth: Auth{Password: "secret-password", UUID: "secret-uuid"}}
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
