package golden

import (
	"strings"
	"testing"
)

func TestClashDiffFieldOrderIgnored(t *testing.T) {
	expected := []byte(`proxies:
  - name: alpha
    type: vmess
    port: 443
    ws-opts:
      path: /alpha
      headers:
        Host: alpha.test
`)
	actual := []byte(`proxies:
  - ws-opts:
      headers:
        Host: alpha.test
      path: /alpha
    port: 443
    type: vmess
    name: alpha
`)

	differences, err := DiffClashYAML(expected, actual)
	if err != nil {
		t.Fatal(err)
	}
	if len(differences) != 0 {
		t.Fatalf("expected no differences, got %#v", differences)
	}
	if got := FormatDifferences(nil); got != "" {
		t.Fatalf("empty differences should format to empty string, got %q", got)
	}
}

func TestClashDiffNodeOrderProducesIndexedDifferences(t *testing.T) {
	expected := []byte(`proxies:
  - name: alpha
    port: 443
  - name: beta
    port: 8443
`)
	actual := []byte(`proxies:
  - name: beta
    port: 8443
  - name: alpha
    port: 443
`)

	got, err := DiffClashYAML(expected, actual)
	if err != nil {
		t.Fatal(err)
	}
	want := []Difference{
		{Path: "$.proxies[0].name", Kind: "value_mismatch", Expected: "alpha", Actual: "beta"},
		{Path: "$.proxies[0].port", Kind: "value_mismatch", Expected: "443", Actual: "8443"},
		{Path: "$.proxies[1].name", Kind: "value_mismatch", Expected: "beta", Actual: "alpha"},
		{Path: "$.proxies[1].port", Kind: "value_mismatch", Expected: "8443", Actual: "443"},
	}
	assertDifferences(t, want, got)
}

func TestClashDiffMissingExtraAndStableOrder(t *testing.T) {
	expected := []byte(`proxies:
  - name: alpha
    port: 443
    uuid: fake-alpha
`)
	actual := []byte(`proxies:
  - name: alpha
    port: 443
    server: alpha.test
    cipher: auto
`)

	got, err := DiffClashYAML(expected, actual)
	if err != nil {
		t.Fatal(err)
	}
	want := []Difference{
		{Path: "$.proxies[0].uuid", Kind: "missing", Expected: "fake-alpha"},
		{Path: "$.proxies[0].server", Kind: "extra", Actual: "alpha.test"},
		{Path: "$.proxies[0].cipher", Kind: "extra", Actual: "auto"},
	}
	assertDifferences(t, want, got)
}

func TestClashDiffValueTypeAndNestedPath(t *testing.T) {
	expected := []byte(`proxies:
  - name: alpha
    port: "443"
    ws-opts:
      path: /old
      x.y: expected
`)
	actual := []byte(`proxies:
  - name: alpha
    port: 443
    ws-opts:
      path: /new
      x.y: actual
`)

	got, err := DiffClashYAML(expected, actual)
	if err != nil {
		t.Fatal(err)
	}
	want := []Difference{
		{Path: "$.proxies[0].port", Kind: "type_mismatch", Expected: "443", Actual: "443"},
		{Path: "$.proxies[0].ws-opts.path", Kind: "value_mismatch", Expected: "/old", Actual: "/new"},
		{Path: "$.proxies[0].ws-opts[\"x.y\"]", Kind: "value_mismatch", Expected: "expected", Actual: "actual"},
	}
	assertDifferences(t, want, got)
}

func TestClashDiffSequenceLength(t *testing.T) {
	expected := []byte("proxies: [alpha, beta]\n")
	actual := []byte("proxies: [alpha, beta, gamma]\n")
	got, err := DiffClashYAML(expected, actual)
	if err != nil {
		t.Fatal(err)
	}
	want := []Difference{{Path: "$.proxies[2]", Kind: "extra", Actual: "gamma"}}
	assertDifferences(t, want, got)

	got, err = DiffClashYAML(actual, expected)
	if err != nil {
		t.Fatal(err)
	}
	want = []Difference{{Path: "$.proxies[2]", Kind: "missing", Expected: "gamma"}}
	assertDifferences(t, want, got)
}

func TestClashDiffEmptyNullAndTopLevelValues(t *testing.T) {
	got, err := DiffClashYAML([]byte(""), []byte("null\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("empty and null documents should compare equal, got %#v", got)
	}

	got, err = DiffClashYAML([]byte("null\n"), []byte("value: null\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Difference{{Path: "$", Kind: "type_mismatch", Expected: "null", Actual: "value: null"}}
	assertDifferences(t, want, got)

	got, err = DiffClashYAML([]byte("[alpha, beta]\n"), []byte("[alpha, gamma]\n"))
	if err != nil {
		t.Fatal(err)
	}
	want = []Difference{{Path: "$[1]", Kind: "value_mismatch", Expected: "beta", Actual: "gamma"}}
	assertDifferences(t, want, got)

	got, err = DiffClashYAML([]byte("enabled: true\n"), []byte("enabled: \"true\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	want = []Difference{{Path: "$.enabled", Kind: "type_mismatch", Expected: "true", Actual: "true"}}
	assertDifferences(t, want, got)
}

func TestClashDiffIntegerAndFloatTypes(t *testing.T) {
	got, err := DiffClashYAML([]byte("port: 443\n"), []byte("port: 443.0\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Difference{{Path: "$.port", Kind: "type_mismatch", Expected: "443", Actual: "443.0"}}
	assertDifferences(t, want, got)
}

func TestClashDiffParseErrorsIdentifySide(t *testing.T) {
	if _, err := DiffClashYAML([]byte("proxies: [\n"), []byte("proxies: []\n")); err == nil || !strings.Contains(err.Error(), "parse expected YAML") {
		t.Fatalf("expected expected-side parse error, got %v", err)
	}
	if _, err := DiffClashYAML([]byte("proxies: []\n"), []byte("proxies: [\n")); err == nil || !strings.Contains(err.Error(), "parse actual YAML") {
		t.Fatalf("expected actual-side parse error, got %v", err)
	}
}

func TestClashDiffRejectsMultipleDocuments(t *testing.T) {
	for name, input := range map[string][]byte{
		"expected": []byte("proxies: []\n---\nproxies: []\n"),
		"actual":   []byte("proxies: []\n---\nproxies: []\n"),
	} {
		t.Run(name, func(t *testing.T) {
			expected, actual := []byte("proxies: []\n"), []byte("proxies: []\n")
			if name == "expected" {
				expected = input
			} else {
				actual = input
			}
			_, err := DiffClashYAML(expected, actual)
			if err == nil || !strings.Contains(err.Error(), "multiple documents") {
				t.Fatalf("expected multiple-document error, got %v", err)
			}
			if !strings.Contains(err.Error(), "parse "+name+" YAML") {
				t.Fatalf("error does not identify %s side: %v", name, err)
			}
		})
	}
}

func TestClashDiffRejectsDuplicateKeys(t *testing.T) {
	_, err := DiffClashYAML([]byte("proxies:\n  - name: alpha\n    name: beta\n"), []byte("proxies: []\n"))
	if err == nil || !strings.Contains(err.Error(), "parse expected YAML") || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate-key error for expected side, got %v", err)
	}
}

func TestClashDiffFormatDifferences(t *testing.T) {
	differences := []Difference{
		{Path: "$.proxies[0].port", Kind: "type_mismatch", Expected: "443", Actual: "443"},
		{Path: "$.proxies[0].uuid", Kind: "missing", Expected: "fake-uuid"},
		{Path: "$.proxies[0].secret", Kind: "extra"},
	}
	want := "$.proxies[0].port: type_mismatch (expected=\"443\", actual=\"443\")\n" +
		"$.proxies[0].uuid: missing (expected=\"fake-uuid\", actual=<missing>)\n" +
		"$.proxies[0].secret: extra (expected=<missing>, actual=<missing>)"
	if got := FormatDifferences(differences); got != want {
		t.Fatalf("unexpected formatted differences:\n%s", got)
	}
}

func assertDifferences(t *testing.T, want, got []Difference) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("difference count = %d, want %d; got %#v", len(got), len(want), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("difference[%d] = %#v, want %#v", index, got[index], want[index])
		}
	}
}
