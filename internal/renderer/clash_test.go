package renderer

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
	"github.com/caigq99/SubForge/internal/parser"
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
		Groups  []struct {
			Name      string   `yaml:"name"`
			Type      string   `yaml:"type"`
			Proxies   []string `yaml:"proxies"`
			URL       string   `yaml:"url"`
			Interval  int      `yaml:"interval"`
			Tolerance int      `yaml:"tolerance"`
			Lazy      bool     `yaml:"lazy"`
		} `yaml:"proxy-groups"`
		Rules []string `yaml:"rules"`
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
	if len(document.Groups) != 2 || document.Groups[0].Name != "PROXY" || document.Groups[0].Type != "select" || document.Groups[1].Name != "AUTO" || document.Groups[1].Type != "url-test" {
		t.Fatalf("proxy-groups = %#v, want PROXY and AUTO", document.Groups)
	}
	proxyNames := make([]string, 0, len(nodes))
	for _, proxy := range document.Proxies {
		proxyNames = append(proxyNames, proxy["name"].(string))
	}
	if got, want := document.Groups[0].Proxies, append(append([]string{"AUTO"}, proxyNames...), "DIRECT"); !reflect.DeepEqual(got, want) {
		t.Fatalf("PROXY group proxies = %v, want %v", got, want)
	}
	if got, want := document.Groups[1].Proxies, proxyNames; !reflect.DeepEqual(got, want) {
		t.Fatalf("AUTO group proxies = %v, want %v", got, want)
	}
	if document.Groups[1].URL != "http://www.gstatic.com/generate_204" || document.Groups[1].Interval != 300 || document.Groups[1].Tolerance != 50 || !document.Groups[1].Lazy {
		t.Fatalf("AUTO group options = %#v", document.Groups[1])
	}
	if !reflect.DeepEqual(document.Rules, []string{"MATCH,PROXY"}) {
		t.Fatalf("rules = %v, want [MATCH,PROXY]", document.Rules)
	}
	if proxiesIndex, groupsIndex, rulesIndex := strings.Index(string(data), "proxies:"), strings.Index(string(data), "proxy-groups:"), strings.Index(string(data), "rules:"); !(proxiesIndex < groupsIndex && groupsIndex < rulesIndex) {
		t.Fatalf("top-level YAML order is wrong: proxies=%d groups=%d rules=%d\n%s", proxiesIndex, groupsIndex, rulesIndex, data)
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
	var basicDocument map[string]any
	if err := yaml.Unmarshal(data, &basicDocument); err != nil {
		t.Fatalf("decode YAML: %v\n%s", err, data)
	}
	proxies, ok := basicDocument["proxies"].([]any)
	if !ok || len(proxies) != 0 {
		t.Fatalf("proxies = %#v, want empty sequence", basicDocument["proxies"])
	}
	if !bytes.Contains(data, []byte("proxies: []")) {
		t.Fatalf("empty proxies should render inline: %s", data)
	}
	var document struct {
		Groups []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Groups) != 1 || document.Groups[0].Name != "PROXY" || !reflect.DeepEqual(document.Groups[0].Proxies, []string{"DIRECT"}) {
		t.Fatalf("empty proxy-groups = %#v, want PROXY with DIRECT only", document.Groups)
	}
	if !reflect.DeepEqual(document.Rules, []string{"MATCH,PROXY"}) {
		t.Fatalf("empty rules = %v, want [MATCH,PROXY]", document.Rules)
	}
}

func TestRenderClashDuplicateNamesFollowProxyNames(t *testing.T) {
	nodes := []node.Node{
		{Name: "Name", Protocol: node.ProtocolSS, Server: "one.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-one"}},
		{Name: "Name", Protocol: node.ProtocolSS, Server: "two.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-two"}},
		{Name: "Name 2", Protocol: node.ProtocolSS, Server: "three.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-three"}},
	}
	data, err := RenderClash(nodes)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
		Groups []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"Name", "Name 3", "Name 2"}
	gotNames := make([]string, 0, len(document.Proxies))
	for _, proxy := range document.Proxies {
		gotNames = append(gotNames, proxy.Name)
	}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("proxy names = %v, want %v", gotNames, wantNames)
	}
	for _, group := range document.Groups {
		if group.Name == "PROXY" || group.Name == "AUTO" {
			if group.Name == "PROXY" {
				if !reflect.DeepEqual(group.Proxies, append(append([]string{"AUTO"}, wantNames...), "DIRECT")) {
					t.Fatalf("PROXY references = %v", group.Proxies)
				}
			} else if !reflect.DeepEqual(group.Proxies, wantNames) {
				t.Fatalf("AUTO references = %v", group.Proxies)
			}
		}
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

func TestRenderClashProtocolMappings(t *testing.T) {
	udpFalse := false
	nodes := []node.Node{
		{Name: "ss", Protocol: node.ProtocolSS, Server: "ss.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-ss-pass"}, ProtocolOptions: node.ProtocolOptions{Plugin: "obfs-local", PluginOpts: `{"mode":"websocket"}`, UDP: &udpFalse}},
		{Name: "vmess", Protocol: node.ProtocolVMess, Server: "vmess.example", Port: 443, Auth: node.Auth{UUID: "11111111-1111-4111-8111-111111111111", Cipher: "auto", AlterID: 1}, TLS: node.TLS{Enabled: true, ServerName: "vmess-sni.example", Insecure: true, ALPN: []string{"h2", "http/1.1"}, Fingerprint: "chrome"}, Transport: node.Transport{Type: "ws", Path: "/vmess", Headers: map[string]string{"Host": "cdn.example"}}},
		{Name: "vless", Protocol: node.ProtocolVLESS, Server: "vless.example", Port: 443, Auth: node.Auth{UUID: "22222222-2222-4222-8222-222222222222", Flow: "xtls-rprx-vision"}, TLS: node.TLS{Enabled: true, ServerName: "vless-sni.example", Reality: &node.Reality{PublicKey: "fake-public-key", ShortID: "0011", SpiderX: "/"}}, Transport: node.Transport{Type: "grpc", ServiceName: "vless-service"}},
		{Name: "trojan", Protocol: node.ProtocolTrojan, Server: "trojan.example", Port: 443, Auth: node.Auth{Password: "fake-trojan-pass"}, TLS: node.TLS{Enabled: true, ServerName: "trojan-sni.example"}, Transport: node.Transport{Type: "h2", Host: "h2.example", Path: "/trojan"}},
		{Name: "hysteria2", Protocol: node.ProtocolHysteria2, Server: "hy.example", Port: 443, Auth: node.Auth{Password: "fake-hy-pass"}, ProtocolOptions: node.ProtocolOptions{Obfs: "salamander", ObfsPassword: "fake-obfs-pass"}},
		{Name: "tuic", Protocol: node.ProtocolTUIC, Server: "tuic.example", Port: 443, Auth: node.Auth{UUID: "33333333-3333-4333-8333-333333333333", Password: "fake-tuic-pass"}, ProtocolOptions: node.ProtocolOptions{CongestionControl: "bbr"}},
		{Name: "http", Protocol: node.ProtocolHTTP, Server: "http.example", Port: 443, Auth: node.Auth{Username: "fake-user", Password: "fake-http-pass"}, TLS: node.TLS{Enabled: true, ServerName: "http-sni.example", Insecure: true, ALPN: []string{"http/1.1"}, Fingerprint: "firefox"}},
	}
	data, err := RenderClash(nodes)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		index int
		key   string
		want  any
	}{
		{0, "plugin", "obfs-local"}, {0, "udp", false}, {1, "cipher", "auto"}, {1, "network", "ws"}, {1, "servername", "vmess-sni.example"}, {1, "skip-cert-verify", true}, {1, "client-fingerprint", "chrome"},
		{2, "flow", "xtls-rprx-vision"}, {2, "network", "grpc"}, {2, "tls", true}, {3, "network", "h2"}, {3, "servername", "trojan-sni.example"}, {3, "tls", nil}, {4, "obfs", "salamander"}, {4, "obfs-password", "fake-obfs-pass"}, {4, "tls", true}, {5, "congestion-controller", "bbr"}, {5, "tls", true}, {6, "servername", "http-sni.example"}, {6, "tls", true}, {6, "skip-cert-verify", true},
	}
	for _, check := range checks {
		if got := document.Proxies[check.index][check.key]; !reflect.DeepEqual(got, check.want) {
			t.Errorf("proxy %d %s = %#v, want %#v", check.index, check.key, got, check.want)
		}
	}
	if got := document.Proxies[0]["plugin-opts"]; !reflect.DeepEqual(got, map[string]any{"mode": "websocket"}) {
		t.Errorf("plugin-opts = %#v, want mapping", got)
	}
	if got := document.Proxies[1]["ws-opts"].(map[string]any)["headers"]; !reflect.DeepEqual(got, map[string]any{"Host": "cdn.example"}) {
		t.Errorf("ws headers = %#v", got)
	}
	if got := document.Proxies[3]["h2-opts"]; !reflect.DeepEqual(got, map[string]any{"host": "h2.example", "path": "/trojan"}) {
		t.Errorf("h2 opts = %#v", got)
	}
}

func TestRenderClashTransportMappings(t *testing.T) {
	base := node.Node{Name: "transport", Protocol: node.ProtocolVMess, Server: "example", Port: 443, Auth: node.Auth{UUID: "11111111-1111-4111-8111-111111111111"}}
	tests := []struct {
		name      string
		transport node.Transport
		keys      []string
	}{
		{"ws", node.Transport{Type: "ws", Path: "/ws", Host: "cdn.example"}, []string{"network", "ws-opts"}},
		{"httpupgrade", node.Transport{Type: "httpupgrade", Path: "/upgrade", Headers: map[string]string{"X-Test": "fake"}}, []string{"network", "ws-opts"}},
		{"h2", node.Transport{Type: "h2", Host: "h2.example", Path: "/h2"}, []string{"network", "h2-opts"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := base
			n.Transport = tt.transport
			data, err := RenderClash([]node.Node{n})
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Proxies []map[string]any `yaml:"proxies"`
			}
			if err := yaml.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			for _, key := range tt.keys {
				if _, ok := doc.Proxies[0][key]; !ok {
					t.Errorf("missing %s", key)
				}
			}
		})
	}
}

func TestRenderClashRoundTrip(t *testing.T) {
	udp := true
	input := []node.Node{
		{Name: "SS", Protocol: node.ProtocolSS, Server: "SS.EXAMPLE", Port: 8388, Auth: node.Auth{Cipher: "AES-128-GCM", Password: "fake-pass"}, ProtocolOptions: node.ProtocolOptions{Plugin: "obfs-local", PluginOpts: `{"mode":"http"}`, UDP: &udp}},
		{Name: "VLESS", Protocol: node.ProtocolVLESS, Server: "VLESS.EXAMPLE", Port: 443, Auth: node.Auth{UUID: "44444444-4444-4444-8444-444444444444", Flow: "xtls-rprx-vision"}, TLS: node.TLS{Enabled: true, ServerName: "sni.example", Reality: &node.Reality{PublicKey: "fake-pk", ShortID: "abcd"}}, Transport: node.Transport{Type: "ws", Path: "/", Headers: map[string]string{"Host": "cdn.example"}}},
		{Name: "HY2", Protocol: node.ProtocolHysteria2, Server: "HY2.EXAMPLE", Port: 443, Auth: node.Auth{Password: "fake-hy-pass"}, ProtocolOptions: node.ProtocolOptions{Obfs: "salamander", ObfsPassword: "fake-obfs"}},
		{Name: "TUIC", Protocol: node.ProtocolTUIC, Server: "TUIC.EXAMPLE", Port: 443, Auth: node.Auth{UUID: "55555555-5555-4555-8555-555555555555", Password: "fake-tuic"}, ProtocolOptions: node.ProtocolOptions{CongestionControl: "cubic"}},
	}
	normalized := make([]node.Node, len(input))
	for i := range input {
		var err error
		normalized[i], err = input[i].Normalize()
		if err != nil {
			t.Fatal(err)
		}
	}
	data, err := RenderClash(input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := parser.NewDefault().ParseText(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, normalized) {
		t.Fatalf("round trip mismatch:\n got  %#v\n want %#v", got, normalized)
	}
}

func TestRenderClashUnrepresentableFields(t *testing.T) {
	valid := node.Node{Name: "bad", Protocol: node.ProtocolVMess, Server: "example", Port: 443, Auth: node.Auth{UUID: "66666666-6666-4666-8666-666666666666", Password: "fake-secret"}}
	tests := []struct {
		name   string
		mutate func(*node.Node)
		want   string
	}{
		{"flow", func(n *node.Node) { n.Auth.Flow = "xtls-rprx-vision" }, "flow"}, {"plugin", func(n *node.Node) { n.ProtocolOptions.Plugin = "obfs-local" }, "plugin"}, {"plugin opts without plugin", func(n *node.Node) {
			n.Protocol = node.ProtocolSS
			n.Auth.Cipher = "aes-128-gcm"
			n.ProtocolOptions.PluginOpts = "mode=http"
		}, "plugin-opts"}, {"obfs", func(n *node.Node) { n.ProtocolOptions.Obfs = "salamander" }, "obfs"}, {"congestion", func(n *node.Node) { n.ProtocolOptions.CongestionControl = "bbr" }, "congestion-controller"}, {"transport on hysteria", func(n *node.Node) {
			n.Protocol = node.ProtocolHysteria2
			n.Auth.Password = "fake-secret"
			n.Transport.Type = "ws"
		}, "transport"}, {"TLS on ss", func(n *node.Node) { n.Protocol = node.ProtocolSS; n.Auth.Cipher = "aes-128-gcm"; n.TLS.Enabled = true }, "TLS"}, {"headers on grpc", func(n *node.Node) {
			n.Transport.Type = "grpc"
			n.Transport.ServiceName = "svc"
			n.Transport.Headers = map[string]string{"X-Test": "fake"}
		}, "headers"}, {"service on ws", func(n *node.Node) { n.Transport.Type = "ws"; n.Transport.ServiceName = "svc" }, "serviceName"}, {"host on tcp", func(n *node.Node) { n.Transport.Type = "tcp"; n.Transport.Host = "fake-host" }, "host"}, {"path on tcp", func(n *node.Node) { n.Transport.Type = "tcp"; n.Transport.Path = "/not-expressible" }, "transport fields"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := valid
			tt.mutate(&n)
			_, err := RenderClash([]node.Node{n})
			if err == nil || !strings.Contains(err.Error(), "node 0") || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want node 0 and %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "fake-secret") || strings.Contains(err.Error(), "fake-host") {
				t.Fatalf("error leaked credential/value: %v", err)
			}
		})
	}
}

func TestRenderClashRejectsSOCKS5AndHTTPTransportFields(t *testing.T) {
	base := node.Node{Name: "proxy", Protocol: node.ProtocolSOCKS5, Server: "proxy.example", Port: 1080, Auth: node.Auth{Username: "fake-user", Password: "fake-pass"}}
	cases := []struct {
		name   string
		mutate func(*node.Node)
		field  string
	}{
		{"socks5 ws transport", func(n *node.Node) { n.Transport.Type = "ws" }, "transport"},
		{"socks5 path", func(n *node.Node) { n.Transport.Path = "/fake-path" }, "transport fields"},
		{"http grpc transport", func(n *node.Node) { n.Protocol = node.ProtocolHTTP; n.Transport.Type = "grpc" }, "transport"},
		{"http host", func(n *node.Node) { n.Protocol = node.ProtocolHTTP; n.Transport.Host = "fake-host" }, "transport fields"},
		{"socks5 TLS", func(n *node.Node) { n.TLS.Enabled = true }, "TLS fields"},
		{"socks5 TLS server name", func(n *node.Node) { n.TLS.ServerName = "fake-sni" }, "TLS fields"},
		{"socks5 TLS reality", func(n *node.Node) { n.TLS.Reality = &node.Reality{PublicKey: "fake-key"} }, "TLS fields"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := base
			tc.mutate(&n)
			_, err := RenderClash([]node.Node{base, n})
			if err == nil || !strings.Contains(err.Error(), "node 1") || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("error = %v, want node 1 and %q", err, tc.field)
			}
			for _, secret := range []string{"fake-user", "fake-pass", "fake-path", "fake-host", "fake-sni", "fake-key"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked %q: %v", secret, err)
				}
			}
		})
	}
}

func TestRenderClashSOCKS5TCPTransportAllowed(t *testing.T) {
	n := node.Node{Name: "socks", Protocol: node.ProtocolSOCKS5, Server: "proxy.example", Port: 1080, Transport: node.Transport{Type: "tcp"}}
	data, err := RenderClash([]node.Node{n})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "type: socks5") {
		t.Fatalf("output does not contain SOCKS5 proxy: %s", data)
	}
}

func TestRenderClashJSONPluginOptsRoundTrip(t *testing.T) {
	value := map[string]any{"mode": "http", "host": "fake.example"}
	encoded, _ := json.Marshal(value)
	n := node.Node{Name: "ss", Protocol: node.ProtocolSS, Server: "example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-pass"}, ProtocolOptions: node.ProtocolOptions{Plugin: "obfs-local", PluginOpts: string(encoded)}}
	data, err := RenderClash([]node.Node{n})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Proxies[0]["plugin-opts"].(map[string]any); !ok {
		t.Fatalf("plugin-opts = %#v, want mapping", doc.Proxies[0]["plugin-opts"])
	}
}

func mappingNodeValue(t *testing.T, mapping *yaml.Node, key string) *yaml.Node {
	t.Helper()
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		t.Fatalf("not a mapping node: %#v", mapping)
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	t.Fatalf("mapping key %q not found", key)
	return nil
}

func mappingNodeKeys(t *testing.T, mapping *yaml.Node) []string {
	t.Helper()
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		t.Fatalf("not a mapping node: %#v", mapping)
	}
	keys := make([]string, 0, len(mapping.Content)/2)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		keys = append(keys, mapping.Content[i].Value)
	}
	return keys
}

func TestRenderClashCanonicalFieldAndNestedOrder(t *testing.T) {
	udp := true
	nodes := []node.Node{
		{
			Name: "vless", Protocol: node.ProtocolVLESS, Server: "vless.example", Port: 443,
			Auth:      node.Auth{UUID: "11111111-1111-4111-8111-111111111111", Flow: "xtls-rprx-vision"},
			TLS:       node.TLS{Enabled: true, ServerName: "sni.example", Insecure: true, ALPN: []string{"h2"}, Fingerprint: "chrome", Reality: &node.Reality{PublicKey: "fake-public-key", ShortID: "0011", SpiderX: "/"}},
			Transport: node.Transport{Type: "ws", Path: "/ws", Host: "cdn.example", Headers: map[string]string{"X-Z": "z", "Host": "cdn.example", "X-A": "a"}},
		},
		{
			Name: "ss", Protocol: node.ProtocolSS, Server: "ss.example", Port: 8388,
			Auth:            node.Auth{Cipher: "aes-128-gcm", Password: "fake-pass"},
			ProtocolOptions: node.ProtocolOptions{Plugin: "obfs-local", PluginOpts: `{"z":{"q":1,"a":2},"a":{"z":true,"b":"yes"}}`, UDP: &udp},
		},
		{
			Name: "tuic", Protocol: node.ProtocolTUIC, Server: "tuic.example", Port: 443,
			Auth:            node.Auth{UUID: "22222222-2222-4222-8222-222222222222", Password: "fake-tuic"},
			ProtocolOptions: node.ProtocolOptions{CongestionControl: "cubic"},
		},
	}
	data, err := RenderClash(nodes)
	if err != nil {
		t.Fatal(err)
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode YAML: %v\n%s", err, data)
	}
	proxies := mappingNodeValue(t, document.Content[0], "proxies")
	want := [][]string{
		{"name", "type", "server", "port", "uuid", "flow", "tls", "servername", "skip-cert-verify", "alpn", "client-fingerprint", "reality-opts", "network", "ws-opts"},
		{"name", "type", "server", "port", "cipher", "password", "plugin", "plugin-opts", "udp"},
		{"name", "type", "server", "port", "uuid", "password", "congestion-controller", "tls"},
	}
	for i, proxy := range proxies.Content {
		if got := mappingNodeKeys(t, proxy); !reflect.DeepEqual(got, want[i]) {
			t.Errorf("proxy %d keys = %#v, want %#v", i, got, want[i])
		}
	}

	vless := proxies.Content[0]
	reality := mappingNodeValue(t, vless, "reality-opts")
	if got := mappingNodeKeys(t, reality); !reflect.DeepEqual(got, []string{"public-key", "short-id", "spider-x"}) {
		t.Errorf("reality-opts keys = %#v", got)
	}
	ws := mappingNodeValue(t, vless, "ws-opts")
	if got := mappingNodeKeys(t, ws); !reflect.DeepEqual(got, []string{"path", "headers"}) {
		t.Errorf("ws-opts keys = %#v", got)
	}
	headers := mappingNodeValue(t, ws, "headers")
	if got := mappingNodeKeys(t, headers); !reflect.DeepEqual(got, []string{"Host", "X-A", "X-Z"}) {
		t.Errorf("headers keys = %#v", got)
	}
	pluginOpts := mappingNodeValue(t, proxies.Content[1], "plugin-opts")
	if got := mappingNodeKeys(t, pluginOpts); !reflect.DeepEqual(got, []string{"a", "z"}) {
		t.Errorf("plugin-opts keys = %#v", got)
	}
	if got := mappingNodeKeys(t, mappingNodeValue(t, pluginOpts, "a")); !reflect.DeepEqual(got, []string{"b", "z"}) {
		t.Errorf("plugin-opts.a keys = %#v", got)
	}
	if got := mappingNodeKeys(t, mappingNodeValue(t, pluginOpts, "z")); !reflect.DeepEqual(got, []string{"a", "q"}) {
		t.Errorf("plugin-opts.z keys = %#v", got)
	}
}

func TestRenderClashDeterministicBytes(t *testing.T) {
	base := func(headers map[string]string, opts string) node.Node {
		return node.Node{
			Name: "deterministic", Protocol: node.ProtocolVMess, Server: "example", Port: 443,
			Auth:            node.Auth{UUID: "11111111-1111-4111-8111-111111111111"},
			Transport:       node.Transport{Type: "ws", Path: "/", Headers: headers},
			ProtocolOptions: node.ProtocolOptions{PluginOpts: opts},
		}
	}
	// The plugin option is intentionally not used on VMess; use a separate SS node below.
	ss := func(opts string) node.Node {
		return node.Node{Name: "deterministic", Protocol: node.ProtocolSS, Server: "example", Port: 8388,
			Auth:            node.Auth{Cipher: "aes-128-gcm", Password: "fake-pass"},
			ProtocolOptions: node.ProtocolOptions{Plugin: "obfs-local", PluginOpts: opts}}
	}
	headersA := map[string]string{"X-Z": "z", "Host": "cdn.example", "X-A": "a"}
	headersB := map[string]string{"X-A": "a", "X-Z": "z", "Host": "cdn.example"}
	vlessA := base(headersA, "")
	vlessB := base(headersB, "")
	ssA := ss(`{"z":{"b":2,"a":1},"a":[{"z":0,"b":1}]}`)
	ssB := ss(`{"a":[{"b":1,"z":0}],"z":{"a":1,"b":2}}`)
	first, err := RenderClash([]node.Node{vlessA, ssA})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		got, err := RenderClash([]node.Node{vlessB, ssB})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, first) {
			t.Fatalf("render %d differs:\nfirst:\n%s\ngot:\n%s", i, first, got)
		}
	}
}

func TestRenderClashSpecialScalarRoundTrip(t *testing.T) {
	longPassword := strings.Repeat("long-secret-", 40)
	udp := false
	nodes := []node.Node{
		{
			Name: "yes", Protocol: node.ProtocolVLESS, Server: "example.invalid", Port: 443,
			Auth:      node.Auth{UUID: "11111111-1111-4111-8111-111111111111"},
			TLS:       node.TLS{ServerName: "a: b # c"},
			Transport: node.Transport{Type: "ws", Path: "/", Headers: map[string]string{"Host": "123", "X-Null": "null", "X-Hash": "a # b"}},
		},
		{
			Name: "password", Protocol: node.ProtocolSS, Server: "ss.example", Port: 8388,
			Auth:            node.Auth{Cipher: "aes-128-gcm", Password: longPassword},
			ProtocolOptions: node.ProtocolOptions{UDP: &udp},
		},
	}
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
	vless := document.Proxies[0]
	checks := map[string]string{"name": "yes", "server": "example.invalid", "servername": "a: b # c"}
	for key, want := range checks {
		got, ok := vless[key].(string)
		if !ok || got != want {
			t.Errorf("%s = %#v, want string %q", key, vless[key], want)
		}
	}
	ws, ok := vless["ws-opts"].(map[string]any)
	if !ok {
		t.Fatalf("ws-opts = %#v", vless["ws-opts"])
	}
	headers, ok := ws["headers"].(map[string]any)
	if !ok {
		t.Fatalf("headers = %#v", ws["headers"])
	}
	for key, want := range map[string]string{"Host": "123", "X-Null": "null", "X-Hash": "a # b"} {
		if got, ok := headers[key].(string); !ok || got != want {
			t.Errorf("header %s = %#v, want string %q", key, headers[key], want)
		}
	}
	if got, ok := document.Proxies[1]["password"].(string); !ok || got != longPassword {
		t.Errorf("password = %#v, want string %q", document.Proxies[1]["password"], longPassword)
	}
	if !bytes.Contains(data, []byte(longPassword)) {
		t.Fatal("long password was folded or otherwise changed in output")
	}
}

func TestRenderClashTextFixture(t *testing.T) {
	udp := false
	n := node.Node{
		Name: "fixture", Protocol: node.ProtocolSS, Server: "ss.example", Port: 8388,
		Auth:            node.Auth{Cipher: "aes-128-gcm", Password: "fake-pass"},
		ProtocolOptions: node.ProtocolOptions{Plugin: "obfs-local", PluginOpts: `{"z":"last","a":{"y":"yes","b":2},"m":["null",true]}`, UDP: &udp},
	}
	data, err := RenderClash([]node.Node{n})
	if err != nil {
		t.Fatal(err)
	}
	const wantPrefix = "proxies:\n  - name: fixture\n    type: ss\n    server: ss.example\n    port: 8388\n    cipher: aes-128-gcm\n    password: fake-pass\n    plugin: obfs-local\n    plugin-opts:\n      a:\n        b: 2\n        y: yes\n      m:\n        - \"null\"\n        - true\n      z: last\n    udp: false\n"
	if !strings.HasPrefix(string(data), wantPrefix) || !strings.Contains(string(data), "proxy-groups:\n") || !strings.Contains(string(data), "rules:\n  - MATCH,PROXY\n") {
		t.Fatalf("fixture mismatch:\nwant proxy prefix and groups/rules\ngot:\n%s", data)
	}
}
