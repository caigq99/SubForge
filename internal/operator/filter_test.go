package operator

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func filterTestNodes() []node.Node {
	udp := true
	return []node.Node{
		{
			ID: "one", Name: "Alpha-东京", Protocol: node.ProtocolHTTP, Server: "edge-one.example",
			Source:          node.Source{Type: "subscription", Name: "Primary Feed"},
			Transport:       node.Transport{Headers: map[string]string{"X-Test": "one"}},
			TLS:             node.TLS{ALPN: []string{"h2"}, Reality: &node.Reality{PublicKey: "key-one"}},
			ProtocolOptions: node.ProtocolOptions{UDP: &udp}, Extensions: map[string]json.RawMessage{"meta": json.RawMessage(`{"n":1}`)},
		},
		{
			ID: "two", Name: "beta-😀", Protocol: node.ProtocolSS, Server: "secure-two.example",
			Source: node.Source{Type: "file", Name: "Local File"},
		},
		{ID: "three", Name: "Gamma", Protocol: node.ProtocolVLESS, Server: "edge-three.example", Source: node.Source{Type: "remote", Name: "Secondary Feed"}},
	}
}

func applyFilterJSON(t *testing.T, input []node.Node, params string) ([]node.Node, error) {
	t.Helper()
	return (Filter{}).Apply(input, json.RawMessage(params))
}

func TestFilterTypeAndVersion(t *testing.T) {
	filter := Filter{}
	if filter.Type() != "filter" {
		t.Fatalf("type=%q", filter.Type())
	}
	if filter.Version() != 1 {
		t.Fatalf("version=%d", filter.Version())
	}
}

func TestFilterFieldAndMatchMatrix(t *testing.T) {
	nodes := filterTestNodes()
	tests := []struct {
		name   string
		params string
		wantID string
	}{
		{"name-contains", `{"rules":[{"field":"name","match":"contains","value":"alpha"}]}`, "one"},
		{"name-prefix", `{"rules":[{"field":"name","match":"prefix","value":"alpha"}]}`, "one"},
		{"name-suffix", `{"rules":[{"field":"name","match":"suffix","value":"东京"}]}`, "one"},
		{"name-equals", `{"rules":[{"field":"name","match":"equals","value":"alpha-东京"}]}`, "one"},
		{"name-regex", `{"rules":[{"field":"name","match":"regex","value":"东京$"}]}`, "one"},
		{"protocol-contains", `{"rules":[{"field":"protocol","match":"contains","value":"http"}]}`, "one"},
		{"protocol-prefix", `{"rules":[{"field":"protocol","match":"prefix","value":"HT"}]}`, "one"},
		{"protocol-suffix", `{"rules":[{"field":"protocol","match":"suffix","value":"less"}]}`, "three"},
		{"protocol-equals", `{"rules":[{"field":"protocol","match":"equals","value":"vless"}]}`, "three"},
		{"protocol-regex", `{"rules":[{"field":"protocol","match":"regex","value":"^VLESS$"}]}`, "three"},
		{"server-contains", `{"rules":[{"field":"server","match":"contains","value":"TWO"}]}`, "two"},
		{"server-prefix", `{"rules":[{"field":"server","match":"prefix","value":"EDGE-THREE"}]}`, "three"},
		{"server-suffix", `{"rules":[{"field":"server","match":"suffix","value":"one.example"}]}`, "one"},
		{"server-equals", `{"rules":[{"field":"server","match":"equals","value":"EDGE-ONE.EXAMPLE"}]}`, "one"},
		{"server-regex", `{"rules":[{"field":"server","match":"regex","value":"^edge-one"}]}`, "one"},
		{"sourceName-contains", `{"rules":[{"field":"sourceName","match":"contains","value":"primary"}]}`, "one"},
		{"sourceName-prefix", `{"rules":[{"field":"sourceName","match":"prefix","value":"LOCAL"}]}`, "two"},
		{"sourceName-suffix", `{"rules":[{"field":"sourceName","match":"suffix","value":"PRIMARY FEED"}]}`, "one"},
		{"sourceName-equals", `{"rules":[{"field":"sourceName","match":"equals","value":"secondary feed"}]}`, "three"},
		{"sourceName-regex", `{"rules":[{"field":"sourceName","match":"regex","value":"^Primary"}]}`, "one"},
		{"sourceType-contains", `{"rules":[{"field":"sourceType","match":"contains","value":"SUBSCR"}]}`, "one"},
		{"sourceType-prefix", `{"rules":[{"field":"sourceType","match":"prefix","value":"FILE"}]}`, "two"},
		{"sourceType-suffix", `{"rules":[{"field":"sourceType","match":"suffix","value":"TION"}]}`, "one"},
		{"sourceType-equals", `{"rules":[{"field":"sourceType","match":"equals","value":"file"}]}`, "two"},
		{"sourceType-regex", `{"rules":[{"field":"sourceType","match":"regex","value":"^sub"}]}`, "one"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := applyFilterJSON(t, nodes, tt.params)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].ID != tt.wantID {
				t.Fatalf("got IDs=%v want=%q", nodeIDs(got), tt.wantID)
			}
		})
	}
}

func TestFilterCaseSensitivityInvertAndLogic(t *testing.T) {
	nodes := filterTestNodes()
	tests := []struct {
		name   string
		params string
		want   []string
	}{
		{"contains-insensitive", `{"rules":[{"field":"name","match":"contains","value":"ALPHA"}]}`, []string{"one"}},
		{"contains-sensitive", `{"rules":[{"field":"name","match":"contains","value":"ALPHA","caseSensitive":true}]}`, []string{}},
		{"regex-insensitive", `{"rules":[{"field":"name","match":"regex","value":"ALPHA"}]}`, []string{"one"}},
		{"regex-sensitive", `{"rules":[{"field":"name","match":"regex","value":"ALPHA","caseSensitive":true}]}`, []string{}},
		{"invert", `{"rules":[{"field":"protocol","match":"equals","value":"http","invert":true}]}`, []string{"two", "three"}},
		{"logic-all", `{"logic":"all","rules":[{"field":"server","match":"prefix","value":"edge"},{"field":"sourceType","match":"equals","value":"subscription"}]}`, []string{"one"}},
		{"logic-any", `{"logic":"any","rules":[{"field":"name","match":"equals","value":"beta-😀"},{"field":"protocol","match":"equals","value":"vless"}]}`, []string{"two", "three"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := applyFilterJSON(t, nodes, tt.params)
			if err != nil {
				t.Fatal(err)
			}
			if ids := nodeIDs(got); !reflect.DeepEqual(ids, tt.want) {
				t.Fatalf("IDs=%v want=%v", ids, tt.want)
			}
		})
	}
}

func TestFilterPreservesOrderAndHandlesEmptyAndAllResults(t *testing.T) {
	nodes := filterTestNodes()
	got, err := applyFilterJSON(t, nodes, `{"rules":[{"field":"name","match":"regex","value":"^(alpha|beta|gamma)"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"one", "two", "three"}; !reflect.DeepEqual(nodeIDs(got), want) {
		t.Fatalf("order=%v want=%v", nodeIDs(got), want)
	}

	got, err = applyFilterJSON(t, nodes, `{"rules":[{"field":"name","match":"contains","value":"does-not-exist"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("all filtered result=%#v, want non-nil empty", got)
	}
	got, err = applyFilterJSON(t, nil, `{"rules":[{"field":"name","match":"contains","value":"anything"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("empty input result=%#v, want non-nil empty", got)
	}
}

func TestFilterDoesNotModifyInputOrShareNestedValues(t *testing.T) {
	input := filterTestNodes()
	before := cloneNode(input[0])
	got, err := applyFilterJSON(t, input, `{"rules":[{"field":"name","match":"equals","value":"alpha-东京"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input[0], before) {
		t.Fatalf("input changed: before=%#v after=%#v", before, input[0])
	}
	got[0].Name = "changed"
	got[0].Transport.Headers["X-Test"] = "changed"
	got[0].TLS.ALPN[0] = "changed"
	got[0].TLS.Reality.PublicKey = "changed"
	*got[0].ProtocolOptions.UDP = false
	got[0].Extensions["meta"][0] = '9'
	if input[0].Name == got[0].Name || input[0].Transport.Headers["X-Test"] == "changed" || input[0].TLS.ALPN[0] == "changed" || input[0].TLS.Reality.PublicKey == "changed" || *input[0].ProtocolOptions.UDP == false || input[0].Extensions["meta"][0] == '9' {
		t.Fatal("returned nodes share nested values with input")
	}
}

func TestFilterJSONRoundTripAndLiteralValue(t *testing.T) {
	params := json.RawMessage(`{"rules":[{"field":"name","match":"contains","value":".*+?"}]}`)
	var decoded any
	if err := json.Unmarshal(params, &decoded); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	input := []node.Node{{ID: "literal", Name: "prefix .*+? suffix"}, {ID: "regex", Name: "prefix abc suffix"}}
	got, err := (Filter{}).Apply(input, encoded)
	if err != nil {
		t.Fatal(err)
	}
	if ids := nodeIDs(got); !reflect.DeepEqual(ids, []string{"literal"}) {
		t.Fatalf("IDs=%v", ids)
	}
}

func TestFilterValidationMatrix(t *testing.T) {
	tests := []struct {
		name string
		json string
		path string
	}{
		{"params-null", `null`, "params"},
		{"params-array", `[]`, "params"},
		{"missing-rules", `{}`, "params.rules"},
		{"rules-null", `{"rules":null}`, "params.rules"},
		{"rules-empty", `{"rules":[]}`, "params.rules"},
		{"rules-too-many", `{"rules":[` + strings.TrimRight(strings.Repeat(`{"field":"name","match":"contains","value":"x"},`, maxFilterRules+1), ",") + `]}`, "params.rules"},
		{"unknown-param", `{"rules":[{"field":"name","match":"contains","value":"x"}],"extra":true}`, "params.extra"},
		{"logic-invalid", `{"logic":"one","rules":[{"field":"name","match":"contains","value":"x"}]}`, "params.logic"},
		{"logic-type", `{"logic":true,"rules":[{"field":"name","match":"contains","value":"x"}]}`, "params.logic"},
		{"rule-array-item", `{"rules":["bad"]}`, "params.rules[0]"},
		{"unknown-rule", `{"rules":[{"field":"name","match":"contains","value":"x","extra":true}]}`, "params.rules[0].extra"},
		{"missing-field", `{"rules":[{"match":"contains","value":"x"}]}`, "params.rules[0].field"},
		{"field-invalid", `{"rules":[{"field":"id","match":"contains","value":"x"}]}`, "params.rules[0].field"},
		{"match-invalid", `{"rules":[{"field":"name","match":"glob","value":"x"}]}`, "params.rules[0].match"},
		{"value-missing", `{"rules":[{"field":"name","match":"contains"}]}`, "params.rules[0].value"},
		{"value-empty", `{"rules":[{"field":"name","match":"contains","value":""}]}`, "params.rules[0].value"},
		{"value-control", `{"rules":[{"field":"name","match":"contains","value":"x\n"}]}`, "params.rules[0].value"},
		{"value-too-long", `{"rules":[{"field":"name","match":"contains","value":"` + strings.Repeat("x", maxFilterValueRunes+1) + `"}]}`, "params.rules[0].value"},
		{"case-sensitive-type", `{"rules":[{"field":"name","match":"contains","value":"x","caseSensitive":"no"}]}`, "params.rules[0].caseSensitive"},
		{"invert-type", `{"rules":[{"field":"name","match":"contains","value":"x","invert":1}]}`, "params.rules[0].invert"},
		{"bad-regex", `{"rules":[{"field":"name","match":"regex","value":"("}]}`, "params.rules[0].value"},
		{"lookahead", `{"rules":[{"field":"name","match":"regex","value":"(?=x)"}]}`, "params.rules[0].value"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := applyFilterJSON(t, nil, tt.json)
			if err == nil || !strings.Contains(err.Error(), tt.path) {
				t.Fatalf("err=%v, want path %q", err, tt.path)
			}
		})
	}
}

func nodeIDs(nodes []node.Node) []string {
	ids := make([]string, 0, len(nodes))
	for _, item := range nodes {
		ids = append(ids, item.ID)
	}
	return ids
}
