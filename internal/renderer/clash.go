package renderer

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
	"gopkg.in/yaml.v3"
)

// canonicalProxyFields defines the stable Clash proxy field order: name, type, server, port,
// cipher, uuid, alterId, username, password, flow, obfs, obfs-password,
// congestion-controller, plugin, plugin-opts, udp, tls, servername, sni,
// skip-cert-verify, alpn, client-fingerprint, reality-opts, network, ws-opts,
// grpc-opts, h2-opts. Missing fields are skipped.
// Nested mappings use these orders: reality-opts (public-key, short-id, spider-x),
// ws-opts (path, headers), grpc-opts (grpc-service-name), and h2-opts (host, path).
// Header mappings put Host first, then sort remaining keys lexicographically.
// plugin-opts mappings sort every mapping level lexicographically.
var canonicalProxyFields = []string{
	"name", "type", "server", "port", "cipher", "uuid", "alterId", "username", "password", "flow",
	"obfs", "obfs-password", "congestion-controller", "plugin", "plugin-opts", "udp", "tls", "servername",
	"sni", "skip-cert-verify", "alpn", "client-fingerprint", "reality-opts", "network", "ws-opts", "grpc-opts", "h2-opts",
}

// RenderClash renders a complete Clash configuration for nodes in input order.
func RenderClash(nodes []node.Node) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.DocumentNode}
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	root.Content = []*yaml.Node{mapping}
	proxies := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	mapping.Content = append(mapping.Content, scalarNode("proxies"), proxies)
	proxyNames := make([]string, 0, len(nodes))
	usedNames := make(map[string]bool, len(nodes))
	originalNames := make([]string, len(nodes))

	for index, original := range nodes {
		if err := validateClashFields(original); err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		normalized, err := original.Normalize()
		if err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		originalNames[index] = normalized.Name
	}
	for index, original := range nodes {
		normalized, err := original.Normalize()
		if err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		normalized.Name = uniqueClashName(originalNames[index], usedNames, originalNames[index+1:])
		proxy, err := clashProxy(normalized)
		if err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		proxies.Content = append(proxies.Content, proxy)
		proxyNames = append(proxyNames, normalized.Name)
	}

	mapping.Content = append(mapping.Content, scalarNode("proxy-groups"), clashProxyGroups(proxyNames))
	rules := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{scalarNode("MATCH,PROXY")}}
	mapping.Content = append(mapping.Content, scalarNode("rules"), rules)

	var output strings.Builder
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(root); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return []byte(output.String()), nil
}

func uniqueClashName(name string, used map[string]bool, future []string) string {
	if !used[name] {
		used[name] = true
		return name
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s %d", name, suffix)
		blocked := used[candidate]
		for _, futureName := range future {
			if futureName == candidate {
				blocked = true
				break
			}
		}
		if !blocked {
			used[candidate] = true
			return candidate
		}
	}
}

func clashProxyGroups(proxyNames []string) *yaml.Node {
	proxyChoices := make([]string, 0, len(proxyNames)+2)
	if len(proxyNames) > 0 {
		proxyChoices = append(proxyChoices, "AUTO")
	}
	proxyChoices = append(proxyChoices, proxyNames...)
	proxyChoices = append(proxyChoices, "DIRECT")

	groups := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	groups.Content = append(groups.Content, clashProxyGroup("PROXY", "select", proxyChoices, nil))
	if len(proxyNames) > 0 {
		groups.Content = append(groups.Content, clashProxyGroup("AUTO", "url-test", proxyNames, map[string]any{
			"url":       "http://www.gstatic.com/generate_204",
			"interval":  300,
			"tolerance": 50,
			"lazy":      true,
		}))
	}
	return groups
}

func clashProxyGroup(name, typ string, proxyNames []string, options map[string]any) *yaml.Node {
	group := mappingNode()
	group.Content = append(group.Content,
		scalarNode("name"), scalarNode(name),
		scalarNode("type"), scalarNode(typ),
		scalarNode("proxies"), stringSequenceNode(proxyNames),
	)
	for _, key := range []string{"url", "interval", "tolerance", "lazy"} {
		if value, ok := options[key]; ok {
			group.Content = append(group.Content, scalarNode(key), yamlValueNode(value))
		}
	}
	return group
}

func stringSequenceNode(values []string) *yaml.Node {
	sequence := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, value := range values {
		sequence.Content = append(sequence.Content, scalarNode(value))
	}
	return sequence
}

func yamlValueNode(value any) *yaml.Node {
	switch value := value.(type) {
	case string:
		return scalarNode(value)
	case int:
		return integerNode(value)
	case bool:
		return boolNode(value)
	default:
		return scalarNode(fmt.Sprint(value))
	}
}

func clashProxy(n node.Node) (*yaml.Node, error) {
	fields := []*yaml.Node{
		scalarNode("name"), scalarNode(n.Name),
		scalarNode("type"), scalarNode(string(n.Protocol)),
		scalarNode("server"), scalarNode(n.Server),
		scalarNode("port"), integerNode(n.Port),
	}
	switch n.Protocol {
	case node.ProtocolSS:
		fields = append(fields, scalarNode("cipher"), scalarNode(n.Auth.Cipher), scalarNode("password"), scalarNode(n.Auth.Password))
		fields = appendProtocolOptions(fields, n)
	case node.ProtocolVMess, node.ProtocolVLESS:
		fields = append(fields, scalarNode("uuid"), scalarNode(n.Auth.UUID))
		if n.Protocol == node.ProtocolVMess {
			fields = append(fields, scalarNode("alterId"), integerNode(n.Auth.AlterID))
		}
		if n.Auth.Cipher != "" {
			fields = append(fields, scalarNode("cipher"), scalarNode(n.Auth.Cipher))
		}
	case node.ProtocolTrojan, node.ProtocolHysteria2:
		fields = append(fields, scalarNode("password"), scalarNode(n.Auth.Password))
	case node.ProtocolTUIC:
		fields = append(fields, scalarNode("uuid"), scalarNode(n.Auth.UUID), scalarNode("password"), scalarNode(n.Auth.Password))
	case node.ProtocolSOCKS5, node.ProtocolHTTP:
		if n.Auth.Username != "" {
			fields = append(fields, scalarNode("username"), scalarNode(n.Auth.Username))
		}
		if n.Auth.Password != "" {
			fields = append(fields, scalarNode("password"), scalarNode(n.Auth.Password))
		}
	default:
		return nil, fmt.Errorf("unsupported protocol %q", n.Protocol)
	}
	fields = appendProtocolFields(fields, n)
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: orderMapping(fields, canonicalProxyFields)}, nil
}

func orderMapping(fields []*yaml.Node, order []string) []*yaml.Node {
	values := make(map[string]struct {
		key   *yaml.Node
		value *yaml.Node
	}, len(fields)/2)
	for i := 0; i+1 < len(fields); i += 2 {
		values[fields[i].Value] = struct {
			key   *yaml.Node
			value *yaml.Node
		}{fields[i], fields[i+1]}
	}
	ordered := make([]*yaml.Node, 0, len(fields))
	for _, key := range order {
		if pair, ok := values[key]; ok {
			ordered = append(ordered, pair.key, pair.value)
		}
	}
	return ordered
}

func appendProtocolFields(fields []*yaml.Node, n node.Node) []*yaml.Node {
	if n.Protocol == node.ProtocolVLESS && n.Auth.Flow != "" {
		fields = append(fields, scalarNode("flow"), scalarNode(n.Auth.Flow))
	}
	if n.Protocol == node.ProtocolHysteria2 {
		if n.ProtocolOptions.Obfs != "" {
			fields = append(fields, scalarNode("obfs"), scalarNode(n.ProtocolOptions.Obfs))
		}
		if n.ProtocolOptions.ObfsPassword != "" {
			fields = append(fields, scalarNode("obfs-password"), scalarNode(n.ProtocolOptions.ObfsPassword))
		}
	}
	if n.Protocol == node.ProtocolTUIC && n.ProtocolOptions.CongestionControl != "" {
		fields = append(fields, scalarNode("congestion-controller"), scalarNode(n.ProtocolOptions.CongestionControl))
	}
	if n.ProtocolOptions.UDP != nil {
		fields = append(fields, scalarNode("udp"), boolNode(*n.ProtocolOptions.UDP))
	}
	fields = appendTLSFields(fields, n)
	fields = appendTransportFields(fields, n)
	return fields
}

func appendProtocolOptions(fields []*yaml.Node, n node.Node) []*yaml.Node {
	if n.ProtocolOptions.Plugin != "" {
		fields = append(fields, scalarNode("plugin"), scalarNode(n.ProtocolOptions.Plugin))
	}
	if n.ProtocolOptions.PluginOpts != "" {
		fields = append(fields, scalarNode("plugin-opts"), pluginOptsNode(n.ProtocolOptions.PluginOpts))
	}
	return fields
}

func appendTLSFields(fields []*yaml.Node, n node.Node) []*yaml.Node {
	if n.Protocol == node.ProtocolSS || n.Protocol == node.ProtocolSOCKS5 {
		return fields
	}
	if n.Protocol == node.ProtocolHTTP && !n.TLS.Enabled {
		return fields
	}
	if n.TLS.Enabled && n.Protocol != node.ProtocolTrojan || n.Protocol == node.ProtocolHysteria2 || n.Protocol == node.ProtocolTUIC || n.TLS.Reality != nil {
		fields = append(fields, scalarNode("tls"), boolNode(true))
	}
	if n.TLS.ServerName != "" {
		key := "sni"
		if n.Protocol == node.ProtocolVMess || n.Protocol == node.ProtocolVLESS || n.Protocol == node.ProtocolTrojan || n.Protocol == node.ProtocolHTTP {
			key = "servername"
		}
		fields = append(fields, scalarNode(key), scalarNode(n.TLS.ServerName))
	}
	if n.TLS.Insecure {
		fields = append(fields, scalarNode("skip-cert-verify"), boolNode(true))
	}
	if len(n.TLS.ALPN) > 0 {
		alpn := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range n.TLS.ALPN {
			alpn.Content = append(alpn.Content, scalarNode(item))
		}
		fields = append(fields, scalarNode("alpn"), alpn)
	}
	if n.TLS.Fingerprint != "" {
		fields = append(fields, scalarNode("client-fingerprint"), scalarNode(n.TLS.Fingerprint))
	}
	if n.TLS.Reality != nil {
		reality := mappingNode()
		reality.Content = append(reality.Content, scalarNode("public-key"), scalarNode(n.TLS.Reality.PublicKey))
		if n.TLS.Reality.ShortID != "" {
			reality.Content = append(reality.Content, scalarNode("short-id"), scalarNode(n.TLS.Reality.ShortID))
		}
		if n.TLS.Reality.SpiderX != "" {
			reality.Content = append(reality.Content, scalarNode("spider-x"), scalarNode(n.TLS.Reality.SpiderX))
		}
		fields = append(fields, scalarNode("reality-opts"), &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: orderMapping(reality.Content, []string{"public-key", "short-id", "spider-x"})})
	}
	return fields
}

func appendTransportFields(fields []*yaml.Node, n node.Node) []*yaml.Node {
	typ := strings.ToLower(strings.TrimSpace(n.Transport.Type))
	if typ == "" || typ == "tcp" || n.Protocol == node.ProtocolSS || n.Protocol == node.ProtocolHysteria2 || n.Protocol == node.ProtocolTUIC || n.Protocol == node.ProtocolSOCKS5 || n.Protocol == node.ProtocolHTTP {
		return fields
	}
	fields = append(fields, scalarNode("network"), scalarNode(typ))
	switch typ {
	case "ws", "httpupgrade":
		ws := mappingNode()
		if n.Transport.Path != "" {
			ws.Content = append(ws.Content, scalarNode("path"), scalarNode(n.Transport.Path))
		}
		headers := transportHeaders(n.Transport)
		if len(headers.Content) > 0 {
			ws.Content = append(ws.Content, scalarNode("headers"), headers)
		}
		fields = append(fields, scalarNode("ws-opts"), &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: orderMapping(ws.Content, []string{"path", "headers"})})
	case "grpc":
		grpc := mappingNode()
		grpc.Content = append(grpc.Content, scalarNode("grpc-service-name"), scalarNode(n.Transport.ServiceName))
		fields = append(fields, scalarNode("grpc-opts"), &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: orderMapping(grpc.Content, []string{"grpc-service-name"})})
	case "h2":
		h2 := mappingNode()
		if n.Transport.Host != "" {
			h2.Content = append(h2.Content, scalarNode("host"), scalarNode(n.Transport.Host))
		}
		if n.Transport.Path != "" {
			h2.Content = append(h2.Content, scalarNode("path"), scalarNode(n.Transport.Path))
		}
		fields = append(fields, scalarNode("h2-opts"), &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: orderMapping(h2.Content, []string{"host", "path"})})
	}
	return fields
}

func transportHeaders(transport node.Transport) *yaml.Node {
	headers := mappingNode()
	values := make(map[string]string, len(transport.Headers)+1)
	keys := make([]string, 0, len(transport.Headers)+1)
	hostPresent := false
	for key, value := range transport.Headers {
		values[key] = value
		keys = append(keys, key)
		if strings.EqualFold(key, "Host") {
			hostPresent = true
		}
	}
	if transport.Host != "" && !hostPresent {
		values["Host"] = transport.Host
		keys = append(keys, "Host")
	}
	sort.Slice(keys, func(i, j int) bool {
		if strings.EqualFold(keys[i], "Host") {
			return !strings.EqualFold(keys[j], "Host")
		}
		if strings.EqualFold(keys[j], "Host") {
			return false
		}
		return keys[i] < keys[j]
	})
	for _, key := range keys {
		headers.Content = append(headers.Content, scalarNode(key), scalarNode(values[key]))
	}
	return headers
}

func pluginOptsNode(value string) *yaml.Node {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "{") {
		var object any
		decoder := json.NewDecoder(strings.NewReader(trimmed))
		decoder.UseNumber()
		if decoder.Decode(&object) == nil {
			var extra any
			if decoder.Decode(&extra) == io.EOF {
				return jsonValueNode(object)
			}
		}
	}
	return scalarNode(value)
}

func jsonValueNode(value any) *yaml.Node {
	switch value := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		mapping := mappingNode()
		for _, key := range keys {
			mapping.Content = append(mapping.Content, scalarNode(key), jsonValueNode(value[key]))
		}
		return mapping
	case []any:
		sequence := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range value {
			sequence.Content = append(sequence.Content, jsonValueNode(item))
		}
		return sequence
	case string:
		return scalarNode(value)
	case json.Number:
		tag := "!!int"
		if strings.ContainsAny(string(value), ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: string(value)}
	case bool:
		return boolNode(value)
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	default:
		return scalarNode(fmt.Sprint(value))
	}
}

func validateClashFields(n node.Node) error {
	bad := func(field string) error { return fmt.Errorf("%s cannot be represented for %s", field, n.Protocol) }
	if n.Protocol == node.ProtocolSOCKS5 || n.Protocol == node.ProtocolHTTP {
		typ := strings.ToLower(strings.TrimSpace(n.Transport.Type))
		if typ != "" && typ != "tcp" {
			return bad("transport")
		}
		if n.Transport.Path != "" || n.Transport.Host != "" || n.Transport.ServiceName != "" || len(n.Transport.Headers) > 0 {
			return bad("transport fields")
		}
		if n.Protocol == node.ProtocolSOCKS5 && (n.TLS.Enabled || n.TLS.ServerName != "" || n.TLS.Insecure || len(n.TLS.ALPN) > 0 || n.TLS.Fingerprint != "" || n.TLS.Reality != nil) {
			return bad("TLS fields")
		}
	}
	if n.Auth.Flow != "" && n.Protocol != node.ProtocolVLESS {
		return bad("flow")
	}
	if n.ProtocolOptions.PluginOpts != "" && n.ProtocolOptions.Plugin == "" {
		return bad("plugin-opts")
	}
	if (n.ProtocolOptions.Plugin != "" || n.ProtocolOptions.PluginOpts != "") && n.Protocol != node.ProtocolSS {
		return bad("plugin/plugin-opts")
	}
	if (n.ProtocolOptions.Obfs != "" || n.ProtocolOptions.ObfsPassword != "") && n.Protocol != node.ProtocolHysteria2 {
		return bad("obfs/obfs-password")
	}
	if n.ProtocolOptions.CongestionControl != "" && n.Protocol != node.ProtocolTUIC {
		return bad("congestion-controller")
	}
	if n.Protocol == node.ProtocolSS || n.Protocol == node.ProtocolSOCKS5 {
		if n.TLS.Enabled || n.TLS.ServerName != "" || n.TLS.Insecure || len(n.TLS.ALPN) > 0 || n.TLS.Fingerprint != "" || n.TLS.Reality != nil {
			return bad("TLS fields")
		}
	}
	typ := strings.ToLower(strings.TrimSpace(n.Transport.Type))
	if n.Transport.Host != "" && (typ == "tcp" || typ == "grpc") {
		return bad("host")
	}
	hasTransport := typ != "" || n.Transport.Path != "" || n.Transport.Host != "" || n.Transport.ServiceName != "" || len(n.Transport.Headers) > 0
	if typ != "" && typ != "tcp" && (n.Protocol == node.ProtocolSS || n.Protocol == node.ProtocolHysteria2 || n.Protocol == node.ProtocolTUIC || n.Protocol == node.ProtocolSOCKS5 || n.Protocol == node.ProtocolHTTP) {
		return bad("transport")
	}
	if hasTransport && typ != "tcp" && (n.Protocol == node.ProtocolSS || n.Protocol == node.ProtocolHysteria2 || n.Protocol == node.ProtocolTUIC) {
		if typ == "" || typ == "tcp" {
			return bad("transport fields")
		}
	}
	if typ == "" || typ == "tcp" {
		if n.Transport.Path != "" || n.Transport.Host != "" || n.Transport.ServiceName != "" || len(n.Transport.Headers) > 0 {
			return bad("transport fields")
		}
	}
	if len(n.Transport.Headers) > 0 && (typ == "grpc" || typ == "h2") {
		return bad("headers")
	}
	if n.Transport.ServiceName != "" && typ != "grpc" {
		return bad("serviceName")
	}
	return nil
}

func scalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func boolNode(value bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: fmt.Sprintf("%t", value)}
}

func mappingNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

func integerNode(value int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprintf("%d", value)}
}
