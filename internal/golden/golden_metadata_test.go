package golden

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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
