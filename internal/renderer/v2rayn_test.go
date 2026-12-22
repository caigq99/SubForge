package renderer

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
	"github.com/caigq99/SubForge/internal/parser"
)

func v2raynFixtures() []node.Node {
	return []node.Node{
		{Name: "ss / special", Protocol: node.ProtocolSS, Server: "2001:db8::1", Port: 8388, Auth: node.Auth{Cipher: "chacha20-ietf-poly1305", Password: "p@ss:/?#"}, ProtocolOptions: node.ProtocolOptions{Plugin: "obfs-local", PluginOpts: `{"z":true,"a":"x y"}`}},
		{Name: "vmess", Protocol: node.ProtocolVMess, Server: "vm.example", Port: 443, Auth: node.Auth{UUID: "11111111-1111-4111-8111-111111111111", AlterID: 8, Cipher: "auto"}, Transport: node.Transport{Type: "ws", Host: "edge.example", Path: "/a?b"}, TLS: node.TLS{Enabled: true, ServerName: "sni.example", ALPN: []string{"h2", "http/1.1"}, Fingerprint: "chrome"}},
		{Name: "vless", Protocol: node.ProtocolVLESS, Server: "2001:db8::2", Port: 443, Auth: node.Auth{UUID: "22222222-2222-4222-8222-222222222222", Flow: "xtls-rprx-vision"}, Transport: node.Transport{Type: "tcp"}, TLS: node.TLS{Enabled: true, ServerName: "v.example", Fingerprint: "chrome", Reality: &node.Reality{PublicKey: "fake-key", ShortID: "abcd", SpiderX: "/x y"}}},
		{Name: "trojan", Protocol: node.ProtocolTrojan, Server: "tr.example", Port: 443, Auth: node.Auth{Password: "t: p@ss"}, Transport: node.Transport{Type: "ws", Host: "web.example", Path: "/ws?x"}, TLS: node.TLS{Enabled: true, ServerName: "tr.example", Insecure: true, ALPN: []string{"h2"}, Fingerprint: "firefox"}},
		{Name: "hy2", Protocol: node.ProtocolHysteria2, Server: "hy.example", Port: 443, Auth: node.Auth{Password: "hy pass"}, TLS: node.TLS{Enabled: true, ServerName: "hy.example", Insecure: true, ALPN: []string{"h3"}}, ProtocolOptions: node.ProtocolOptions{Obfs: "salamander", ObfsPassword: "obfs secret"}},
		{Name: "tuic", Protocol: node.ProtocolTUIC, Server: "tuic.example", Port: 443, Auth: node.Auth{UUID: "33333333-3333-4333-8333-333333333333", Password: "tuic pass"}, TLS: node.TLS{Enabled: true, ServerName: "tuic.example", ALPN: []string{"h3"}}, ProtocolOptions: node.ProtocolOptions{CongestionControl: "bbr"}},
		{Name: "socks", Protocol: node.ProtocolSOCKS5, Server: "proxy.example", Port: 1080, Auth: node.Auth{Username: "alice name", Password: "sock@pass"}},
		{Name: "http", Protocol: node.ProtocolHTTP, Server: "proxy.example", Port: 8443, Auth: node.Auth{Username: "bob", Password: "http pass"}, TLS: node.TLS{Enabled: true, ServerName: "proxy.example", Insecure: true}},
	}
}

func TestRenderV2rayNLinksRoundTrip(t *testing.T) {
	input := v2raynFixtures()
	links, err := RenderV2rayNLinks(input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := parser.NewDefault().ParseURIs(links)
	if err != nil {
		t.Fatalf("parse rendered links: %v\n%v", err, links)
	}
	for i := range input {
		want, err := input[i].Normalize()
		if err != nil {
			t.Fatal(err)
		}
		if want.Protocol == node.ProtocolSS && strings.HasPrefix(strings.TrimSpace(want.ProtocolOptions.PluginOpts), "{") {
			want.ProtocolOptions.PluginOpts = "a=x y;z=true"
		}
		if !reflect.DeepEqual(got[i], want) {
			t.Errorf("node %d round trip mismatch\n got: %#v\nwant: %#v\nlink: %s", i, got[i], want, links[i])
		}
	}
}

func TestRenderV2rayNBase64RoundTrips(t *testing.T) {
	links, err := RenderV2rayNLinks(v2raynFixtures())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := RenderV2rayN(v2raynFixtures())
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeV2rayN(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, links) {
		t.Fatalf("decoded links differ from renderer links")
	}
	parsed, err := parser.NewDefault().ParseText(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	want, err := parser.NewDefault().ParseURIs(links)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("parsed Base64 nodes differ from parsed links")
	}
}

func TestDecodeV2rayNVariantsAndEmpty(t *testing.T) {
	if got, err := DecodeV2rayN(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty bytes = %#v, %v", got, err)
	}
	if got, err := DecodeV2rayN([]byte(" \r\n\t")); err != nil || len(got) != 0 {
		t.Fatalf("whitespace = %#v, %v", got, err)
	}
	plain := "https://example.invalid/?q=🌐\r\n\n  socks5://proxy.invalid:1080  \r\n"
	for _, tc := range []struct {
		name string
		data string
	}{
		{"standard padded with whitespace", " \n" + base64.StdEncoding.EncodeToString([]byte(plain))[:8] + " \t" + base64.StdEncoding.EncodeToString([]byte(plain))[8:] + "\r\n"},
		{"standard unpadded", strings.TrimRight(base64.StdEncoding.EncodeToString([]byte(plain)), "=")},
		{"url-safe unpadded", strings.TrimRight(base64.URLEncoding.EncodeToString([]byte(plain)), "=")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeV2rayN([]byte(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"https://example.invalid/?q=🌐", "socks5://proxy.invalid:1080"}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestDecodeV2rayNErrorsDoNotLeakInput(t *testing.T) {
	for _, input := range []string{"secret-not-base64!", base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe})} {
		_, err := DecodeV2rayN([]byte(input))
		if err == nil || strings.Contains(err.Error(), input) {
			t.Fatalf("DecodeV2rayN(%q) error = %v", input, err)
		}
	}
}

func TestEncodeV2rayNLinksPropertyRoundTrip(t *testing.T) {
	state := uint32(0x5eed1234)
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789:/?#%+_-"
	for sample := 0; sample < 100; sample++ {
		count := int(state%80) + 1
		links := make([]string, count)
		for i := range links {
			length := int(state%120) + 1
			var b strings.Builder
			for j := 0; j < length; j++ {
				state = state*1664525 + 1013904223
				b.WriteByte(alphabet[int(state)%len(alphabet)])
			}
			links[i] = b.String()
		}
		got, err := DecodeV2rayN(encodeV2rayNLinks(links))
		if err != nil || !reflect.DeepEqual(got, links) {
			t.Fatalf("sample %d round trip failed: err=%v", sample, err)
		}
	}
}

func TestRenderV2rayNLinkStructure(t *testing.T) {
	links, err := RenderV2rayNLinks(v2raynFixtures())
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 8 {
		t.Fatalf("got %d links", len(links))
	}
	ss, err := url.Parse(links[0])
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(ss.User.Username())
	if err != nil || string(decoded) != "chacha20-ietf-poly1305:p@ss:/?#" {
		t.Fatalf("SS userinfo decode: %q, %v", decoded, err)
	}
	if ss.Query().Get("plugin") != "obfs-local;a=x y;z=true" {
		t.Fatalf("plugin = %q", ss.Query().Get("plugin"))
	}
	vmess := strings.TrimPrefix(strings.SplitN(links[1], "#", 2)[0], "vmess://")
	data, err := base64.StdEncoding.DecodeString(vmess)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"v": "2", "ps": "vmess", "add": "vm.example", "port": float64(443), "id": "11111111-1111-4111-8111-111111111111", "aid": float64(8), "scy": "auto", "net": "ws", "host": "edge.example", "path": "/a?b", "tls": "tls", "sni": "sni.example", "alpn": "h2,http/1.1", "fp": "chrome"} {
		if fields[key] != want {
			t.Errorf("vmess %s = %#v, want %#v", key, fields[key], want)
		}
	}
	if !strings.Contains(links[0], "[2001:db8::1]:8388") || !strings.Contains(links[2], "[2001:db8::2]:443") {
		t.Fatal("IPv6 host is not bracketed")
	}
}

func TestRenderV2rayNOrderingEmptyAndDeterministic(t *testing.T) {
	empty, err := RenderV2rayNLinks(nil)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v, %v", empty, err)
	}
	input := v2raynFixtures()
	a, err := RenderV2rayNLinks(input)
	if err != nil {
		t.Fatal(err)
	}
	b, err := RenderV2rayNLinks(input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("output is not deterministic")
	}
	for i, link := range a {
		name := input[i].Name
		if strings.HasPrefix(link, "vmess://") {
			u, _ := url.Parse(link)
			name = u.Fragment
		} else {
			u, _ := url.Parse(link)
			name = u.Fragment
		}
		if name != input[i].Name {
			t.Errorf("index %d name=%q", i, name)
		}
	}
}

func TestRenderV2rayNRejectsUnrepresentableFieldsWithoutSecrets(t *testing.T) {
	base := v2raynFixtures()[0]
	cases := []struct {
		name   string
		mutate func(*node.Node)
	}{
		{"udp on non-SS", func(n *node.Node) {
			v := true
			n.Protocol = node.ProtocolVLESS
			n.Auth.UUID = "11111111-1111-4111-8111-111111111111"
			n.ProtocolOptions.UDP = &v
		}},
		{"flow on non-vless", func(n *node.Node) { n.Auth.Flow = "sensitive-flow" }},
		{"plugin on non-ss", func(n *node.Node) {
			n.Protocol = node.ProtocolTrojan
			n.Auth.Password = "sensitive-password"
			n.ProtocolOptions.Plugin = "plugin-secret"
		}},
		{"obfs on non-hysteria2", func(n *node.Node) {
			n.Protocol = node.ProtocolTrojan
			n.Auth.Password = "sensitive-password"
			n.ProtocolOptions.Obfs = "salamander"
		}},
		{"congestion on non-tuic", func(n *node.Node) {
			n.Protocol = node.ProtocolTrojan
			n.Auth.Password = "sensitive-password"
			n.ProtocolOptions.CongestionControl = "secret-congestion"
		}},
		{"transport", func(n *node.Node) { n.Transport.Type = "ws" }},
		{"TLS on ss", func(n *node.Node) { n.TLS.Enabled = true }},
		{"ws headers", func(n *node.Node) {
			n.Transport.Type = "ws"
			n.Transport.Headers = map[string]string{"X-Secret": "secret-header"}
		}},
		{"h2 headers", func(n *node.Node) {
			n.Protocol = node.ProtocolVLESS
			n.Auth.UUID = "22222222-2222-4222-8222-222222222222"
			n.Transport.Type = "h2"
			n.Transport.Headers = map[string]string{"X-Secret": "secret-header"}
		}},
		{"vmess grpc path", func(n *node.Node) {
			n.Protocol = node.ProtocolVMess
			n.Auth.UUID = "11111111-1111-4111-8111-111111111111"
			n.Auth.Cipher = "auto"
			n.Transport = node.Transport{Type: "grpc", Path: "/secret-path", ServiceName: "svc"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := base
			tc.mutate(&n)
			_, err := RenderV2rayNLinks([]node.Node{v2raynFixtures()[0], n})
			if err == nil || !strings.Contains(err.Error(), "node 1") {
				t.Fatalf("error = %v", err)
			}
			for _, secret := range []string{"sensitive-password", "plugin-secret", "secret-congestion", "secret-header", "secret-path", "p@ss"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked %q: %v", secret, err)
				}
			}
		})
	}
}
