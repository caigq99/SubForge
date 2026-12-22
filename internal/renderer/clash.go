package renderer

import (
	"fmt"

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
	case node.ProtocolVMess, node.ProtocolVLESS:
		fields = append(fields, scalarNode("uuid"), scalarNode(n.Auth.UUID))
		if n.Protocol == node.ProtocolVMess && n.Auth.AlterID != 0 {
			fields = append(fields, scalarNode("alterId"), integerNode(n.Auth.AlterID))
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
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: fields}, nil
}

func scalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func integerNode(value int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprintf("%d", value)}
}
