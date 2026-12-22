package renderer

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/caigq99/SubForge/internal/node"
)

// RenderV2rayNLinks renders one standard share URI per node, preserving input order.
// An empty input returns a non-nil empty slice.
func RenderV2rayNLinks(nodes []node.Node) ([]string, error) {
	links := make([]string, 0, len(nodes))
	for i, original := range nodes {
		if err := validateClashFields(original); err != nil {
			return nil, fmt.Errorf("node %d: %w", i, err)
		}
		if err := validateV2rayNFields(original); err != nil {
			return nil, fmt.Errorf("node %d: %w", i, err)
		}
		n, err := original.Normalize()
		if err != nil {
			return nil, fmt.Errorf("node %d: invalid node", i)
		}
		link, err := v2raynLink(n)
		if err != nil {
			return nil, fmt.Errorf("node %d: %w", i, err)
		}
		links = append(links, link)
	}
	return links, nil
}

// RenderV2rayN renders links as a standard padded Base64 subscription.
func RenderV2rayN(nodes []node.Node) ([]byte, error) {
	links, err := RenderV2rayNLinks(nodes)
	if err != nil {
		return nil, err
	}
	return encodeV2rayNLinks(links), nil
}

func encodeV2rayNLinks(links []string) []byte {
	if len(links) == 0 {
		return []byte{}
	}
	return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n"))))
}

// DecodeV2rayN decodes a Base64 subscription and returns its non-empty URI lines.
func DecodeV2rayN(data []byte) ([]string, error) {
	if len(data) == 0 || strings.TrimSpace(string(data)) == "" {
		return []string{}, nil
	}
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, string(data))
	var decoded []byte
	var err error
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err = encoding.DecodeString(compact)
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("invalid V2rayN Base64 data")
	}
	if !utf8.Valid(decoded) {
		return nil, fmt.Errorf("V2rayN Base64 data does not decode to valid UTF-8")
	}
	lines := strings.Split(string(decoded), "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line != "" {
			result = append(result, line)
		}
	}
	return result, nil
}

func validateV2rayNFields(n node.Node) error {
	bad := func(field string) error { return fmt.Errorf("%s cannot be represented for %s", field, n.Protocol) }
	if n.ProtocolOptions.UDP != nil && n.Protocol != node.ProtocolSS {
		return bad("udp")
	}
	if n.Protocol == node.ProtocolSS || n.Protocol == node.ProtocolHysteria2 || n.Protocol == node.ProtocolTUIC || n.Protocol == node.ProtocolSOCKS5 || n.Protocol == node.ProtocolHTTP {
		if n.Transport.Type != "" && !strings.EqualFold(strings.TrimSpace(n.Transport.Type), "tcp") {
			return bad("transport")
		}
	}
	if (n.Protocol == node.ProtocolSOCKS5 || n.Protocol == node.ProtocolHTTP) && (n.Transport.Path != "" || n.Transport.Host != "" || n.Transport.ServiceName != "" || len(n.Transport.Headers) != 0) {
		return bad("transport fields")
	}
	if n.Protocol == node.ProtocolSOCKS5 && (n.TLS.Enabled || n.TLS.ServerName != "" || n.TLS.Insecure || len(n.TLS.ALPN) != 0 || n.TLS.Fingerprint != "" || n.TLS.Reality != nil) {
		return bad("TLS fields")
	}
	if n.Protocol == node.ProtocolHTTP && (len(n.TLS.ALPN) != 0 || n.TLS.Fingerprint != "" || n.TLS.Reality != nil) {
		return bad("TLS fields")
	}
	if n.Protocol == node.ProtocolVMess && (n.TLS.Insecure || n.TLS.Reality != nil) {
		return bad("TLS fields")
	}
	if n.Protocol == node.ProtocolVLESS && n.TLS.Insecure && !n.TLS.Enabled {
		return bad("TLS fields")
	}
	if n.Transport.Type == "ws" || n.Transport.Type == "httpupgrade" {
		for key := range n.Transport.Headers {
			if !strings.EqualFold(key, "Host") {
				return bad("headers")
			}
		}
	}
	if n.Transport.Type == "grpc" && len(n.Transport.Headers) != 0 {
		return bad("headers")
	}
	if n.Transport.Type == "h2" && (len(n.Transport.Headers) != 0 || n.Transport.ServiceName != "") {
		return bad("h2 fields")
	}
	return nil
}

func onlyHostHeader(headers map[string]string) bool {
	for key := range headers {
		if !strings.EqualFold(key, "Host") {
			return false
		}
	}
	return true
}

func transportHost(transport node.Transport) string {
	if transport.Host != "" {
		return transport.Host
	}
	for key, value := range transport.Headers {
		if strings.EqualFold(key, "Host") {
			return value
		}
	}
	return ""
}

func v2raynLink(n node.Node) (string, error) {
	bad := func(field string) (string, error) {
		return "", fmt.Errorf("%s cannot be represented for %s", field, n.Protocol)
	}
	host := net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
	q := make(url.Values)
	var u url.URL
	u.Host = host
	set := func(key, value string) {
		if value != "" {
			q.Set(key, value)
		}
	}
	setTLS := func() {
		set("sni", n.TLS.ServerName)
		set("fp", n.TLS.Fingerprint)
		if len(n.TLS.ALPN) > 0 {
			set("alpn", strings.Join(n.TLS.ALPN, ","))
		}
	}
	switch n.Protocol {
	case node.ProtocolSS:
		if n.Transport.Type != "tcp" {
			return bad("transport")
		}
		userinfo := base64.RawURLEncoding.EncodeToString([]byte(n.Auth.Cipher + ":" + n.Auth.Password))
		u.Scheme = "ss"
		u.User = url.User(userinfo)
		if n.ProtocolOptions.Plugin != "" {
			q.Set("plugin", pluginText(n.ProtocolOptions.Plugin, n.ProtocolOptions.PluginOpts))
			u.Path = "/"
		}
		if n.ProtocolOptions.UDP != nil {
			q.Set("udp", map[bool]string{true: "1", false: "0"}[*n.ProtocolOptions.UDP])
		}

	case node.ProtocolVMess:
		if n.Auth.Flow != "" {
			return bad("flow")
		}
		if n.Transport.Type != "tcp" && n.Transport.Type != "ws" && n.Transport.Type != "grpc" && n.Transport.Type != "h2" {
			return bad("transport")
		}
		if !onlyHostHeader(n.Transport.Headers) {
			return bad("headers")
		}
		if n.Transport.Type == "grpc" && n.Transport.Path != "" {
			return bad("grpc path")
		}
		payload := struct {
			V    string  `json:"v"`
			PS   string  `json:"ps"`
			Add  string  `json:"add"`
			Port int     `json:"port"`
			ID   string  `json:"id"`
			AID  int     `json:"aid"`
			Scy  string  `json:"scy"`
			Net  string  `json:"net"`
			Type *string `json:"type,omitempty"`
			Host string  `json:"host,omitempty"`
			Path string  `json:"path,omitempty"`
			TLS  string  `json:"tls"`
			SNI  string  `json:"sni,omitempty"`
			ALPN string  `json:"alpn,omitempty"`
			FP   string  `json:"fp,omitempty"`
		}{"2", n.Name, n.Server, n.Port, n.Auth.UUID, n.Auth.AlterID, n.Auth.Cipher, n.Transport.Type, nil, transportHost(n.Transport), n.Transport.Path, map[bool]string{true: "tls", false: "none"}[n.TLS.Enabled], n.TLS.ServerName, strings.Join(n.TLS.ALPN, ","), n.TLS.Fingerprint}
		if n.Transport.Type == "grpc" {
			payload.Path = n.Transport.ServiceName
			grpcType := "gun"
			payload.Type = &grpcType
		}
		data, _ := json.Marshal(payload)
		fragment := (&url.URL{Fragment: n.Name}).EscapedFragment()
		return "vmess://" + base64.StdEncoding.EncodeToString(data) + "#" + fragment, nil
	case node.ProtocolVLESS:
		u.Scheme = "vless"
		u.User = url.User(n.Auth.UUID)
		security := "none"
		if n.TLS.Reality != nil {
			security = "reality"
		} else if n.TLS.Enabled {
			security = "tls"
		}
		q.Set("security", security)
		set("type", n.Transport.Type)
		set("flow", n.Auth.Flow)
		set("host", transportHost(n.Transport))
		set("path", n.Transport.Path)
		set("serviceName", n.Transport.ServiceName)
		setTLS()
		if n.TLS.Reality != nil {
			set("pbk", n.TLS.Reality.PublicKey)
			set("sid", n.TLS.Reality.ShortID)
			set("spx", n.TLS.Reality.SpiderX)
		}
		if n.TLS.Insecure {
			q.Set("allowInsecure", "1")
		}
	case node.ProtocolTrojan:
		u.Scheme = "trojan"
		u.User = url.User(n.Auth.Password)
		set("type", n.Transport.Type)
		set("host", transportHost(n.Transport))
		set("path", n.Transport.Path)
		set("serviceName", n.Transport.ServiceName)
		setTLS()
		if n.TLS.Insecure {
			q.Set("allowInsecure", "1")
		}
	case node.ProtocolHysteria2:
		u.Scheme = "hysteria2"
		u.User = url.User(n.Auth.Password)
		setTLS()
		if n.TLS.Insecure {
			q.Set("insecure", "1")
		}
		set("obfs", n.ProtocolOptions.Obfs)
		set("obfs-password", n.ProtocolOptions.ObfsPassword)
	case node.ProtocolTUIC:
		u.Scheme = "tuic"
		u.User = url.UserPassword(n.Auth.UUID, n.Auth.Password)
		set("sni", n.TLS.ServerName)
		set("fp", n.TLS.Fingerprint)
		if len(n.TLS.ALPN) > 0 {
			set("alpn", strings.Join(n.TLS.ALPN, ","))
		}
		if n.TLS.Insecure {
			q.Set("allow_insecure", "1")
		}
		set("congestion_control", n.ProtocolOptions.CongestionControl)
	case node.ProtocolSOCKS5, node.ProtocolHTTP:
		if n.Protocol == node.ProtocolSOCKS5 {
			u.Scheme = "socks5"
		} else if n.TLS.Enabled {
			u.Scheme = "https"
		} else {
			u.Scheme = "http"
		}
		if n.Auth.Username != "" {
			u.User = url.UserPassword(n.Auth.Username, n.Auth.Password)
		}
		if u.Scheme == "https" {
			set("sni", n.TLS.ServerName)
			if n.TLS.Insecure {
				q.Set("allowInsecure", "1")
			}
		}
	default:
		return bad("protocol")
	}
	if u.Scheme != "vmess" {
		u.RawQuery = q.Encode()
		u.Fragment = n.Name
		return u.String(), nil
	}
	return "", nil
}

func pluginText(name, opts string) string {
	if name == "" {
		return ""
	}
	if strings.HasPrefix(strings.TrimSpace(opts), "{") {
		var values map[string]any
		if json.Unmarshal([]byte(opts), &values) == nil && values != nil {
			keys := make([]string, 0, len(values))
			for key := range values {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, key := range keys {
				value := values[key]
				if _, ok := value.(map[string]any); ok {
					encoded, _ := json.Marshal(value)
					parts = append(parts, key+"="+string(encoded))
				} else if _, ok := value.([]any); ok {
					encoded, _ := json.Marshal(value)
					parts = append(parts, key+"="+string(encoded))
				} else {
					parts = append(parts, key+"="+fmt.Sprint(value))
				}
			}
			opts = strings.Join(parts, ";")
		}
	}
	if name == "obfs" {
		name = "simple-obfs"
		parts := strings.Split(opts, ";")
		for i, part := range parts {
			if strings.HasPrefix(part, "mode=") {
				parts[i] = "obfs=" + strings.TrimPrefix(part, "mode=")
			} else if strings.HasPrefix(part, "host=") {
				parts[i] = "obfs-host=" + strings.TrimPrefix(part, "host=")
			}
		}
		opts = strings.Join(parts, ";")
	}
	if opts != "" {
		return name + ";" + opts
	}
	return name
}
