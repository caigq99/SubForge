package operator

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func pipelineConfig(steps ...string) json.RawMessage {
	return json.RawMessage(`{"operators":[` + strings.Join(steps, ",") + `]}`)
}

func TestPipelineSequence(t *testing.T) {
	input := []node.Node{
		{ID: "b", Name: "keep-B", Protocol: node.ProtocolHTTP, Server: "b.example", Port: 80},
		{ID: "drop", Name: "discard", Protocol: node.ProtocolHTTP, Server: "drop.example", Port: 80},
		{ID: "duplicate", Name: "keep-B", Protocol: node.ProtocolHTTP, Server: "b.example", Port: 80},
		{ID: "a", Name: "keep-A", Protocol: node.ProtocolHTTP, Server: "a.example", Port: 80},
		{ID: "c", Name: "keep-C", Protocol: node.ProtocolHTTP, Server: "c.example", Port: 80},
	}
	before, _ := json.Marshal(input)
	steps := []string{
		`{"type":"filter","version":1,"params":{"rules":[{"field":"name","match":"prefix","value":"keep-"}]}}`,
		`{"type":"rename","version":1,"params":{"template":"{name}-{index}"}}`,
		`{"type":"dedupe","version":1}`,
		`{"type":"sort","version":1}`,
	}
	checks := []struct{ ids, names []string }{
		{[]string{"b", "duplicate", "a", "c"}, []string{"keep-B", "keep-B", "keep-A", "keep-C"}},
		{[]string{"b", "duplicate", "a", "c"}, []string{"keep-B-1", "keep-B-2", "keep-A-3", "keep-C-4"}},
		{[]string{"b", "a", "c"}, []string{"keep-B-1", "keep-A-3", "keep-C-4"}},
		{[]string{"a", "b", "c"}, []string{"keep-A-3", "keep-B-1", "keep-C-4"}},
	}
	for i, check := range checks {
		config := pipelineConfig(steps[:i+1]...)
		saved := bytes.Clone(config)
		got, err := Run(input, config)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(nodeIDs(got), check.ids) || !reflect.DeepEqual(namesOf(got), check.names) {
			t.Fatalf("step %d: ids=%v names=%v", i, nodeIDs(got), namesOf(got))
		}
		if !bytes.Equal(config, saved) {
			t.Fatal("config mutated")
		}
	}
	after, _ := json.Marshal(input)
	if !bytes.Equal(before, after) {
		t.Fatal("input mutated")
	}

	// Sorting before index-based renaming changes the names, not just order.
	first, err := Run(input, pipelineConfig(steps...))
	if err != nil {
		t.Fatal(err)
	}
	second, err := Run(input, pipelineConfig(steps[0], steps[3], steps[2], steps[1]))
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(first, second) || !reflect.DeepEqual(namesOf(second), []string{"keep-A-1", "keep-B-2", "keep-C-3"}) {
		t.Fatalf("reordered pipeline names=%v", namesOf(second))
	}
}

func TestPipelinePassThroughDeepCopy(t *testing.T) {
	for _, config := range []string{`{}`, `{"operators":[]}`} {
		input := filterTestNodes()
		before, _ := json.Marshal(input)
		got, err := Run(input, json.RawMessage(config))
		if err != nil || !reflect.DeepEqual(input, got) {
			t.Fatalf("pass-through=%v err=%v", got, err)
		}
		got[0].Name = "changed"
		got[0].Transport.Headers["X-Test"] = "changed"
		got[0].TLS.ALPN[0] = "changed"
		got[0].TLS.Reality.PublicKey = "changed"
		*got[0].ProtocolOptions.UDP = false
		got[0].Extensions["meta"][0] = 'x'
		after, _ := json.Marshal(input)
		if !bytes.Equal(before, after) {
			t.Fatal("pass-through shares reference fields with input")
		}
		for _, empty := range [][]node.Node{nil, {}} {
			got, err := Run(empty, json.RawMessage(config))
			if err != nil || got == nil || len(got) != 0 {
				t.Fatalf("empty=%#v err=%v", got, err)
			}
		}
	}
}

func TestPipelineErrorMatrix(t *testing.T) {
	const secret = "PARAMS-SENTINEL"
	wrap := func(step string) string {
		return string(pipelineConfig(`{"type":"sort","version":1}`, step))
	}
	cases := []struct{ name, config, field string }{
		{"unknown-type", wrap(`{"type":"unknown","version":1,"params":{"value":"` + secret + `"}}`), "operators[1].type"},
		{"script", wrap(`{"type":"script","version":1,"params":{"code":"` + secret + `"}}`), "operators[1].type"},
		{"unknown-version", wrap(`{"type":"filter","version":2,"params":{"value":"` + secret + `"}}`), "operators[1].version"},
		{"missing-type", wrap(`{"version":1}`), "operators[1].type"},
		{"empty-type", wrap(`{"type":"","version":1}`), "operators[1].type"},
		{"non-string-type", wrap(`{"type":1,"version":1}`), "operators[1].type"},
		{"null-type", wrap(`{"type":null,"version":1}`), "operators[1].type"},
		{"missing-version", wrap(`{"type":"sort"}`), "operators[1].version"},
		{"zero-version", wrap(`{"type":"sort","version":0}`), "operators[1].version"},
		{"negative-version", wrap(`{"type":"sort","version":-1}`), "operators[1].version"},
		{"fraction-version", wrap(`{"type":"sort","version":1.5}`), "operators[1].version"},
		{"string-version", wrap(`{"type":"sort","version":"1"}`), "operators[1].version"},
		{"null-version", wrap(`{"type":"sort","version":null}`), "operators[1].version"},
		{"bool-version", wrap(`{"type":"sort","version":true}`), "operators[1].version"},
		{"overflow-version", wrap(`{"type":"sort","version":999999999999999999999999}`), "operators[1].version"},
		{"operators-object", `{"operators":{}}`, "operators"},
		{"operators-null", `{"operators":null}`, "operators"},
		{"operators-string", `{"operators":"` + secret + `"}`, "operators"},
		{"step-string", wrap(`"` + secret + `"`), "operators[1]"},
		{"step-array", wrap(`[]`), "operators[1]"},
		{"step-null", wrap(`null`), "operators[1]"},
		{"unknown-step-field", wrap(`{"type":"sort","version":1,"code":"` + secret + `"}`), "operators[1].code"},
		{"unknown-config-field", `{"extra":"` + secret + `"}`, "config.extra"},
		{"params-null", wrap(`{"type":"sort","version":1,"params":null}`), "operators[1].params"},
		{"params-array", wrap(`{"type":"sort","version":1,"params":[]}`), "operators[1].params"},
		{"params-string", wrap(`{"type":"sort","version":1,"params":"` + secret + `"}`), "operators[1].params"},
		{"too-many", `{"operators":[` + strings.TrimSuffix(strings.Repeat(`{"type":"sort","version":1},`, MaxPipelineOperators+1), ",") + `]}`, "operators"},
		{"config-array", `[]`, "config"},
		{"config-null", `null`, "config"},
		{"config-bool", `true`, "config"},
		{"config-number", `1`, "config"},
		{"config-string", `"` + secret + `"`, "config"},
		{"config-empty", ``, "config"},
		{"config-invalid", `{"operators":`, "config"},
		{"config-trailing", `{} {}`, "config"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := json.RawMessage(tc.config)
			before := bytes.Clone(config)
			got, runErr := Run(filterTestNodes(), config)
			if got != nil {
				t.Fatal("failure returned partial result")
			}
			for _, err := range []error{runErr, Validate(config)} {
				var field *FieldError
				if err == nil || !strings.Contains(err.Error(), tc.field) || !errors.As(err, &field) || field.Field != tc.field {
					t.Fatalf("err=%v want field=%s", err, tc.field)
				}
				if strings.Contains(err.Error(), secret) {
					t.Fatal("error leaked params")
				}
				if tc.name == "unknown-type" || tc.name == "script" {
					if !strings.Contains(err.Error(), "supported types: dedupe, filter, rename, sort") {
						t.Fatalf("missing supported types: %v", err)
					}
				}
				if tc.name == "unknown-version" && !strings.Contains(err.Error(), "filter; supported versions: [1]") {
					t.Fatalf("missing supported versions: %v", err)
				}
			}
			if !bytes.Equal(config, before) {
				t.Fatal("validation changed config")
			}
		})
	}
	limit := strings.TrimSuffix(strings.Repeat(`{"type":"sort","version":1},`, MaxPipelineOperators), ",")
	if err := Validate(json.RawMessage(`{"operators":[` + limit + `]}`)); err != nil {
		t.Fatalf("exactly max operators: %v", err)
	}
}

func TestPipelineFailureUnwrapAndPreflight(t *testing.T) {
	input := filterTestNodes()
	before, _ := json.Marshal(input)
	config := pipelineConfig(`{"type":"sort","version":1}`, `{"type":"rename","version":1,"params":{"mode":"replace","pattern":"[PARAMS-SENTINEL","replacement":""}}`)
	got, err := Run(input, config)
	var step *PipelineError
	var field *FieldError
	if got != nil || !errors.As(err, &step) || step.Index != 1 || step.Type != "rename" || !strings.Contains(err.Error(), "operators[1] (rename)") {
		t.Fatalf("result=%v error=%v", got, err)
	}
	if !errors.As(err, &field) || field.Field != "params.pattern" || !errors.Is(err, errors.Unwrap(err)) {
		t.Fatalf("lost underlying error: %v", err)
	}
	if strings.Contains(err.Error(), "PARAMS-SENTINEL") {
		t.Fatal("outer error exposed regex content")
	}
	after, _ := json.Marshal(input)
	if !bytes.Equal(before, after) {
		t.Fatal("failed run changed input")
	}
	// Registry/structure checks precede even the first step's params validation.
	preflight := pipelineConfig(`{"type":"filter","version":1}`, `{"type":"script","version":1}`)
	for _, err := range []error{Validate(preflight), func() error { _, err := Run(input, preflight); return err }()} {
		if err == nil || !strings.Contains(err.Error(), "operators[1].type") {
			t.Fatalf("preflight error=%v", err)
		}
	}
}

func TestPipelineValidate(t *testing.T) {
	valid := pipelineConfig(
		`{"type":"filter","version":1,"params":{"rules":[{"field":"name","match":"equals","value":"x"}]}}`,
		`{"type":"rename","version":1,"params":{"template":"{index}-{name}"}}`,
		`{"type":"dedupe","version":1}`, `{"type":"sort","version":1}`,
	)
	before := bytes.Clone(valid)
	for i := 0; i < 3; i++ {
		if err := Validate(valid); err != nil {
			t.Fatal(err)
		}
		got, err := Run(nil, valid)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty pipeline result=%#v err=%v", got, err)
		}
	}
	if !bytes.Equal(before, valid) {
		t.Fatal("Validate changed config")
	}
	for _, tc := range []struct{ typ, params, field string }{
		{"filter", `{}`, "params.rules"},
		{"rename", `{}`, "params.template"},
		{"rename", `{"template":"{unknown}"}`, "params.template"},
		{"dedupe", `{"keep":"invalid"}`, "params.keep"},
		{"sort", `{"keys":[]}`, "params.keys"},
	} {
		config := pipelineConfig(`{"type":"` + tc.typ + `","version":1,"params":` + tc.params + `}`)
		var located *FieldError
		if err := Validate(config); !errors.As(err, &located) || located.Field != tc.field {
			t.Fatalf("%s validation error=%v", tc.typ, err)
		}
	}
	for _, typ := range []string{"dedupe", "sort"} {
		omitted, err := Run(nil, pipelineConfig(`{"type":"`+typ+`","version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		explicit, err := Run(nil, pipelineConfig(`{"type":"`+typ+`","version":1,"params":{}}`))
		if err != nil || !reflect.DeepEqual(omitted, explicit) {
			t.Fatalf("omitted params differs from {}: %v", err)
		}
	}
	// Empty-input validation intentionally cannot check generated node names.
	dependent := pipelineConfig(`{"type":"rename","version":1,"params":{"template":"{name}"}}`)
	if err := Validate(dependent); err != nil {
		t.Fatal(err)
	}
	if got, err := Run([]node.Node{{}}, dependent); err == nil || got != nil {
		t.Fatal("Run failed to check node-dependent error")
	}
}

func TestPipelinePassThroughPreservesEmptyReferences(t *testing.T) {
	input := []node.Node{{
		Transport:  node.Transport{Headers: map[string]string{}},
		TLS:        node.TLS{ALPN: []string{}},
		Extensions: map[string]json.RawMessage{"empty": {}, "nil": nil},
	}}
	for _, config := range []string{`{}`, `{"operators":[]}`} {
		got, err := Run(input, json.RawMessage(config))
		if err != nil || !reflect.DeepEqual(got, input) {
			t.Fatalf("pass-through changed nil/empty values: %#v err=%v", got, err)
		}
		got[0].Transport.Headers["new"] = "value"
		got[0].Extensions["new"] = json.RawMessage(`1`)
		if len(input[0].Transport.Headers) != 0 || len(input[0].Extensions) != 2 {
			t.Fatal("pass-through shares empty maps")
		}
	}
}
