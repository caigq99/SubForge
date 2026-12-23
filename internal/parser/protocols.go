package parser

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
)

// NewDefault returns a parser with all URI protocols supported by the core model.
func NewDefault() *Parser {
	p := New()
	registrations := map[string]SchemeParser{
		"ss": parseSS, "vmess": parseVMess, "vless": parseVLESS,
		"trojan": parseTrojan, "hysteria2": parseHysteria2, "hy2": parseHysteria2,
		"tuic": parseTUIC, "socks5": parseSOCKS5, "socks": parseSOCKS5,
		"http": parseHTTP, "https": parseHTTPS,
	}
	for scheme, parse := range registrations {
		_ = p.Register(scheme, parse)
	}
	return p
}

func parseSS(u *url.URL) (node.Node, error) {
	q := uriQuery(u)
	var cipher, password, server string
	var port int
	if u.User != nil {
		userinfo := u.User.Username()
		if userPassword, ok := u.User.Password(); ok {
			userinfo += ":" + userPassword
		}
		if decoded, ok := decodeBase64Text(userinfo); ok && strings.Contains(decoded, ":") {
			userinfo = decoded
		}
		if strings.Contains(userinfo, ":") {
			parts := strings.SplitN(userinfo, ":", 2)
			cipher, password = parts[0], parts[1]
		} else {
			return node.Node{}, errField("cipher/password")
		}
		server = u.Hostname()
		var err error
		port, err = uriPort(u, 0)
		if err != nil {
			return node.Node{}, err
		}
	} else {
		encoded := strings.TrimPrefix(u.Host, "//")
		if decoded, ok := decodeBase64Text(encoded); ok {
			at := strings.LastIndex(decoded, "@")
			parts := []string{decoded, ""}
			if at >= 0 {
				parts[0], parts[1] = decoded[:at], decoded[at+1:]
			}
			if at >= 0 {
				cred := strings.SplitN(parts[0], ":", 2)
				if len(cred) == 2 {
					cipher, password = cred[0], cred[1]
				}
				host, err := url.Parse("//" + parts[1])
				if err == nil {
					server = host.Hostname()
					port, err = uriPort(host, 0)
					if err != nil {
						return node.Node{}, err
					}
				}
			}
		}
	}
	if cipher == "" || password == "" || server == "" || port == 0 {
		return node.Node{}, errField("cipher/password/server/port")
	}
	n := node.Node{Name: uriName(u, server, port), Protocol: node.ProtocolSS, Server: server, Port: port}
	n.Auth.Cipher, n.Auth.Password = cipher, password
	applySSOptions(&n, q)
	return n, nil
}

func applySSOptions(n *node.Node, q url.Values) {
	if plugin := q.Get("plugin"); plugin != "" {
		parts := strings.Split(plugin, ";")
		n.ProtocolOptions.Plugin = parts[0]
		if len(parts) > 1 {
			n.ProtocolOptions.PluginOpts = strings.Join(parts[1:], ";")
		}
	}
	if opts := q.Get("plugin-opts"); opts != "" {
		n.ProtocolOptions.PluginOpts = opts
	}
	for key, values := range q {
		if key == "plugin" || key == "plugin-opts" || len(values) == 0 {
			continue
		}
		setExtension(n, key, values[0])
	}
}

func parseVMess(u *url.URL) (node.Node, error) {
	payload, ok := decodeVMessPayload(strings.TrimPrefix(u.Host, "//"))
	if !ok {
		return node.Node{}, errField("base64 payload")
	}
	var raw struct {
		PS   string          `json:"ps"`
		Add  string          `json:"add"`
		Port json.RawMessage `json:"port"`
		ID   string          `json:"id"`
		AID  json.RawMessage `json:"aid"`
		Scy  string          `json:"scy"`
		Net  string          `json:"net"`
		Type string          `json:"type"`
		Host string          `json:"host"`
		Path string          `json:"path"`
		TLS  string          `json:"tls"`
		SNI  string          `json:"sni"`
		ALPN string          `json:"alpn"`
		FP   string          `json:"fp"`
	}
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return node.Node{}, errField("JSON payload")
	}
	port, err := jsonInt(raw.Port)
	if err != nil {
		return node.Node{}, errField("port")
	}
	aid, err := jsonInt(raw.AID)
	if err != nil && len(raw.AID) != 0 {
		return node.Node{}, errField("alterId")
	}
	if raw.Add == "" || raw.ID == "" || port == 0 {
		return node.Node{}, errField("server/uuid/port")
	}
	n := node.Node{Name: raw.PS, Protocol: node.ProtocolVMess, Server: raw.Add, Port: port}
	n.Auth.UUID, n.Auth.AlterID, n.Auth.Cipher = raw.ID, aid, raw.Scy
	if n.Auth.Cipher == "" {
		n.Auth.Cipher = "auto"
	}
	n.Transport.Type, n.Transport.Path, n.Transport.Host = strings.ToLower(raw.Net), raw.Path, raw.Host
	if n.Transport.Type == "http" {
		setExtension(&n, "network", "http")
		n.Transport.Type = "h2"
	}
	if raw.Type != "" {
		setExtension(&n, "headerType", raw.Type)
	}
	if n.Transport.Type == "" {
		n.Transport.Type = "tcp"
	}
	if n.Transport.Type == "grpc" {
		n.Transport.ServiceName = raw.Path
	}
	if raw.TLS != "" && strings.ToLower(raw.TLS) != "none" {
		n.TLS.Enabled = true
	}
	n.TLS.ServerName, n.TLS.Fingerprint = raw.SNI, raw.FP
	if raw.ALPN != "" {
		n.TLS.ALPN = splitALPN(raw.ALPN)
	}
	if n.Name == "" {
		n.Name = uriName(u, raw.Add, port)
	}
	return n, nil
}

func parseVLESS(u *url.URL) (node.Node, error) {
	if u.User == nil {
		return node.Node{}, errField("uuid")
	}
	q := uriQuery(u)
	uuid := u.User.Username()
	server := u.Hostname()
	port, err := uriPort(u, 0)
	if err != nil {
		return node.Node{}, err
	}
	if uuid == "" || server == "" || port == 0 {
		return node.Node{}, errField("uuid/server/port")
	}
	n := node.Node{Name: uriName(u, server, port), Protocol: node.ProtocolVLESS, Server: server, Port: port}
	n.Auth.UUID, n.Auth.Flow = uuid, q.Get("flow")
	n.Transport.Type = queryFirst(q, "type")
	if n.Transport.Type == "http" {
		setExtension(&n, "network", "http")
		n.Transport.Type = "h2"
	}
	if n.Transport.Type == "" {
		n.Transport.Type = "tcp"
	}
	n.Transport.Path = queryFirst(q, "path")
	n.Transport.Host = queryFirst(q, "host")
	n.Transport.ServiceName = queryFirst(q, "serviceName")
	if header := queryFirst(q, "headerType"); header != "" {
		setExtension(&n, "headerType", header)
	}
	security := strings.ToLower(queryFirst(q, "security"))
	if security == "tls" {
		n.TLS.Enabled = true
	}
	n.TLS.ServerName, n.TLS.ALPN, n.TLS.Fingerprint = queryFirst(q, "sni"), splitALPN(queryFirst(q, "alpn")), queryFirst(q, "fp")
	if security == "reality" {
		n.TLS.Enabled = true
		n.TLS.Reality = &node.Reality{PublicKey: queryFirst(q, "pbk"), ShortID: queryFirst(q, "sid"), SpiderX: queryFirst(q, "spx")}
	}
	if encryption := queryFirst(q, "encryption"); encryption != "" && encryption != "none" {
		setExtension(&n, "encryption", encryption)
	}
	preserveQuery(&n, q, map[string]bool{"type": true, "path": true, "host": true, "serviceName": true, "headerType": true, "security": true, "sni": true, "alpn": true, "fp": true, "pbk": true, "sid": true, "spx": true, "encryption": true, "flow": true})
	return n, nil
}

func parseTrojan(u *url.URL) (node.Node, error) {
	if u.User == nil {
		return node.Node{}, errField("password")
	}
	password := u.User.Username()
	if p, ok := u.User.Password(); ok {
		password += ":" + p
	}
	server := u.Hostname()
	port, err := uriPort(u, 443)
	if err != nil {
		return node.Node{}, err
	}
	if password == "" || server == "" {
		return node.Node{}, errField("password/server")
	}
	q := uriQuery(u)
	n := node.Node{Name: uriName(u, server, port), Protocol: node.ProtocolTrojan, Server: server, Port: port}
	n.Auth.Password = password
	n.TLS.Enabled = true
	n.TLS.ServerName = firstNonEmpty(q.Get("sni"), q.Get("peer"))
	n.TLS.Insecure = boolQuery(q, "allowInsecure", "insecure")
	n.TLS.ALPN, n.TLS.Fingerprint = splitALPN(q.Get("alpn")), q.Get("fp")
	n.Transport.Type, n.Transport.Path, n.Transport.Host, n.Transport.ServiceName = q.Get("type"), q.Get("path"), q.Get("host"), q.Get("serviceName")
	preserveQuery(&n, q, map[string]bool{"sni": true, "peer": true, "allowInsecure": true, "insecure": true, "alpn": true, "fp": true, "type": true, "path": true, "host": true, "serviceName": true})
	return n, nil
}

func parseHysteria2(u *url.URL) (node.Node, error) {
	if u.User == nil {
		return node.Node{}, errField("password")
	}
	password := u.User.Username()
	if p, ok := u.User.Password(); ok {
		password += ":" + p
	}
	server := u.Hostname()
	port, err := uriPort(u, 443)
	if err != nil {
		return node.Node{}, err
	}
	if password == "" || server == "" {
		return node.Node{}, errField("password/server")
	}
	q := uriQuery(u)
	n := node.Node{Name: uriName(u, server, port), Protocol: node.ProtocolHysteria2, Server: server, Port: port}
	n.Auth.Password = password
	n.TLS.Enabled = true
	n.TLS.ServerName = q.Get("sni")
	n.TLS.Insecure = boolQuery(q, "insecure", "allow_insecure")
	n.TLS.ALPN = splitALPN(q.Get("alpn"))
	n.ProtocolOptions.Obfs, n.ProtocolOptions.ObfsPassword = q.Get("obfs"), firstNonEmpty(q.Get("obfs-password"), q.Get("obfs_password"))
	preserveQuery(&n, q, map[string]bool{"sni": true, "insecure": true, "allow_insecure": true, "alpn": true, "obfs": true, "obfs-password": true, "obfs_password": true})
	return n, nil
}

func parseTUIC(u *url.URL) (node.Node, error) {
	if u.User == nil {
		return node.Node{}, errField("uuid/password")
	}
	password, ok := u.User.Password()
	if !ok {
		return node.Node{}, errField("uuid/password")
	}
	server := u.Hostname()
	port, err := uriPort(u, 443)
	if err != nil {
		return node.Node{}, err
	}
	if u.User.Username() == "" || password == "" || server == "" {
		return node.Node{}, errField("uuid/password/server")
	}
	q := uriQuery(u)
	n := node.Node{Name: uriName(u, server, port), Protocol: node.ProtocolTUIC, Server: server, Port: port}
	n.Auth.UUID, n.Auth.Password = u.User.Username(), password
	n.TLS.Enabled = true
	n.TLS.ServerName = q.Get("sni")
	n.TLS.Insecure = boolQuery(q, "allow_insecure", "insecure")
	n.TLS.ALPN = splitALPN(q.Get("alpn"))
	n.ProtocolOptions.CongestionControl = firstNonEmpty(q.Get("congestion_control"), q.Get("congestion-control"))
	if udp := firstNonEmpty(q.Get("udp_relay_mode"), q.Get("udp-relay-mode")); udp != "" {
		setExtension(&n, "udp_relay_mode", udp)
	}
	preserveQuery(&n, q, map[string]bool{"sni": true, "allow_insecure": true, "insecure": true, "alpn": true, "congestion_control": true, "congestion-control": true, "udp_relay_mode": true, "udp-relay-mode": true})
	return n, nil
}

func parseSOCKS5(u *url.URL) (node.Node, error) {
	return parseProxy(u, node.ProtocolSOCKS5, 1080, false)
}
func parseHTTP(u *url.URL) (node.Node, error)  { return parseProxy(u, node.ProtocolHTTP, 80, false) }
func parseHTTPS(u *url.URL) (node.Node, error) { return parseProxy(u, node.ProtocolHTTP, 443, true) }

func parseProxy(u *url.URL, protocol node.Protocol, defaultPort int, tls bool) (node.Node, error) {
	server := u.Hostname()
	port, err := uriPort(u, defaultPort)
	if err != nil {
		return node.Node{}, err
	}
	if server == "" {
		return node.Node{}, errField("server")
	}
	n := node.Node{Name: uriName(u, server, port), Protocol: protocol, Server: server, Port: port}
	q := uriQuery(u)
	if u.User != nil {
		n.Auth.Username = u.User.Username()
		if password, ok := u.User.Password(); ok {
			n.Auth.Password = password
		}
	}
	known := map[string]bool{}
	if tls {
		n.TLS.Enabled = true
		n.TLS.ServerName = q.Get("sni")
		n.TLS.Insecure = boolQuery(q, "allowInsecure", "insecure")
		known = map[string]bool{"sni": true, "allowInsecure": true, "insecure": true}
	}
	preserveQuery(&n, q, known)
	return n, nil
}

func uriQuery(u *url.URL) url.Values {
	values := make(url.Values)
	for _, part := range strings.Split(u.RawQuery, "&") {
		if part == "" {
			continue
		}
		key, value, found := strings.Cut(part, "=")
		if !found {
			value = ""
		}
		decodedKey, keyErr := url.QueryUnescape(key)
		decodedValue, valueErr := url.QueryUnescape(value)
		if keyErr == nil && valueErr == nil {
			values[decodedKey] = append(values[decodedKey], decodedValue)
		}
	}
	return values
}

func uriPort(u *url.URL, defaultPort int) (int, error) {
	portText := u.Port()
	if portText == "" {
		host := u.Host
		if strings.HasPrefix(host, "[") {
			if close := strings.LastIndex(host, "]"); close >= 0 && len(host) > close+1 {
				return 0, errField("port")
			}
		} else if strings.Count(host, ":") == 1 {
			return 0, errField("port")
		}
		if defaultPort == 0 {
			return 0, errField("port")
		}
		return defaultPort, nil
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return 0, errField("port")
	}
	return port, nil
}

func uriName(u *url.URL, server string, port int) string {
	if u.Fragment != "" {
		return u.Fragment
	}
	return server + ":" + strconv.Itoa(port)
}
func errField(field string) error                { return fmt.Errorf("invalid or missing %s", field) }
func queryFirst(q url.Values, key string) string { return q.Get(key) }
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
func splitALPN(value string) []string {
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
func boolQuery(q url.Values, keys ...string) bool {
	for _, key := range keys {
		value := strings.ToLower(q.Get(key))
		if value == "1" || value == "true" || value == "yes" {
			return true
		}
	}
	return false
}
func jsonInt(raw json.RawMessage) (int, error) {
	if len(raw) == 0 {
		return 0, nil
	}
	var number int
	if json.Unmarshal(raw, &number) == nil {
		return number, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strconv.Atoi(text)
	}
	return 0, fmt.Errorf("invalid integer")
}

func decodeBase64Text(value string) (string, bool) {
	value = strings.TrimSpace(value)
	encodings := []*base64.Encoding{base64.RawStdEncoding, base64.StdEncoding, base64.RawURLEncoding, base64.URLEncoding}
	for _, candidate := range []string{value, strings.TrimRight(value, "=")} {
		for _, encoding := range encodings {
			decoded, err := encoding.DecodeString(candidate)
			if err == nil {
				return string(decoded), true
			}
		}
	}
	return "", false
}

func decodeVMessPayload(value string) (string, bool) {
	payload, ok := decodeBase64Text(value)
	if !ok {
		return "", false
	}
	if json.Valid([]byte(payload)) {
		return payload, true
	}
	repaired, ok := repairVMessJSON([]byte(payload))
	if !ok {
		return "", false
	}
	return string(repaired), true
}

func repairVMessJSON(payload []byte) ([]byte, bool) {
	marker := firstJSONHashOutsideString(payload)
	if marker < 0 {
		return nil, false
	}
	prefix := bytes.TrimSpace(payload[:marker])
	comma := bytes.LastIndexByte(prefix, ',')
	if comma < 0 {
		return nil, false
	}
	candidate := append([]byte(nil), prefix[:comma]...)
	candidate = append(candidate, '}')
	if !json.Valid(candidate) {
		return nil, false
	}
	return candidate, true
}

func firstJSONHashOutsideString(payload []byte) int {
	inString, escaped := false, false
	for index, value := range payload {
		if inString {
			if escaped {
				escaped = false
			} else if value == 92 {
				escaped = true
			} else if value == 34 {
				inString = false
			}
			continue
		}
		if value == 34 {
			inString = true
		} else if value == 35 {
			return index
		}
	}
	return -1
}

func setExtension(n *node.Node, key string, value any) {
	if n.Extensions == nil {
		n.Extensions = make(map[string]json.RawMessage)
	}
	raw, err := json.Marshal(value)
	if err == nil {
		n.Extensions[key] = raw
	}
}
func preserveQuery(n *node.Node, q url.Values, known map[string]bool) {
	for key, values := range q {
		if known[key] || len(values) == 0 {
			continue
		}
		setExtension(n, key, values[0])
	}
}
