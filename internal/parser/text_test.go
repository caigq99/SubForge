package parser

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func TestParseTextPlainAndBase64URILists(t *testing.T) {
	p := NewDefault()
	uri := "http://fake-user:fake-pass@proxy.example.invalid:8080#Plain"
	plain, err := p.ParseText("\r\n  " + uri + "  \r\n\n")
	if err != nil || len(plain) != 1 || plain[0].Name != "Plain" {
		t.Fatalf("plain = %#v, err = %v", plain, err)
	}
	payload := "ss://YWVzLTEyOC1nY206ZmFrZS1wYXNz@ss.example.invalid:8388#One\n" +
		"vless://123e4567-e89b-12d3-a456-426614174000@vless.example.invalid:443#Two"
	for _, encoded := range []string{
		base64.StdEncoding.EncodeToString([]byte(payload)),
		base64.RawStdEncoding.EncodeToString([]byte(payload)),
		base64.URLEncoding.EncodeToString([]byte(payload)),
		base64.RawURLEncoding.EncodeToString([]byte(payload)),
	} {
		withWhitespace := encoded[:len(encoded)/2] + "\n  " + encoded[len(encoded)/2:]
		got, err := p.ParseText(withWhitespace)
		if err != nil || len(got) != 2 || got[0].Protocol != node.ProtocolSS || got[1].Protocol != node.ProtocolVLESS {
			t.Fatalf("encoded %q: got %#v, err %v", encoded, got, err)
		}
	}
}

func TestParseTextBadLineLocationAndNoCredentialLeak(t *testing.T) {
	p := NewDefault()
	const secret = "FAKE-TEXT-SECRET"
	_, err := p.ParseText("http://proxy.example.invalid:80\nunknown://user:" + secret + "@bad.example.invalid:8388\n")
	if err == nil {
		t.Fatal("ParseText succeeded")
	}
	var textErr *TextError
	if !errors.As(err, &textErr) || textErr.Line != 2 {
		t.Fatalf("error = %T %v, want line 2", err, err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "user:") {
		t.Fatalf("credential leaked: %q", err)
	}
}

func TestParseTextEmpty(t *testing.T) {
	_, err := NewDefault().ParseText(" \r\n\t ")
	if !errors.Is(err, ErrEmptyText) {
		t.Fatalf("err = %v, want ErrEmptyText", err)
	}
}

func TestParseTextSIP008(t *testing.T) {
	p := NewDefault()
	for _, input := range []string{
		`{"servers":[{"server":"sip.example.invalid","server_port":"8388","password":"fake-sip-pass","method":"chacha20-ietf-poly1305","remarks":"SIP","plugin":"obfs-local","plugin_opts":"obfs=http"}]}`,
		`[{"server":"sip-array.example.invalid","server_port":443,"password":"fake-sip-pass","method":"aes-128-gcm","remarks":"Array"}]`,
	} {
		got, err := p.ParseText(input)
		if err != nil || len(got) != 1 || got[0].Protocol != node.ProtocolSS {
			t.Fatalf("got %#v, err %v", got, err)
		}
		if got[0].Auth.Password != "fake-sip-pass" || got[0].Auth.Cipher == "" {
			t.Fatalf("SIP node = %#v", got[0])
		}
	}
	_, err := p.ParseText(`{"servers":[{"server":"sip.example.invalid","server_port":443,"password":"fake-entry-secret"}]}`)
	if err == nil || !strings.Contains(err.Error(), "entry 0") || strings.Contains(err.Error(), "fake-entry-secret") {
		t.Fatalf("bad SIP error = %v", err)
	}
}

func TestParseTextClashYAML(t *testing.T) {
	input := `proxies:
  - name: SS
    type: ss
    server: ss.example.invalid
    port: 8388
    cipher: aes-256-gcm
    password: fake-ss-pass
    plugin: obfs-local
    plugin-opts:
      mode: http
  - name: VMess WS
    type: vmess
    server: vmess.example.invalid
    port: "443"
    uuid: 123e4567-e89b-12d3-a456-426614174000
    alterId: 0
    cipher: auto
    network: ws
    tls: true
    servername: vmess-sni.example.invalid
    ws-opts:
      path: /vmess
      headers:
        Host: cdn.example.invalid
  - name: VLESS Reality
    type: vless
    server: vless.example.invalid
    port: 443
    uuid: 123e4567-e89b-12d3-a456-426614174000
    flow: xtls-rprx-vision
    network: grpc
    tls: true
    reality-opts:
      public-key: fake-public-key
      short-id: "0011"
    grpc-opts:
      grpc-service-name: vless-service
    client-fingerprint: chrome
  - name: Trojan
    type: trojan
    server: trojan.example.invalid
    port: 443
    password: fake-trojan-pass
    sni: trojan-sni.example.invalid
    skip-cert-verify: true
    network: ws
    ws-opts:
      path: /trojan
  - name: Hysteria
    type: hy2
    server: hy2.example.invalid
    port: 443
    password: fake-hy2-pass
    obfs: salamander
    obfs-password: fake-obfs-pass
  - name: TUIC
    type: tuic
    server: tuic.example.invalid
    port: 443
    uuid: 123e4567-e89b-12d3-a456-426614174000
    password: fake-tuic-pass
    congestion-controller: bbr
  - name: SOCKS
    type: socks
    server: socks.example.invalid
    port: 1080
    username: fake-user
    password: fake-pass
  - name: HTTPS
    type: http
    server: http.example.invalid
    port: 443
    tls: true
    skip-cert-verify: true
    username: fake-user
    password: fake-pass
`
	got, err := NewDefault().ParseText(input)
	if err != nil || len(got) != 8 {
		t.Fatalf("got %d nodes %#v, err %v", len(got), got, err)
	}
	if got[0].ProtocolOptions.PluginOpts != `{"mode":"http"}` {
		t.Fatalf("plugin opts = %q", got[0].ProtocolOptions.PluginOpts)
	}
	if got[1].Transport.Type != "ws" || got[1].Transport.Path != "/vmess" || got[1].Transport.Headers["Host"] != "cdn.example.invalid" {
		t.Fatalf("VMess = %#v", got[1])
	}
	if got[2].TLS.Reality == nil || got[2].Transport.ServiceName != "vless-service" || got[2].TLS.Fingerprint != "chrome" {
		t.Fatalf("VLESS = %#v", got[2])
	}
	if got[3].TLS.ServerName != "trojan-sni.example.invalid" || !got[3].TLS.Insecure {
		t.Fatalf("Trojan = %#v", got[3])
	}
	if got[4].Protocol != node.ProtocolHysteria2 || got[5].ProtocolOptions.CongestionControl != "bbr" || got[6].Protocol != node.ProtocolSOCKS5 {
		t.Fatalf("aliases = %#v", got)
	}
	if got[7].Protocol != node.ProtocolHTTP || !got[7].TLS.Enabled || !got[7].TLS.Insecure {
		t.Fatalf("HTTP TLS = %#v", got[7])
	}
}

func TestParseTextDetectionPrecedenceAndStructuredErrors(t *testing.T) {
	p := NewDefault()
	// A top-level proxies key wins over URI-list fallback and is parsed as Clash.
	got, err := p.ParseText("proxies:\n  - name: YAML\n    type: http\n    server: yaml.example.invalid\n    port: 80\nplain: ignored\n")
	if err != nil || len(got) != 1 || got[0].Name != "YAML" {
		t.Fatalf("YAML precedence: %#v, %v", got, err)
	}
	_, err = p.ParseText("proxies:\n  - name: Bad\n    type: unknown\n    server: secret.example.invalid\n    port: 80\n")
	if err == nil || !strings.Contains(err.Error(), "entry 0") || strings.Contains(err.Error(), "secret.example.invalid") {
		t.Fatalf("bad YAML error = %v", err)
	}
	_, err = p.ParseText(`{"servers":[{"server":"sip.example.invalid","server_port":443,"password":"fake-pass","method":"aes-128-gcm"}]}`)
	if err != nil {
		t.Fatalf("SIP precedence: %v", err)
	}
}
