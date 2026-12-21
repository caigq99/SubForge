package operator

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func applySort(input []node.Node, params string) ([]node.Node, error) {
	if params == "" {
		return (Sort{}).Apply(input, nil)
	}
	return (Sort{}).Apply(input, json.RawMessage(params))
}

func sortTestNode(id, name, protocol, server string, port int, sourceName, sourceType string, sourceIndex int, hasIndex bool) node.Node {
	return node.Node{
		ID:       id,
		Name:     name,
		Protocol: node.Protocol(protocol),
		Server:   server,
		Port:     port,
		Source: node.Source{
			Name:     sourceName,
			Type:     sourceType,
			Index:    sourceIndex,
			HasIndex: hasIndex,
		},
		Transport: node.Transport{Headers: map[string]string{"X-Test": id}},
		TLS:       node.TLS{ALPN: []string{"h2", id}, Reality: &node.Reality{PublicKey: id}},
		Extensions: map[string]json.RawMessage{
			"test": json.RawMessage(`{"id":"` + id + `"}`),
		},
	}
}

func sortIDs(nodes []node.Node) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	return ids
}

func TestSortTypeVersion(t *testing.T) {
	operator := Sort{}
	if operator.Type() != "sort" || operator.Version() != 1 {
		t.Fatalf("got %s v%d", operator.Type(), operator.Version())
	}
}

func TestSortFieldsAscendingAndDescending(t *testing.T) {
	base := []node.Node{
		sortTestNode("a", "z", "vmess", "z.example", 443, "z-feed", "sub", 2, true),
		sortTestNode("b", "a", "ss", "a.example", 80, "a-feed", "file", 0, true),
		sortTestNode("c", "m", "vless", "m.example", 22, "m-feed", "sub", 1, true),
	}
	fields := []struct {
		field string
		asc   []string
		desc  []string
	}{
		{"name", []string{"b", "c", "a"}, []string{"a", "c", "b"}},
		{"protocol", []string{"b", "c", "a"}, []string{"a", "c", "b"}},
		{"server", []string{"b", "c", "a"}, []string{"a", "c", "b"}},
		{"port", []string{"c", "b", "a"}, []string{"a", "b", "c"}},
		{"sourceName", []string{"b", "c", "a"}, []string{"a", "c", "b"}},
		{"sourceType", []string{"b", "a", "c"}, []string{"a", "c", "b"}},
		{"sourceIndex", []string{"b", "c", "a"}, []string{"a", "c", "b"}},
	}
	for _, test := range fields {
		t.Run(test.field, func(t *testing.T) {
			for _, tc := range []struct {
				name, params string
				want         []string
			}{
				{"asc", `{"keys":[{"field":"` + test.field + `"}]}`, test.asc},
				{"desc", `{"keys":[{"field":"` + test.field + `","order":"desc"}]}`, test.desc},
			} {
				t.Run(tc.name, func(t *testing.T) {
					got, err := applySort(base, tc.params)
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(sortIDs(got), tc.want) {
						t.Fatalf("got %v want %v", sortIDs(got), tc.want)
					}
				})
			}
		})
	}
}

func TestSortDefaultAndMultiKey(t *testing.T) {
	input := []node.Node{
		sortTestNode("1", "same", "vless", "z", 443, "feed-b", "sub", 1, true),
		sortTestNode("2", "same", "vless", "a", 443, "feed-a", "sub", 2, true),
		sortTestNode("3", "other", "vmess", "m", 80, "feed-a", "sub", 3, true),
	}
	for _, params := range []string{"", "{}"} {
		got, err := applySort(input, params)
		if err != nil {
			t.Fatalf("params %q: %v", params, err)
		}
		if !reflect.DeepEqual(sortIDs(got), []string{"3", "1", "2"}) {
			t.Fatalf("params %q: got %v", params, sortIDs(got))
		}
	}
	cases := []struct {
		name, params string
		want         []string
	}{
		{"source-name-then-name", `{"keys":[{"field":"sourceName"},{"field":"name"}]}`, []string{"3", "2", "1"}},
		{"protocol-then-port-desc", `{"keys":[{"field":"protocol"},{"field":"port","order":"desc"}]}`, []string{"1", "2", "3"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := applySort(input, tc.params)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(sortIDs(got), tc.want) {
				t.Fatalf("got %v want %v", sortIDs(got), tc.want)
			}
		})
	}
}

func TestSortStabilityAndStringRules(t *testing.T) {
	input := []node.Node{
		sortTestNode("first", "same", "vless", "z", 1, "", "", 0, false),
		sortTestNode("second", "same", "vless", "a", 2, "", "", 0, false),
		sortTestNode("third", "same", "vless", "m", 3, "", "", 0, false),
	}
	for _, order := range []string{"asc", "desc"} {
		got, err := applySort(input, `{"keys":[{"field":"name","order":"`+order+`"}]}`)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(sortIDs(got), []string{"first", "second", "third"}) {
			t.Fatalf("%s stability: got %v", order, sortIDs(got))
		}
	}

	stringsInput := []node.Node{
		sortTestNode("lower", "a", "vless", "", 0, "", "", 0, false),
		sortTestNode("upper", "A", "vless", "", 0, "", "", 0, false),
		sortTestNode("chinese", "中", "vless", "", 0, "", "", 0, false),
		sortTestNode("emoji", "😀", "vless", "", 0, "", "", 0, false),
		sortTestNode("number10", "节点10", "vless", "", 0, "", "", 0, false),
		sortTestNode("number2", "节点2", "vless", "", 0, "", "", 0, false),
	}
	got, err := applySort(stringsInput, `{"keys":[{"field":"name"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"upper", "lower", "chinese", "number10", "number2", "emoji"}; !reflect.DeepEqual(sortIDs(got), want) {
		t.Fatalf("byte-order names: got %v want %v", sortIDs(got), want)
	}
	if _, err := applySort(stringsInput, `{"natural":true}`); err == nil || !strings.Contains(err.Error(), "params.natural") {
		t.Fatalf("natural option error=%v", err)
	}
}

func TestSortSourceIndexMissingAndOrder(t *testing.T) {
	input := []node.Node{
		sortTestNode("missing", "", "", "", 0, "", "", 0, false),
		sortTestNode("zero", "", "", "", 0, "", "", 0, true),
		sortTestNode("two", "", "", "", 0, "", "", 2, true),
	}
	for _, tc := range []struct {
		order string
		want  []string
	}{
		{"asc", []string{"missing", "zero", "two"}},
		{"desc", []string{"two", "zero", "missing"}},
	} {
		got, err := applySort(input, `{"keys":[{"field":"sourceIndex","order":"`+tc.order+`"}]}`)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(sortIDs(got), tc.want) {
			t.Fatalf("%s: got %v want %v", tc.order, sortIDs(got), tc.want)
		}
	}
}

func TestSortValidationMatrix(t *testing.T) {
	tooMany := `{"keys":[` + strings.TrimRight(strings.Repeat(`{"field":"name"},`, 8), ",") + `,{"field":"port"}]}`
	cases := []struct {
		name, params, path string
	}{
		{"empty-keys", `{"keys":[]}`, "params.keys"},
		{"unknown-params", `{"wat":true}`, "params.wat"},
		{"unknown-field", `{"keys":[{"field":"wat"}]}`, "params.keys[0].field"},
		{"unknown-order", `{"keys":[{"field":"name","order":"wat"}]}`, "params.keys[0].order"},
		{"wrong-order-type", `{"keys":[{"field":"name","order":1}]}`, "params.keys[0].order"},
		{"unknown-key-field", `{"keys":[{"field":"name","wat":true}]}`, "params.keys[0].wat"},
		{"missing-field", `{"keys":[{"order":"asc"}]}`, "params.keys[0].field"},
		{"duplicate-field", `{"keys":[{"field":"name"},{"field":"name","order":"desc"}]}`, "params.keys[1].field"},
		{"too-many", tooMany, "params.keys"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := applySort(nil, tc.params); err == nil || !strings.Contains(err.Error(), tc.path) {
				t.Fatalf("error=%v, want path %q", err, tc.path)
			}
		})
	}
	for _, params := range []string{"null", "[]", `{"keys":null}`, `{"keys":[null]}`} {
		if _, err := applySort(nil, params); err == nil || !strings.Contains(err.Error(), "params") {
			t.Errorf("params %s error=%v", params, err)
		}
	}
}

func TestSortDoesNotModifyInputAndDeepCopies(t *testing.T) {
	input := []node.Node{
		sortTestNode("b", "b", "", "", 0, "", "", 0, false),
		sortTestNode("a", "a", "", "", 0, "", "", 0, false),
	}
	before := cloneNode(input[0])
	got, err := applySort(input, `{"keys":[{"field":"name"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input[0], before) || !reflect.DeepEqual(sortIDs(input), []string{"b", "a"}) {
		t.Fatal("input mutated")
	}
	got[0].Transport.Headers["X-Test"] = "changed"
	got[0].TLS.ALPN[0] = "changed"
	got[0].TLS.Reality.PublicKey = "changed"
	got[0].Extensions["test"][0] = 'x'
	if input[1].Transport.Headers["X-Test"] == "changed" || input[1].TLS.ALPN[0] == "changed" || input[1].TLS.Reality.PublicKey == "changed" || input[1].Extensions["test"][0] == 'x' {
		t.Fatal("returned nodes share nested values with input")
	}
	empty, err := applySort(nil, `{}`)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty=%#v err=%v", empty, err)
	}
	single, err := applySort(input[:1], `{}`)
	if err != nil || len(single) != 1 || single[0].ID != "b" {
		t.Fatalf("single=%#v err=%v", single, err)
	}
}

func TestSortProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(23))
	for round := 0; round < 100; round++ {
		input := make([]node.Node, rng.Intn(30))
		for i := range input {
			input[i] = sortTestNode(
				fmt.Sprintf("%d-%d", round, i),
				[]string{"a", "b", "c"}[rng.Intn(3)],
				[]string{"ss", "vmess", "vless"}[rng.Intn(3)],
				[]string{"a", "b", "c"}[rng.Intn(3)],
				rng.Intn(5),
				[]string{"feed-a", "feed-b"}[rng.Intn(2)],
				[]string{"file", "sub"}[rng.Intn(2)],
				rng.Intn(5),
				rng.Intn(2) == 0,
			)
		}
		before := make([]node.Node, len(input))
		for i, n := range input {
			before[i] = cloneNode(n)
		}
		params := `{"keys":[{"field":"sourceName"},{"field":"port","order":"desc"},{"field":"name"}]}`
		first, err := applySort(input, params)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(input, before) {
			t.Fatalf("round %d: input mutated", round)
		}
		counts := make(map[string]int, len(input))
		for _, n := range input {
			counts[n.ID]++
		}
		for _, n := range first {
			counts[n.ID]--
		}
		for id, count := range counts {
			if count != 0 {
				t.Fatalf("round %d: id %q count=%d, input=%v output=%v", round, id, count, sortIDs(input), sortIDs(first))
			}
		}
		cfg, err := decodeSortParams(json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i < len(first); i++ {
			if sortLess(first[i], first[i-1], cfg.keys) {
				t.Fatalf("round %d: output not ordered at %d", round, i)
			}
		}
		second, err := applySort(first, params)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("round %d: sort not idempotent", round)
		}
	}
}
