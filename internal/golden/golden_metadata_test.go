package golden

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/caigq99/SubForge/internal/parser"
	"github.com/caigq99/SubForge/internal/renderer"
	"gopkg.in/yaml.v3"
)

const fixedReferenceCommit = "db2bea4c84e7b14a73b8af9ab91f8500e4ac2d0b"

type goldenMetadata struct {
	SchemaVersion          int          `json:"schema_version"`
	ReferenceBackendCommit string       `json:"reference_backend_commit"`
	InputSample            inputSample  `json:"input_sample"`
	Producer               producerInfo `json:"producer"`
	RedactionRules         []string     `json:"redaction_rules"`
	GeneratedAtUTC         string       `json:"generated_at_utc"`
	GoldenFile             string       `json:"golden_file"`
}

type inputSample struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	File    string `json:"file"`
}

type producerInfo struct {
	Name       string          `json:"name"`
	Parameters json.RawMessage `json:"parameters"`
}

func TestGoldenMetadataAndFiles(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locating test source")
	}
	root := filepath.Join(filepath.Dir(source), "..", "..", "testdata", "golden")
	entries := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasSuffix(entry.Name(), "sample.json") {
			return nil
		}
		entries++
		validateGoldenMetadata(t, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if entries == 0 {
		t.Fatalf("no golden metadata found under %s", root)
	}
	validateSampleDirectories(t, root)
}

func TestGoldenCompatibility(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locating test source")
	}
	root := filepath.Join(filepath.Dir(source), "..", "..", "testdata", "golden")
	versions, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range versions {
		if !version.IsDir() {
			continue
		}
		dir := filepath.Join(root, version.Name())
		input, err := os.ReadFile(filepath.Join(dir, "input.yaml"))
		if err != nil {
			t.Fatalf("%s: parser input: %v", version.Name(), err)
		}
		nodes, err := parser.NewDefault().ParseText(string(input))
		if err != nil {
			t.Fatalf("%s: parse input: %v", version.Name(), err)
		}
		outputs, err := renderer.RenderAll(nodes)
		if err != nil {
			t.Fatalf("%s: render: %v", version.Name(), err)
		}
		for _, output := range outputs {
			file := "clash.yaml"
			if output.Target == renderer.TargetClash {
				want, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil {
					t.Fatalf("%s: read %s: %v", version.Name(), file, err)
				}
				compareClashSample(t, version.Name(), want, output.Body)
				continue
			}
			file = "v2rayn.txt"
			want, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				t.Fatalf("%s: read %s: %v", version.Name(), file, err)
			}
			compareV2rayNSample(t, version.Name(), want, output.Body)
		}
	}
}

func compareClashSample(t *testing.T, sample string, expected, actual []byte) {
	t.Helper()
	keep := func(name string) bool {
		// The reference Clash producer intentionally drops these unsupported nodes.
		if sample == "protocols-v1" {
			switch name {
			case "Forge VLESS Reality Flow", "Forge Hysteria2 Obfs", "Forge TUIC UDP":
				return false
			}
		}
		return true
	}
	e, err := filterClashProxies(expected, keep)
	if err != nil {
		t.Fatalf("%s: filter expected Clash proxies: %v", sample, err)
	}
	a, err := filterClashProxies(actual, keep)
	if err != nil {
		t.Fatalf("%s: filter actual Clash proxies: %v", sample, err)
	}
	differences, err := DiffClashYAML(e, a)
	if err != nil {
		t.Fatalf("%s: Clash diff: %v", sample, err)
	}
	if len(differences) != 0 {
		t.Errorf("%s: clash.yaml incompatibilities:\n%s", sample, FormatDifferences(differences))
	}
}

func filterClashProxies(data []byte, keep func(string) bool) ([]byte, error) {
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	proxies, ok := document["proxies"].([]any)
	if !ok {
		return nil, fmt.Errorf("proxies is not a sequence")
	}
	filtered := make([]any, 0, len(proxies))
	for _, item := range proxies {
		proxy, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("proxy is not a mapping")
		}
		name, _ := proxy["name"].(string)
		if keep(name) {
			filtered = append(filtered, proxy)
		}
	}
	document["proxies"] = filtered
	// SubForge intentionally adds import-ready groups and rules that are not in
	// the original proxies-only golden. Compatibility remains strict for the
	// core proxies sequence while these deliberate additions are checked by the
	// renderer tests.
	delete(document, "proxy-groups")
	delete(document, "rules")
	return yaml.Marshal(document)
}

func compareV2rayNSample(t *testing.T, sample string, expected, actual []byte) {
	t.Helper()
	e, err := decodeV2rayN(expected, "expected")
	if err != nil {
		t.Fatalf("%s: decode expected V2rayN: %v", sample, err)
	}
	a, err := decodeV2rayN(actual, "actual")
	if err != nil {
		t.Fatalf("%s: decode actual V2rayN: %v", sample, err)
	}
	if sample == "protocols-v1" {
		// The reference URI producer drops this HTTP/HTTPS node entirely.
		e = filterNamedURIs(e, "Forge HTTP Auth", "Forge HTTPS Auth")
		a = filterNamedURIs(a, "Forge HTTP Auth", "Forge HTTPS Auth")

		// The upstream SS plugin query serializes option order differently.
		a = normalizeNamedURI(a, "Forge SS Obfs", func(link *shareLink) {
			parts := strings.Split(link.query.Get("plugin"), ";")
			if len(parts) == 3 {
				link.query.Set("plugin", strings.Join([]string{parts[0], parts[2], parts[1]}, ";"))
			}
		})
		// Upstream omits the empty VMess type and VMess SNI.
		e = normalizeNamedURI(e, "Forge VMess WS TLS", func(link *shareLink) {
			if string(link.vmess["type"]) == `""` {
				delete(link.vmess, "type")
			}
		})
		a = normalizeNamedURI(a, "Forge VMess WS TLS", func(link *shareLink) { delete(link.vmess, "sni") })
		// Upstream VLESS Reality encodes an absent transport as undefined.
		e = normalizeNamedURI(e, "Forge VLESS Reality Flow", func(link *shareLink) {
			if link.query.Get("type") == "undefined" {
				link.query.Del("type")
			}
		})
		// Upstream omits VLESS Reality SNI/spider-x and emits a default transport type.
		a = normalizeNamedURI(a, "Forge VLESS Reality Flow", func(link *shareLink) {
			link.query.Del("sni")
			link.query.Del("spx")
			link.query.Del("type")
		})
		// Upstream omits the gRPC mode and VLESS gRPC SNI.
		e = normalizeNamedURI(e, "Forge VLESS gRPC TLS", func(link *shareLink) { link.query.Del("mode") })
		a = normalizeNamedURI(a, "Forge VLESS gRPC TLS", func(link *shareLink) { link.query.Del("sni") })
		// Upstream calls the TUIC TLS name sni instead of servername.
		a = normalizeNamedURI(a, "Forge TUIC UDP", func(link *shareLink) {
			if value := link.query.Get("sni"); value != "" {
				link.query.Set("servername", value)
				link.query.Del("sni")
			}
		})
		// Upstream leaves SOCKS credentials plain instead of Base64-encoding userinfo.
		a = normalizeNamedURI(a, "Forge SOCKS5 Auth", func(link *shareLink) {
			link.userinfo = base64.StdEncoding.EncodeToString([]byte(link.userinfo))
		})
	}
	if sample == "minimal-v1" {
		// Upstream omits the explicit SS udp=0 and preserves no VLESS SNI query field.
		e = normalizeNamedURI(e, "Forge SS", func(link *shareLink) { link.query.Del("udp") })
		a = normalizeNamedURI(a, "Forge VLESS", func(link *shareLink) { link.query.Del("sni") })
	}
	// URI scheme is the sole socks5-vs-socks spelling difference in this fixture.
	if sample == "protocols-v1" {
		for i, line := range e {
			if strings.HasPrefix(line, "socks://") {
				e[i] = "socks5://" + strings.TrimPrefix(line, "socks://")
			}
		}
	}
	differences, err := DiffV2rayN(encodeGoldenURIs(e), encodeGoldenURIs(a))
	if err != nil {
		t.Fatalf("%s: V2rayN diff: %v", sample, err)
	}
	if len(differences) != 0 {
		t.Errorf("%s: v2rayn.txt incompatibilities:\n%s", sample, FormatDifferences(differences))
	}
}

func filterNamedURIs(lines []string, excluded ...string) []string {
	names := make(map[string]struct{}, len(excluded))
	for _, name := range excluded {
		names[name] = struct{}{}
	}
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		link, err := parseShareLink(line)
		if err == nil {
			if _, ok := names[link.name]; ok {
				continue
			}
		}
		matched := false
		for name := range names {
			if strings.HasSuffix(line, "#"+url.PathEscape(name)) {
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		filtered = append(filtered, line)
	}
	return filtered
}

func encodeGoldenURIs(lines []string) []byte {
	return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n"))))
}

func normalizeNamedURI(lines []string, name string, normalize func(*shareLink)) []string {
	for i, line := range lines {
		link, err := parseShareLink(line)
		if err != nil || link.name != name {
			continue
		}
		normalize(&link)
		if link.scheme == "vmess" {
			payload, _ := json.Marshal(link.vmess)
			lines[i] = "vmess://" + base64.StdEncoding.EncodeToString(payload) + "#" + url.PathEscape(link.name)
		} else {
			parsed, err := url.Parse(line)
			if err == nil {
				parsed.RawQuery = link.query.Encode()
				if link.userinfo != "" {
					parsed.User = url.User(link.userinfo)
				}
				lines[i] = parsed.String()
			}
		}
	}
	return lines
}

var ipv4Literal = regexp.MustCompile(`(?:^|[^\d])(?:\d{1,3}\.){3}\d{1,3}(?:$|[^\d])`)
var ipv6Literal = regexp.MustCompile(`\[[0-9a-fA-F:]+\]`)

func validateSampleDirectories(t *testing.T, root string) {
	t.Helper()
	versions, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range versions {
		if !version.IsDir() {
			continue
		}
		dir := filepath.Join(root, version.Name())
		data, err := os.ReadFile(filepath.Join(dir, "sample.json"))
		if err != nil {
			t.Errorf("%s: sample.json: %v", version.Name(), err)
			continue
		}
		var sample struct {
			ID      string           `json:"id"`
			Version string           `json:"version"`
			Nodes   []map[string]any `json:"nodes"`
		}
		if err := json.Unmarshal(data, &sample); err != nil {
			t.Errorf("%s: invalid sample JSON: %v", version.Name(), err)
			continue
		}
		if sample.ID == "" || sample.Version == "" || len(sample.Nodes) == 0 {
			t.Errorf("%s: sample id/version/nodes are required", version.Name())
		}
		if _, err := os.Stat(filepath.Join(dir, "input.yaml")); err != nil {
			t.Errorf("%s: input.yaml is required: %v", version.Name(), err)
		}
		for i, n := range sample.Nodes {
			if n["name"] == nil || n["type"] == nil || n["server"] == nil || n["port"] == nil {
				t.Errorf("%s: node %d misses required producer fields", version.Name(), i)
			}
		}
		if ipv4Literal.Match(data) || ipv6Literal.Match(data) {
			t.Errorf("%s: sample contains an IP literal", version.Name())
		}
		for _, forbidden := range []string{"@gmail.com", "@outlook.com", "sk_live_", "ghp_", "AKIA"} {
			if strings.Contains(string(data), forbidden) {
				t.Errorf("%s: sample contains a real-credential marker %q", version.Name(), forbidden)
			}
		}
	}
}

func validateGoldenMetadata(t *testing.T, metadataPath string) {
	t.Helper()
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatal(err)
	}
	var metadata goldenMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		t.Fatalf("%s: invalid metadata JSON: %v", metadataPath, err)
	}
	if metadata.SchemaVersion != 1 {
		t.Errorf("%s: schema_version=%d, want 1", metadataPath, metadata.SchemaVersion)
	}
	if metadata.ReferenceBackendCommit != fixedReferenceCommit {
		t.Errorf("%s: reference_backend_commit=%q, want %q", metadataPath, metadata.ReferenceBackendCommit, fixedReferenceCommit)
	}
	if metadata.InputSample.ID == "" || metadata.InputSample.Version == "" || metadata.InputSample.File == "" {
		t.Errorf("%s: input_sample must include id, version, and file", metadataPath)
	}
	if metadata.Producer.Name == "" || len(metadata.Producer.Parameters) == 0 || string(metadata.Producer.Parameters) == "null" {
		t.Errorf("%s: producer name and parameters are required", metadataPath)
	}
	if len(metadata.RedactionRules) == 0 {
		t.Errorf("%s: redaction_rules must not be empty", metadataPath)
	}
	parsed, err := time.Parse(time.RFC3339, metadata.GeneratedAtUTC)
	if err != nil || !strings.HasSuffix(metadata.GeneratedAtUTC, "Z") || parsed.Location() != time.UTC {
		t.Errorf("%s: generated_at_utc must be an RFC3339 UTC timestamp ending in Z", metadataPath)
	}
	if metadata.GoldenFile == "" {
		t.Errorf("%s: golden_file is required", metadataPath)
		return
	}

	goldenPath := filepath.Join(filepath.Dir(metadataPath), metadata.GoldenFile)
	golden, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("%s: golden file %q: %v", metadataPath, metadata.GoldenFile, err)
	}
	if len(strings.TrimSpace(string(golden))) == 0 {
		t.Fatalf("%s: golden file %q is empty", metadataPath, metadata.GoldenFile)
	}
	switch filepath.Ext(metadata.GoldenFile) {
	case ".yaml":
		var document yaml.Node
		if err := yaml.Unmarshal(golden, &document); err != nil {
			t.Fatalf("%s: invalid Clash YAML: %v", metadataPath, err)
		}
	case ".txt":
		encoded := strings.Join(strings.Fields(string(golden)), "")
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			if decoded, err = base64.RawStdEncoding.DecodeString(encoded); err != nil {
				t.Fatalf("%s: V2rayN golden is not standard Base64: %v", metadataPath, err)
			}
		}
		if len(strings.TrimSpace(string(decoded))) == 0 {
			t.Fatalf("%s: decoded V2rayN golden is empty", metadataPath)
		}
	default:
		t.Fatalf("%s: unsupported golden extension %s", metadataPath, filepath.Ext(metadata.GoldenFile))
	}

	if filepath.Base(metadataPath) != metadata.GoldenFile+".json" {
		t.Errorf("%s: metadata filename must be <golden_file>.json", metadataPath)
	}
}
