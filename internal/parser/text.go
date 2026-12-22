package parser

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
	"gopkg.in/yaml.v3"
)

// ErrEmptyText reports an empty or whitespace-only text subscription.
var ErrEmptyText = errors.New("empty text subscription")

// TextError identifies a failing URI line or structured entry. Lines are
// one-based; entries are zero-based. Error messages never include input data.
type TextError struct {
	Format string
	Line   int
	Entry  int
	Err    error
}

func (e *TextError) Error() string {
	where := e.Format
	if e.Line > 0 {
		where += fmt.Sprintf(" line %d", e.Line)
	} else if e.Entry >= 0 {
		where += fmt.Sprintf(" entry %d", e.Entry)
	}
	if e.Err == nil {
		return "parse " + where + " failed"
	}
	return fmt.Sprintf("parse %s failed: %v", where, e.Err)
}
func (e *TextError) Unwrap() error { return e.Err }

// ParseText parses a text subscription. Detection precedence is deliberately:
// empty input, SIP008 JSON, Clash YAML with a top-level proxies key, whole-text
// Base64 that decodes to URI lines, and finally a plain URI-line list. Blank
// lines and surrounding whitespace are ignored. URI line locations are
// one-based, while structured entry locations are zero-based.
func (p *Parser) ParseText(input string) ([]node.Node, error) {
	if strings.TrimSpace(input) == "" {
		return nil, ErrEmptyText
	}
	if parsed, matched, err := parseSIP008(input); matched {
		return parsed, err
	}
	if parsed, matched, err := p.parseClashYAML(input); matched {
		return parsed, err
	}
	if decoded, ok := decodeSubscriptionBase64(input); ok && strings.Contains(decoded, "://") {
		return p.parseURILines(decoded, "base64")
	}
	return p.parseURILines(input, "text")
}

func (p *Parser) parseURILines(input, format string) ([]node.Node, error) {
	lines := strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")
	items := make([]string, 0, len(lines))
	locations := make([]int, 0, len(lines))
	for index, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		items = append(items, line)
		locations = append(locations, index+1)
	}
	if len(items) == 0 {
		return nil, &TextError{Format: format, Line: 1, Err: ErrEmptyText}
	}
	parsed := make([]node.Node, 0, len(items))
	for index, item := range items {
		n, err := p.ParseURI(item)
		if err != nil {
			return nil, &TextError{Format: format, Line: locations[index], Err: err}
		}
		parsed = append(parsed, n)
	}
	return parsed, nil
}

func decodeSubscriptionBase64(input string) (string, bool) {
	compact := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		default:
			return r
		}
	}, input)
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		decoded, err := encoding.DecodeString(compact)
		if err == nil {
			return string(decoded), true
		}
	}
	return "", false
}

func parseSIP008(input string) ([]node.Node, bool, error) {
	trimmed := strings.TrimSpace(input)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return nil, false, nil
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, false, nil
	}
	var servers []any
	switch value := value.(type) {
	case map[string]any:
		raw, ok := value["servers"]
		if !ok {
			return nil, true, &TextError{Format: "SIP008", Entry: 0, Err: errors.New("missing servers array")}
		}
		var okArray bool
		servers, okArray = raw.([]any)
		if !okArray {
			return nil, true, &TextError{Format: "SIP008", Entry: 0, Err: errors.New("servers must be an array")}
		}
	case []any:
		servers = value
	default:
		return nil, true, &TextError{Format: "SIP008", Entry: 0, Err: errors.New("expected object or array")}
	}
	result := make([]node.Node, 0, len(servers))
	for index, raw := range servers {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, true, &TextError{Format: "SIP008", Entry: index, Err: errors.New("entry must be an object")}
		}
		n, err := sip008Node(entry)
		if err != nil {
			return nil, true, &TextError{Format: "SIP008", Entry: index, Err: err}
		}
		result = append(result, n)
	}
	return result, true, nil
}

func sip008Node(entry map[string]any) (node.Node, error) {
	server := anyString(entry["server"])
	port, ok := anyInt(entry["server_port"])
	if server == "" || !ok || port == 0 || anyString(entry["password"]) == "" || anyString(entry["method"]) == "" {
		return node.Node{}, errors.New("missing server/server_port/password/method")
	}
	n := node.Node{Name: anyString(entry["remarks"]), Protocol: node.ProtocolSS, Server: server, Port: port}
	n.Auth.Password, n.Auth.Cipher = anyString(entry["password"]), anyString(entry["method"])
	n.ProtocolOptions.Plugin = anyString(entry["plugin"])
	n.ProtocolOptions.PluginOpts = optionString(entry["plugin_opts"])
	if n.Name == "" {
		n.Name = server + ":" + strconv.Itoa(port)
	}
	return n.Normalize()
}

func (p *Parser) parseClashYAML(input string) ([]node.Node, bool, error) {
	var document map[string]any
	if err := yaml.Unmarshal([]byte(input), &document); err != nil {
		return nil, false, nil
	}
	raw, ok := document["proxies"]
	if !ok {
		return nil, false, nil
	}
	entries, ok := raw.([]any)
	if !ok {
		return nil, true, &TextError{Format: "Clash YAML", Entry: 0, Err: errors.New("proxies must be an array")}
	}
	result := make([]node.Node, 0, len(entries))
	for index, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, true, &TextError{Format: "Clash YAML", Entry: index, Err: errors.New("proxy entry must be a mapping")}
		}
		n, err := clashNode(entry)
		if err != nil {
			return nil, true, &TextError{Format: "Clash YAML", Entry: index, Err: err}
		}
		result = append(result, n)
	}
	return result, true, nil
}

func clashNode(entry map[string]any) (node.Node, error) {
	typ := strings.ToLower(anyString(entry["type"]))
	aliases := map[string]string{"hy2": "hysteria2", "socks": "socks5"}
	if alias, ok := aliases[typ]; ok {
		typ = alias
	}
	server := anyString(entry["server"])
	port, portOK := anyInt(entry["port"])
	if typ == "" || server == "" || !portOK || port == 0 {
		return node.Node{}, errors.New("missing type/server/port")
	}
	if !node.Protocol(typ).IsSupported() {
		return node.Node{}, errors.New("unknown proxy type")
	}
	n := node.Node{Name: anyString(entry["name"]), Protocol: node.Protocol(typ), Server: server, Port: port}
	if n.Name == "" {
		n.Name = server + ":" + strconv.Itoa(port)
	}
	setCommonTLS(&n, entry)
	if raw, ok := entry["udp"]; ok {
		udp := anyBool(raw)
		n.ProtocolOptions.UDP = &udp
	}
	switch n.Protocol {
	case node.ProtocolSS:
		n.Auth.Cipher, n.Auth.Password = anyString(entry["cipher"]), anyString(entry["password"])
		n.ProtocolOptions.Plugin = anyString(entry["plugin"])
		n.ProtocolOptions.PluginOpts = optionString(entry["plugin-opts"])
	case node.ProtocolVMess:
		setUUID(&n, entry)
		n.Auth.AlterID = anyIntDefault(entry["alterId"], entry["alter-id"])
		n.Auth.Cipher = anyString(entry["cipher"])
		setTransport(&n, entry)
	case node.ProtocolVLESS:
		setUUID(&n, entry)
		n.Auth.Flow = anyString(entry["flow"])
		setTransport(&n, entry)
	case node.ProtocolTrojan:
		n.Auth.Password = anyString(entry["password"])
		setTransport(&n, entry)
	case node.ProtocolHysteria2:
		n.Auth.Password = anyString(entry["password"])
		n.ProtocolOptions.Obfs = anyString(entry["obfs"])
		n.ProtocolOptions.ObfsPassword = anyString(entry["obfs-password"])
	case node.ProtocolTUIC:
		setUUID(&n, entry)
		n.Auth.Password = anyString(entry["password"])
		n.ProtocolOptions.CongestionControl = anyString(entry["congestion-controller"])
	case node.ProtocolSOCKS5, node.ProtocolHTTP:
		n.Auth.Username, n.Auth.Password = anyString(entry["username"]), anyString(entry["password"])
	}
	preserveClashExtensions(&n, entry)
	return n.Normalize()
}

func setCommonTLS(n *node.Node, entry map[string]any) {
	n.TLS.Enabled = anyBool(entry["tls"])
	n.TLS.ServerName = firstAnyString(entry["servername"], entry["sni"])
	n.TLS.Insecure = anyBool(entry["skip-cert-verify"])
	n.TLS.Fingerprint = firstAnyString(entry["client-fingerprint"], entry["client-fingerprint"])
	n.TLS.ALPN = anyStrings(entry["alpn"])
	if reality, ok := entry["reality-opts"].(map[string]any); ok {
		n.TLS.Reality = &node.Reality{PublicKey: anyString(reality["public-key"]), ShortID: anyString(reality["short-id"]), SpiderX: anyString(reality["spider-x"])}
		n.TLS.Enabled = true
	}
	if n.TLS.ServerName != "" || n.TLS.Insecure || len(n.TLS.ALPN) > 0 {
		n.TLS.Enabled = true
	}
}

func setUUID(n *node.Node, entry map[string]any) { n.Auth.UUID = anyString(entry["uuid"]) }

func setTransport(n *node.Node, entry map[string]any) {
	n.Transport.Type = anyString(entry["network"])
	if ws, ok := entry["ws-opts"].(map[string]any); ok {
		n.Transport.Path = anyString(ws["path"])
		n.Transport.Headers = anyStringMap(ws["headers"])
	}
	if grpc, ok := entry["grpc-opts"].(map[string]any); ok {
		n.Transport.ServiceName = firstAnyString(grpc["grpc-service-name"], grpc["service-name"])
	}
	if h2, ok := entry["h2-opts"].(map[string]any); ok {
		n.Transport.Host = firstAnyString(h2["host"], h2["servername"])
		n.Transport.Path = firstAnyString(h2["path"], n.Transport.Path)
	}
	if httpOpts, ok := entry["http-opts"].(map[string]any); ok {
		n.Transport.Path = firstAnyString(httpOpts["path"], n.Transport.Path)
		if n.Transport.Headers == nil {
			n.Transport.Headers = anyStringMap(httpOpts["headers"])
		}
	}
}

func preserveClashExtensions(n *node.Node, entry map[string]any) {
	known := map[string]bool{
		"name": true, "type": true, "server": true, "port": true, "cipher": true, "password": true,
		"plugin": true, "plugin-opts": true, "uuid": true, "alterId": true, "alter-id": true, "network": true,
		"tls": true, "servername": true, "sni": true, "skip-cert-verify": true, "alpn": true,
		"client-fingerprint": true, "reality-opts": true, "ws-opts": true, "grpc-opts": true,
		"h2-opts": true, "http-opts": true, "flow": true, "obfs": true, "obfs-password": true,
		"congestion-controller": true, "username": true, "udp": true,
	}
	for key, value := range entry {
		if !known[key] {
			setExtension(n, key, value)
		}
	}
}

func optionString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func anyString(value any) string {
	switch value := value.(type) {
	case string:
		return strings.TrimSpace(value)
	case json.Number:
		return value.String()
	case int:
		return strconv.Itoa(value)
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	default:
		return ""
	}
}
func firstAnyString(values ...any) string {
	for _, value := range values {
		if result := anyString(value); result != "" {
			return result
		}
	}
	return ""
}
func anyInt(value any) (int, bool) {
	text := anyString(value)
	if text == "" {
		return 0, false
	}
	result, err := strconv.Atoi(text)
	return result, err == nil
}
func anyIntDefault(values ...any) int {
	for _, value := range values {
		if result, ok := anyInt(value); ok {
			return result
		}
	}
	return 0
}
func anyBool(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case string:
		result, _ := strconv.ParseBool(value)
		return result
	default:
		return false
	}
}
func anyStrings(value any) []string {
	switch value := value.(type) {
	case []any:
		result := make([]string, 0, len(value))
		for _, item := range value {
			if text := anyString(item); text != "" {
				result = append(result, text)
			}
		}
		return result
	case string:
		return splitALPN(value)
	default:
		return nil
	}
}
func anyStringMap(value any) map[string]string {
	mapping, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	result := make(map[string]string, len(mapping))
	for key, item := range mapping {
		if text := anyString(item); text != "" {
			result[key] = text
		}
	}
	return result
}
