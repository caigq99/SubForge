package golden

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func v2sub(lines ...string) []byte {
	return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n"))))
}

func TestV2rayNDiffIdenticalAndEmpty(t *testing.T) {
	for _, pair := range [][2][]byte{{v2sub("vless://fake@node.invalid:443#alpha"), v2sub("vless://fake@node.invalid:443#alpha")}, {[]byte(" \n\t"), []byte("")}, {v2sub("", " "), []byte("")}} {
		got, err := DiffV2rayN(pair[0], pair[1])
		if err != nil || len(got) != 0 {
			t.Fatalf("got %v, %v", got, err)
		}
	}
}

func TestV2rayNDiffOrderAndFields(t *testing.T) {
	got, err := DiffV2rayN(v2sub("vless://id@a.invalid:443/path?x=old&gone=1#Old"), v2sub("vless://id@b.invalid:8443/other?x=new&added=2#New"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Difference{
		{Path: "entries[0].host", Kind: "value_mismatch", Expected: "a.invalid", Actual: "b.invalid"},
		{Path: "entries[0].port", Kind: "value_mismatch", Expected: "443", Actual: "8443"},
		{Path: "entries[0].path", Kind: "value_mismatch", Expected: "/path", Actual: "/other"},
		{Path: "entries[0].query.added", Kind: "extra", Actual: "2"},
		{Path: "entries[0].query.gone", Kind: "missing", Expected: "1"},
		{Path: "entries[0].query.x", Kind: "value_mismatch", Expected: "old", Actual: "new"},
		{Path: "entries[0].name", Kind: "value_mismatch", Expected: "Old", Actual: "New"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
	got, err = DiffV2rayN(v2sub("vless://a@one.invalid:443#one", "vless://b@two.invalid:443#two"), v2sub("vless://b@two.invalid:443#two", "vless://a@one.invalid:443#one"))
	if err != nil || len(got) != 6 || got[0].Path != "entries[0].userinfo" || got[3].Path != "entries[1].userinfo" {
		t.Fatalf("order diff: %#v %v", got, err)
	}
}

func TestV2rayNDiffQueryOrderingDuplicatesAndEscapes(t *testing.T) {
	got, err := DiffV2rayN(v2sub("trojan://pw@node.invalid:443?b=two&a=one&a=uno#My%20Node"), v2sub("trojan://pw@node.invalid:443?a=one&a=uno&b=two#My Node"))
	if err != nil || len(got) != 0 {
		t.Fatalf("equivalent links: %#v %v", got, err)
	}
	got, err = DiffV2rayN(v2sub("trojan://pw@node.invalid:443?a=x&a=y"), v2sub("trojan://pw@node.invalid:443?a=x&a=z"))
	want := []Difference{{Path: "entries[0].query.a", Kind: "value_mismatch", Expected: "x,y", Actual: "x,z"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("duplicate query: %#v %v", got, err)
	}
}

func TestV2rayNDiffVMessFieldsAndMalformed(t *testing.T) {
	e := base64.StdEncoding.EncodeToString([]byte(`{"ps":"Fake A","add":"a.invalid","port":443,"id":"fake-id"}`))
	a := base64.RawURLEncoding.EncodeToString([]byte(`{"id":"fake-id","port":8443,"add":"a.invalid","ps":"Fake B"}`))
	got, err := DiffV2rayN(v2sub("vmess://"+e), v2sub("vmess://"+a))
	want := []Difference{{Path: "entries[0].vmess.port", Kind: "value_mismatch", Expected: "443", Actual: "8443"}, {Path: "entries[0].vmess.ps", Kind: "value_mismatch", Expected: "Fake A", Actual: "Fake B"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("vmess: %#v %v", got, err)
	}
	reordered := base64.RawStdEncoding.EncodeToString([]byte(`{"port":443,"ps":"Fake A","id":"fake-id","add":"a.invalid"}`))
	got, err = DiffV2rayN(v2sub("vmess://"+e), v2sub("vmess://"+reordered))
	if err != nil || len(got) != 0 {
		t.Fatalf("field order: %#v %v", got, err)
	}
	got, err = DiffV2rayN(v2sub("vmess://bad!", "vless://id@ok.invalid:443"), v2sub("vmess://bad!", "vless://id@other.invalid:443"))
	if err != nil || len(got) != 2 || got[0].Kind != "invalid_link" || got[1].Path != "entries[1].host" {
		t.Fatalf("malformed continuation: %#v %v", got, err)
	}
}

func TestV2rayNDiffSSAndLengths(t *testing.T) {
	encoded := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:fake-pass"))
	got, err := DiffV2rayN(v2sub("ss://"+encoded+"@ss.invalid:8388#ss"), v2sub("ss://aes-256-gcm:fake-pass@ss.invalid:8388#ss"))
	if err != nil || len(got) != 0 {
		t.Fatalf("ss normalization: %#v %v", got, err)
	}
	got, err = DiffV2rayN(v2sub("http://u:p@one.invalid:80", "socks5://u:p@two.invalid:1080"), v2sub("http://u:p@one.invalid:80"))
	want := []Difference{{Path: "entries[1]", Kind: "missing", Expected: "socks5://u:p@two.invalid:1080"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("length: %#v %v", got, err)
	}
	got, err = DiffV2rayN(v2sub("http://u:p@one.invalid:80"), v2sub("http://u:p@one.invalid:80", "http://u:p@two.invalid:80"))
	if err != nil || len(got) != 1 || got[0].Kind != "extra" || got[0].Path != "entries[1]" {
		t.Fatalf("extra: %#v %v", got, err)
	}
}

func TestV2rayNDiffBadLinesAndDecodeErrors(t *testing.T) {
	got, err := DiffV2rayN(v2sub("not a uri", "madeup://x"), v2sub("not a uri", "madeup://x"))
	if err != nil || len(got) != 0 {
		t.Fatalf("identical bad lines: %#v %v", got, err)
	}
	got, err = DiffV2rayN(v2sub("not a uri"), v2sub("madeup://x"))
	if err != nil || len(got) != 1 || got[0].Kind != "invalid_link" {
		t.Fatalf("bad line: %#v %v", got, err)
	}
	if _, err = DiffV2rayN([]byte("%%%"), v2sub("")); err == nil || !strings.Contains(err.Error(), "expected") {
		t.Fatalf("expected decode error: %v", err)
	}
	if _, err = DiffV2rayN(v2sub(""), []byte("%%%")); err == nil || !strings.Contains(err.Error(), "actual") {
		t.Fatalf("actual decode error: %v", err)
	}
}

func TestV2rayNDiffBase64VariantsAndFormatting(t *testing.T) {
	plain := []byte("vless://id@node.invalid:443#A")
	std := base64.StdEncoding.EncodeToString(plain)
	urlSafe := base64.RawURLEncoding.EncodeToString(plain)
	got, err := DiffV2rayN([]byte(" \n"+std[:8]+"\t"+std[8:]+"\r\n"), []byte(urlSafe))
	if err != nil || len(got) != 0 {
		t.Fatalf("variants: %#v %v", got, err)
	}
	formatted := FormatDifferences([]Difference{{Path: "entries[0].port", Kind: "value_mismatch", Expected: "443", Actual: "8443"}})
	if formatted != "entries[0].port: value_mismatch (expected=\"443\", actual=\"8443\")" {
		t.Fatalf("format = %q", formatted)
	}
}
