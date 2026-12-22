package renderer

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
	"gopkg.in/yaml.v3"
)

func producerFixtures() []node.Node {
	return []node.Node{
		{Name: "first", Protocol: node.ProtocolSS, Server: "one.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-password-one"}},
		{Name: "second", Protocol: node.ProtocolVLESS, Server: "two.example", Port: 443, Auth: node.Auth{UUID: "11111111-1111-4111-8111-111111111111"}},
	}
}

func TestRenderAllContract(t *testing.T) {
	nodes := producerFixtures()
	original := cloneProducerNodes(nodes)
	outputs, err := RenderAll(nodes)
	if err != nil {
		t.Fatal(err)
	}
	if len(outputs) != 2 || outputs[0].Target != TargetClash || outputs[1].Target != TargetV2rayN {
		t.Fatalf("targets/order = %#v", outputs)
	}
	wantTypes := []string{"text/yaml; charset=utf-8", "text/plain; charset=utf-8"}
	for i, output := range outputs {
		if output.ContentType != wantTypes[i] || output.NodeCount != len(nodes) {
			t.Errorf("output %s: ContentType=%q NodeCount=%d", output.Target, output.ContentType, output.NodeCount)
		}
	}
	var document struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(outputs[0].Body, &document); err != nil {
		t.Fatal(err)
	}
	links, err := DecodeV2rayN(outputs[1].Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Proxies) != len(nodes) || len(links) != len(nodes) {
		t.Fatalf("decoded output lengths: clash=%d v2rayn=%d", len(document.Proxies), len(links))
	}
	for i, expected := range nodes {
		if document.Proxies[i].Name != expected.Name {
			t.Errorf("Clash name[%d]=%q, want %q", i, document.Proxies[i].Name, expected.Name)
		}
		if !strings.HasSuffix(links[i], "#"+expected.Name) {
			t.Errorf("V2rayN link[%d]=%q, want name %q", i, links[i], expected.Name)
		}
	}
	if !reflect.DeepEqual(nodes, original) {
		t.Fatal("RenderAll modified input nodes")
	}
	again, err := RenderAll(nodes)
	if err != nil {
		t.Fatal(err)
	}
	for i := range outputs {
		if !reflect.DeepEqual(outputs[i].Body, again[i].Body) {
			t.Errorf("output %s is nondeterministic", outputs[i].Target)
		}
	}
}

func TestRenderTargetErrorsAndAtomicFailure(t *testing.T) {
	if _, err := ParseTarget("unknown"); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("ParseTarget error = %v", err)
	}
	if _, err := Render(Target("unknown"), nil); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("Render error = %v", err)
	}
	udp := true
	nodes := append(producerFixtures(), node.Node{Name: "udp-node", Protocol: node.ProtocolSS, Server: "udp.example", Port: 8388, Auth: node.Auth{Cipher: "aes-128-gcm", Password: "fake-udp-password"}, ProtocolOptions: node.ProtocolOptions{UDP: &udp}})
	outputs, err := RenderAll(nodes)
	if outputs != nil {
		t.Fatalf("partial outputs returned on failure: %#v", outputs)
	}
	var renderErr *RenderError
	if !errors.As(err, &renderErr) {
		t.Fatalf("error type = %T, want *RenderError", err)
	}
	if renderErr.Target != TargetV2rayN || renderErr.Index != 2 {
		t.Fatalf("RenderError = %#v, want target v2rayn index 2", renderErr)
	}
	if strings.Contains(err.Error(), "fake-udp-password") {
		t.Fatalf("error leaked credential: %v", err)
	}
}

func TestRenderAllEmpty(t *testing.T) {
	outputs, err := RenderAll(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(outputs) != 2 {
		t.Fatalf("got %d outputs", len(outputs))
	}
	for _, output := range outputs {
		if output.NodeCount != 0 || output.Body == nil {
			t.Errorf("empty output = %#v", output)
		}
	}
}

func cloneProducerNodes(nodes []node.Node) []node.Node {
	result := append([]node.Node(nil), nodes...)
	for i := range result {
		result[i].TLS.ALPN = append([]string(nil), nodes[i].TLS.ALPN...)
		if nodes[i].ProtocolOptions.UDP != nil {
			value := *nodes[i].ProtocolOptions.UDP
			result[i].ProtocolOptions.UDP = &value
		}
		if nodes[i].TLS.Reality != nil {
			reality := *nodes[i].TLS.Reality
			result[i].TLS.Reality = &reality
		}
		if nodes[i].Transport.Headers != nil {
			result[i].Transport.Headers = make(map[string]string, len(nodes[i].Transport.Headers))
			for key, value := range nodes[i].Transport.Headers {
				result[i].Transport.Headers[key] = value
			}
		}
	}
	return result
}
