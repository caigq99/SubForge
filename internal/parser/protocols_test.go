package parser

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func TestDefaultProtocolFixtures(t *testing.T) {
	vmessJSON := `{"ps":"VMess Name","add":"vmess.example.invalid","port":"443","id":"123e4567-e89b-12d3-a456-426614174000","aid":0,"scy":"auto","net":"ws","host":"cdn.example.invalid","path":"/v","tls":"tls","sni":"sni.example.invalid","alpn":"h2,http/1.1","fp":"chrome"}`
	vmess := "vmess://" + base64.RawURLEncoding.EncodeToString([]byte(vmessJSON))
	ssUser := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:fake-ss-pass"))
	ssLegacy := base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:fake-pass@ss.example.invalid:8388"))
	tests := []struct {
		name string
		uri  string
		want func(*testing.T, node.Node)
	}{
		{"ss sip002", "ss://" + ssUser + "@ss.example.invalid:8388?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dcdn.example.invalid#SS%20Name", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolSS, "ss.example.invalid", 8388, "SS Name")
			if n.Auth.Cipher != "aes-256-gcm" || n.Auth.Password != "fake-ss-pass" || n.ProtocolOptions.Plugin != "obfs-local" || n.ProtocolOptions.PluginOpts != "obfs=http;obfs-host=cdn.example.invalid" {
				t.Fatalf("SS mapping: %#v", n)
			}
		}},
		{"ss legacy", "ss://" + ssLegacy + "#Legacy", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolSS, "ss.example.invalid", 8388, "Legacy")
			if n.Auth.Cipher != "aes-128-gcm" || n.Auth.Password != "fake-pass" {
				t.Fatalf("legacy SS auth: %#v", n.Auth)
			}
		}},
		{"vmess", vmess, func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolVMess, "vmess.example.invalid", 443, "VMess Name")
			if n.Auth.UUID == "" || n.Transport.Type != "ws" || n.Transport.Path != "/v" || n.Transport.Host != "cdn.example.invalid" || !n.TLS.Enabled || n.TLS.ServerName != "sni.example.invalid" || len(n.TLS.ALPN) != 2 {
				t.Fatalf("VMess mapping: %#v", n)
			}
		}},
		{"vless reality", "vless://123e4567-e89b-12d3-a456-426614174000@vless.example.invalid:8443?encryption=none&security=reality&flow=xtls-rprx-vision&type=grpc&serviceName=api&sni=real.example.invalid&alpn=h2%2Chttp%2F1.1&pbk=fake-public-key&sid=fake-sid&spx=%2F#VLESS", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolVLESS, "vless.example.invalid", 8443, "VLESS")
			if n.TLS.Reality == nil || n.TLS.Reality.PublicKey != "fake-public-key" || n.Transport.Type != "grpc" || n.Transport.ServiceName != "api" {
				t.Fatalf("VLESS mapping: %#v", n)
			}
		}},
		{"trojan", "trojan://fake-trojan-pass@trojan.example.invalid?peer=peer.example.invalid&allowInsecure=1&type=ws&path=%2Fws&host=cdn.example.invalid", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolTrojan, "trojan.example.invalid", 443, "trojan.example.invalid:443")
			if !n.TLS.Enabled || !n.TLS.Insecure || n.TLS.ServerName != "peer.example.invalid" || n.Transport.Type != "ws" {
				t.Fatalf("Trojan mapping: %#v", n)
			}
		}},
		{"hysteria2", "hy2://user%3Afake-hy2-pass@hy2.example.invalid:443?sni=hy2-sni.example.invalid&obfs=salamander&obfs-password=fake-obfs&pinSHA256=fake-pin&alpn=h3%2Chq-29#Hy2", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolHysteria2, "hy2.example.invalid", 443, "Hy2")
			if n.Auth.Password != "user:fake-hy2-pass" || n.ProtocolOptions.Obfs != "salamander" || n.Extensions["pinSHA256"] == nil {
				t.Fatalf("Hy2 mapping: %#v", n)
			}
		}},
		{"tuic", "tuic://123e4567-e89b-12d3-a456-426614174000:fake-tuic-pass@tuic.example.invalid:443?congestion_control=bbr&udp_relay_mode=native&allow_insecure=1&alpn=h3%2Chq-29#TUIC", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolTUIC, "tuic.example.invalid", 443, "TUIC")
			if n.Auth.Password != "fake-tuic-pass" || n.ProtocolOptions.CongestionControl != "bbr" || n.Extensions["udp_relay_mode"] == nil || !n.TLS.Insecure {
				t.Fatalf("TUIC mapping: %#v", n)
			}
		}},
		{"socks alias", "socks://fake-user:fake-pass@[2001:db8::1]#SOCKS", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolSOCKS5, "2001:db8::1", 1080, "SOCKS")
			if n.Auth.Username != "fake-user" || n.Auth.Password != "fake-pass" {
				t.Fatalf("SOCKS auth: %#v", n.Auth)
			}
		}},
		{"https", "https://fake-user:fake-pass@[2001:db8::2]#HTTPS", func(t *testing.T, n node.Node) {
			assertNode(t, n, node.ProtocolHTTP, "2001:db8::2", 443, "HTTPS")
			if !n.TLS.Enabled || n.Extensions["tls"] != nil {
				t.Fatalf("HTTPS TLS mapping: %#v", n)
			}
		}},
		{"https TLS options", "https://fake-user:fake-pass@proxy.example.invalid?sni=tls.example.invalid&allowInsecure=1", func(t *testing.T, n node.Node) {
			if !n.TLS.Enabled || n.TLS.ServerName != "tls.example.invalid" || !n.TLS.Insecure {
				t.Fatalf("HTTPS TLS options: %#v", n.TLS)
			}
		}},
	}
	p := NewDefault()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := p.ParseURI(tt.uri)
			if err != nil {
				t.Fatal(err)
			}
			tt.want(t, got)
		})
	}
}

func TestDefaultProtocolInvalidInputs(t *testing.T) {
	p := NewDefault()
	cases := []string{
		"ss://bad", "vmess://not-base64", "vless://fake@host.example.invalid:443", "trojan://@host.example.invalid:443",
		"hy2://@host.example.invalid:443", "tuic://123e4567-e89b-12d3-a456-426614174000@host.example.invalid:443",
		"socks5://host.example.invalid:70000", "http://:80", "vless://123e4567-e89b-12d3-a456-426614174000@host.example.invalid:0",
	}
	for _, input := range cases {
		if _, err := p.ParseURI(input); err == nil {
			t.Errorf("%s succeeded", input)
		}
	}
}

func TestVMessNumericPortAndSSRawPlugin(t *testing.T) {
	p := NewDefault()
	vmessJSON := `{"ps":"numeric","add":"vmess.example.invalid","port":8443,"id":"123e4567-e89b-12d3-a456-426614174000","aid":0,"net":"tcp"}`
	got, err := p.ParseURI("vmess://" + base64.RawStdEncoding.EncodeToString([]byte(vmessJSON)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Port != 8443 {
		t.Fatalf("VMess numeric port = %d, want 8443", got.Port)
	}
	ssUser := base64.RawStdEncoding.EncodeToString([]byte("aes-128-gcm:fake-pass"))
	got, err = p.ParseURI("ss://" + ssUser + "@ss.example.invalid:8388?plugin=obfs-local;obfs=http;obfs-host=cdn.example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	if got.ProtocolOptions.Plugin != "obfs-local" || got.ProtocolOptions.PluginOpts != "obfs=http;obfs-host=cdn.example.invalid" {
		t.Fatalf("raw SS plugin = %#v", got.ProtocolOptions)
	}
}

func TestSSBase64Variants(t *testing.T) {
	p := NewDefault()
	plain := []byte("chacha20-ietf-poly1305:fake-password")
	variants := []string{base64.StdEncoding.EncodeToString(plain), base64.RawStdEncoding.EncodeToString(plain), base64.URLEncoding.EncodeToString(plain), base64.RawURLEncoding.EncodeToString(plain)}
	for _, encoded := range variants {
		got, err := p.ParseURI("ss://" + encoded + "@example.invalid:443#x")
		if err != nil {
			t.Fatalf("%q: %v", encoded, err)
		}
		if got.Auth.Cipher != "chacha20-ietf-poly1305" {
			t.Fatalf("%q: %#v", encoded, got.Auth)
		}
	}
}

func FuzzParseURI(f *testing.F) {
	f.Add("http://example.invalid")
	f.Add("ss://YWVzLTEyOC1nY206ZmFrZS1wYXNz@example.invalid:8388#fake")
	f.Add("vless://123e4567-e89b-12d3-a456-426614174000@example.invalid:443?security=reality&pbk=fake-key")
	f.Add("not a URI with fake-password")
	p := NewDefault()
	f.Fuzz(func(t *testing.T, input string) {
		_, err := p.ParseURI(input)
		if err != nil && strings.Contains(err.Error(), "fake-password") {
			t.Fatalf("credential leaked: %q", err)
		}
	})
}

func assertNode(t *testing.T, got node.Node, protocol node.Protocol, server string, port int, name string) {
	t.Helper()
	if got.Protocol != protocol || got.Server != server || got.Port != port || got.Name != name {
		t.Fatalf("node = %#v, want %s %s:%d %q", got, protocol, server, port, name)
	}
}

func TestVMessTruncatedHashTailAndExtraPadding(t *testing.T) {
	p := NewDefault()
	jsonPayload := `{"ps":"fixture","add":"vmess.example.invalid","port":443,"id":"123e4567-e89b-12d3-a456-426614174000","aid":0,"scy":"auto","net":"tcp","sni"#ignored-binary-tail}`
	encoded := base64.StdEncoding.EncodeToString([]byte(jsonPayload))
	got, err := p.ParseURI("vmess://" + encoded + "=")
	if err != nil {
		t.Fatal(err)
	}
	if got.Protocol != node.ProtocolVMess || got.Server != "vmess.example.invalid" || got.Port != 443 {
		t.Fatalf("parsed VMess = %#v", got)
	}
}
