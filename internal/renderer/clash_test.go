package renderer

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
	"gopkg.in/yaml.v3"
)

func TestRenderClash(t *testing.T) {
	nodes := []node.Node{
		{Name: "ss-node", Protocol: node.ProtocolSS, Server: "ss.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-ss-password"}},
		{Name: "vmess-node", Protocol: node.ProtocolVMess, Server: "vmess.example", Port: 443, Auth: node.Auth{UUID: "11111111-1111-4111-8111-111111111111", AlterID: 7}},
		{Name: "vless-node", Protocol: node.ProtocolVLESS, Server: "vless.example", Port: 443, Auth: node.Auth{UUID: "22222222-2222-4222-8222-222222222222"}},
		{Name: "trojan-node", Protocol: node.ProtocolTrojan, Server: "trojan.example", Port: 443, Auth: node.Auth{Password: "fake-trojan-password"}},
		{Name: "hysteria-node", Protocol: node.ProtocolHysteria2, Server: "hy.example", Port: 443, Auth: node.Auth{Password: "fake-hysteria-password"}},
		{Name: "tuic-node", Protocol: node.ProtocolTUIC, Server: "tuic.example", Port: 443, Auth: node.Auth{UUID: "33333333-3333-4333-8333-333333333333", Password: "fake-tuic-password"}},
		{Name: "socks-node", Protocol: node.ProtocolSOCKS5, Server: "socks.example", Port: 1080, Auth: node.Auth{Username: "fake-socks-user", Password: "fake-socks-password"}},
		{Name: "http-node", Protocol: node.ProtocolHTTP, Server: "http.example", Port: 8080, Auth: node.Auth{Username: "fake-http-user", Password: "fake-http-password"}},
	}
	original := append([]node.Node(nil), nodes...)

	data, err := RenderClash(nodes)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode YAML: %v\n%s", err, data)
	}
	if len(document.Proxies) != len(nodes) {
		t.Fatalf("got %d proxies, want %d", len(document.Proxies), len(nodes))
	}
	for i, proxy := range document.Proxies {
		if proxy["name"] != nodes[i].Name {
			t.Errorf("proxy %d name = %v, want %q", i, proxy["name"], nodes[i].Name)
		}
		if proxy["type"] != string(nodes[i].Protocol) {
			t.Errorf("proxy %d type = %v, want %q", i, proxy["type"], nodes[i].Protocol)
		}
		if proxy["server"] != nodes[i].Server || proxy["port"] != nodes[i].Port {
			t.Errorf("proxy %d address fields = %#v", i, proxy)
		}
	}
	checks := []struct {
		index int
		key   string
		want  any
	}{
		{0, "cipher", "aes-128-gcm"}, {0, "password", "fake-ss-password"},
		{1, "uuid", nodes[1].Auth.UUID}, {1, "alterId", 7},
		{2, "uuid", nodes[2].Auth.UUID}, {3, "password", "fake-trojan-password"},
		{4, "password", "fake-hysteria-password"}, {5, "uuid", nodes[5].Auth.UUID}, {5, "password", "fake-tuic-password"},
		{6, "type", "socks5"}, {6, "username", "fake-socks-user"}, {6, "password", "fake-socks-password"},
		{7, "username", "fake-http-user"}, {7, "password", "fake-http-password"},
	}
	for _, check := range checks {
		if got := document.Proxies[check.index][check.key]; got != check.want {
			t.Errorf("proxy %d %s = %v, want %v", check.index, check.key, got, check.want)
		}
	}
	if !reflect.DeepEqual(nodes, original) {
		t.Fatal("RenderClash modified input nodes")
	}
}

func TestRenderClashEmpty(t *testing.T) {
	data, err := RenderClash(nil)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode YAML: %v\n%s", err, data)
	}
	proxies, ok := document["proxies"].([]any)
	if !ok || len(proxies) != 0 {
		t.Fatalf("proxies = %#v, want empty sequence", document["proxies"])
	}
	if !bytes.Contains(data, []byte("proxies: []")) {
		t.Fatalf("empty proxies should render inline: %s", data)
	}
}

func TestRenderClashInvalidNodeError(t *testing.T) {
	const secret = "fake-secret-that-must-not-leak"
	nodes := []node.Node{
		{Name: "valid", Protocol: node.ProtocolSS, Server: "ss.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-valid-password"}},
		{Name: "bad", Protocol: node.ProtocolSS, Server: "ss.example", Port: 8388, Auth: node.Auth{Password: secret}},
	}
	_, err := RenderClash(nodes)
	if err == nil || !strings.Contains(err.Error(), "node 1") {
		t.Fatalf("error = %v, want indexed validation error", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked credential: %v", err)
	}

	unknown := nodes[:1]
	unknown[0].Protocol = "unknown"
	_, err = RenderClash(unknown)
	if err == nil || !strings.Contains(err.Error(), "node 0") || !strings.Contains(err.Error(), "unsupported protocol") {
		t.Fatalf("unknown protocol error = %v", err)
	}
}
