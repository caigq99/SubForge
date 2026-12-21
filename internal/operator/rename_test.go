package operator

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/caigq99/SubForge/internal/node"
)

func renameNodes(names ...string) []node.Node {
	out := make([]node.Node, len(names))
	for i, name := range names {
		out[i] = node.Node{ID: string(rune('a' + i)), Name: name, Protocol: node.ProtocolVLESS, Server: "host", Port: 443, Source: node.Source{Name: "feed", Type: "subscription"}}
	}
	return out
}

func applyRename(input []node.Node, params string) ([]node.Node, error) {
	return (Rename{}).Apply(input, json.RawMessage(params))
}

func TestRenameTypeVersion(t *testing.T) {
	r := Rename{}
	if r.Type() != "rename" || r.Version() != 1 {
		t.Fatalf("%s v%d", r.Type(), r.Version())
	}
}

func TestRenameTemplate(t *testing.T) {
	nodes := renameNodes("原名😀", "Second")
	tests := []struct {
		name, template string
		want           []string
	}{
		{"all-placeholders", "{name}|{index}|{index0}|{protocol}|{server}|{port}|{sourceName}|{sourceType}", []string{"原名😀|1|0|vless|host|443|feed|subscription", "Second|2|1|vless|host|443|feed|subscription"}},
		{"escaped-braces", "{{{name}}}", []string{"{原名😀}", "{Second}"}},
		{"indexes", "{index0}-{index}", []string{"0-1", "1-2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := applyRename(nodes, `{"template":"`+tt.template+`"}`)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(namesOf(got), tt.want) {
				t.Fatalf("got %v want %v", namesOf(got), tt.want)
			}
		})
	}
	if _, err := applyRename(nodes, `{"template":"{foo}"}`); err == nil || !strings.Contains(err.Error(), "params.template") {
		t.Fatalf("unknown placeholder error=%v", err)
	}
}

func TestRenameReplace(t *testing.T) {
	tests := []struct {
		name, params string
		input, want  []string
	}{
		{"groups", `{"mode":"replace","pattern":"(?P<word>[a-z]+)-(\\d+)","replacement":"${word}:$2"}`, []string{"ABC-12"}, []string{"ABC:12"}},
		{"delete", `{"mode":"replace","pattern":"-.*","replacement":""}`, []string{"name-tail"}, []string{"name"}},
		{"insensitive", `{"mode":"replace","pattern":"abc","replacement":"x"}`, []string{"ABC"}, []string{"x"}},
		{"js-specials-are-not-js", `{"mode":"replace","pattern":"(a)","replacement":"$&-$` + "`" + `-$'"}`, []string{"a"}, []string{"$&-$`-$'"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := applyRename(renameNodes(tt.input...), tt.params)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(namesOf(got), tt.want) {
				t.Fatalf("got %v want %v", namesOf(got), tt.want)
			}
		})
	}
	if _, err := applyRename(renameNodes("x"), `{"mode":"replace","pattern":"[","replacement":""}`); err == nil || !strings.Contains(err.Error(), "params.pattern") {
		t.Fatalf("regex error=%v", err)
	}
}

func TestRenameDecorationsAndCollisions(t *testing.T) {
	tests := []struct {
		name, params string
		input, want  []string
	}{
		{"decorations-trim", `{"template":"  {name}  ","prefix":" [ ","suffix":" ] "}`, []string{"中😀"}, []string{"[   中😀   ]"}},
		{"two", `{"template":"Same"}`, []string{"A", "B"}, []string{"Same", "Same 2"}},
		{"three", `{"template":"Same"}`, []string{"A", "B", "C"}, []string{"Same", "Same 2", "Same 3"}},
		{"chain-natural-reserved", `{"template":"{name}"}`, []string{"Name", "Name", "Name 2"}, []string{"Name", "Name 3", "Name 2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := applyRename(renameNodes(tt.input...), tt.params)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(namesOf(got), tt.want) {
				t.Fatalf("got %v want %v", namesOf(got), tt.want)
			}
		})
	}
}

func TestRenameValidationAndImmutability(t *testing.T) {
	params := []struct{ value, path string }{
		{`{"wat":1}`, "params.wat"}, {`{"template":" "}`, "params.template"}, {`{"template":"` + strings.Repeat("x", 257) + `"}`, "params.template"}, {`{"mode":"bad","template":"x"}`, "params.mode"},
		{`{"mode":"replace","pattern":"` + strings.Repeat("x", 513) + `","replacement":"x"}`, "params.pattern"},
	}
	for _, tt := range params {
		if _, err := applyRename(nil, tt.value); err == nil || !strings.Contains(err.Error(), tt.path) {
			t.Errorf("%s: error=%v", tt.path, err)
		}
	}
	for _, tt := range []struct {
		name, params string
		input        []node.Node
	}{
		{"empty", `{"template":""}`, renameNodes("x")},
		{"long", `{"template":"` + strings.Repeat("x", 257) + `"}`, renameNodes("x")},
		{"control", `{"template":"x\n"}`, renameNodes("x")},
	} {
		_, err := applyRename(tt.input, tt.params)
		if err == nil {
			t.Errorf("%s expected error", tt.name)
		}
	}
	input := renameNodes("旧名", "另一个")
	before, _ := json.Marshal(input)
	got, err := applyRename(input, `{"template":"{index}-{name}"}`)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(input)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("input mutated")
	}
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("order/fields lost: %#v", got)
	}
	empty, err := applyRename(nil, `{"template":"{name}"}`)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty=%v err=%v", empty, err)
	}
}

func namesOf(nodes []node.Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.Name
	}
	return out
}
