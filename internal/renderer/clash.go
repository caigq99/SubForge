package renderer

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/caigq99/SubForge/internal/node"
	"gopkg.in/yaml.v3"
)

// RenderClash renders the basic Clash proxy list for nodes in input order.
func RenderClash(nodes []node.Node) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.DocumentNode}
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	root.Content = []*yaml.Node{mapping}
	proxies := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	mapping.Content = append(mapping.Content, scalarNode("proxies"), proxies)

	for index, original := range nodes {
		if err := validateClashFields(original); err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		normalized, err := original.Normalize()
		if err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		proxy, err := clashProxy(normalized)
		if err != nil {
			return nil, fmt.Errorf("node %d: %w", index, err)
		}
		proxies.Content = append(proxies.Content, proxy)
	}

	return yaml.Marshal(root)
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
		if n.Protocol == node.ProtocolVMess && n.Auth.AlterID != 0 {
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
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: fields}, nil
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
	if n.TLS.Enabled || n.Protocol == node.ProtocolTrojan || n.Protocol == node.ProtocolHysteria2 || n.Protocol == node.ProtocolTUIC || n.TLS.Reality != nil {
		fields = append(fields, scalarNode("tls"), boolNode(true))
	}
	if n.TLS.ServerName != "" {
		key := "sni"
		if n.Protocol == node.ProtocolVMess || n.Protocol == node.ProtocolVLESS {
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
		fields = append(fields, scalarNode("reality-opts"), reality)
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
		fields = append(fields, scalarNode("ws-opts"), ws)
	case "grpc":
		grpc := mappingNode()
		grpc.Content = append(grpc.Content, scalarNode("grpc-service-name"), scalarNode(n.Transport.ServiceName))
		fields = append(fields, scalarNode("grpc-opts"), grpc)
	case "h2":
		h2 := mappingNode()
		if n.Transport.Host != "" {
			h2.Content = append(h2.Content, scalarNode("host"), scalarNode(n.Transport.Host))
		}
		if n.Transport.Path != "" {
			h2.Content = append(h2.Content, scalarNode("path"), scalarNode(n.Transport.Path))
		}
		fields = append(fields, scalarNode("h2-opts"), h2)
	}
	return fields
}

func transportHeaders(transport node.Transport) *yaml.Node {
	headers := mappingNode()
	hostPresent := false
	for key, value := range transport.Headers {
		if strings.EqualFold(key, "Host") {
			hostPresent = true
		}
		headers.Content = append(headers.Content, scalarNode(key), scalarNode(value))
	}
	if transport.Host != "" && !hostPresent {
		headers.Content = append(headers.Content, scalarNode("Host"), scalarNode(transport.Host))
	}
	return headers
}

func pluginOptsNode(value string) *yaml.Node {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "{") {
		var object map[string]any
		if json.Unmarshal([]byte(trimmed), &object) == nil {
			encoded, _ := yaml.Marshal(object)
			var document yaml.Node
			if yaml.Unmarshal(encoded, &document) == nil && len(document.Content) == 1 {
				return document.Content[0]
			}
		}
	}
	return scalarNode(value)
}

func validateClashFields(n node.Node) error {
	bad := func(field string) error { return fmt.Errorf("%s cannot be represented for %s", field, n.Protocol) }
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
	if hasTransport && (n.Protocol == node.ProtocolSS || n.Protocol == node.ProtocolHysteria2 || n.Protocol == node.ProtocolTUIC || n.Protocol == node.ProtocolSOCKS5 || n.Protocol == node.ProtocolHTTP) {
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
