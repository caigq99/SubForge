package golden

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DiffV2rayN compares decoded share links in order. Differences can include
// node credentials; use this only with sanitized golden samples.
// Base64 accepts standard or URL-safe alphabets, with optional padding, and
// ignores whitespace, matching renderer.DecodeV2rayN. Empty decoded lines are ignored.
func DiffV2rayN(expected, actual []byte) ([]Difference, error) {
	expectedLines, err := decodeV2rayN(expected, "expected")
	if err != nil {
		return nil, err
	}
	actualLines, err := decodeV2rayN(actual, "actual")
	if err != nil {
		return nil, err
	}

	var differences []Difference
	common := len(expectedLines)
	if len(actualLines) < common {
		common = len(actualLines)
	}
	for i := 0; i < common; i++ {
		compareV2rayNLink(&differences, i, expectedLines[i], actualLines[i])
	}
	for i := common; i < len(expectedLines); i++ {
		differences = append(differences, Difference{Path: entryPath(i), Kind: "missing", Expected: expectedLines[i]})
	}
	for i := common; i < len(actualLines); i++ {
		differences = append(differences, Difference{Path: entryPath(i), Kind: "extra", Actual: actualLines[i]})
	}
	return differences, nil
}

func decodeV2rayN(data []byte, side string) ([]string, error) {
	if strings.TrimSpace(string(data)) == "" {
		return []string{}, nil
	}
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, string(data))
	var decoded []byte
	var err error
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		decoded, err = encoding.DecodeString(compact)
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("decode %s V2rayN Base64: invalid data", side)
	}
	if !utf8.Valid(decoded) {
		return nil, fmt.Errorf("decode %s V2rayN Base64: decoded data is not UTF-8", side)
	}
	lines := strings.Split(string(decoded), "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line != "" {
			result = append(result, line)
		}
	}
	return result, nil
}

func entryPath(index int) string { return fmt.Sprintf("entries[%d]", index) }

func compareV2rayNLink(differences *[]Difference, index int, expected, actual string) {
	path := entryPath(index)
	e, eErr := parseShareLink(expected)
	a, aErr := parseShareLink(actual)
	if eErr != nil || aErr != nil {
		if expected == actual && !strings.HasPrefix(expected, "vmess://") && !strings.HasPrefix(actual, "vmess://") {
			return
		}
		appendDifference(differences, path, "invalid_link", invalidReason(eErr), invalidReason(aErr))
		return
	}
	if e.scheme == "vmess" && a.scheme == "vmess" {
		compareVMess(differences, path, e, a)
		return
	}
	if e.scheme != a.scheme {
		appendDifference(differences, path+".scheme", "value_mismatch", e.scheme, a.scheme)
	}
	if e.scheme == "ss" && a.scheme == "ss" {
		compareField(differences, path+".userinfo.method", e.method, a.method)
		compareField(differences, path+".userinfo.password", e.password, a.password)
	} else {
		compareField(differences, path+".userinfo", e.userinfo, a.userinfo)
	}
	compareField(differences, path+".host", e.host, a.host)
	compareField(differences, path+".port", e.port, a.port)
	compareField(differences, path+".path", e.path, a.path)
	compareQuery(differences, path, e.query, a.query)
	compareField(differences, path+".name", e.name, a.name)
}

type shareLink struct {
	scheme, userinfo, host, port, path, name, method, password string
	query                                                      url.Values
	vmess                                                      map[string]json.RawMessage
}

func parseShareLink(raw string) (shareLink, error) {
	var result shareLink
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Scheme == "" {
		return result, fmt.Errorf("uri")
	}
	result.scheme = strings.ToLower(u.Scheme)
	if u.Fragment != "" {
		name, err := url.PathUnescape(u.EscapedFragment())
		if err != nil {
			return result, fmt.Errorf("fragment")
		}
		result.name = name
	}
	result.query, err = url.ParseQuery(u.RawQuery)
	if err != nil {
		return result, fmt.Errorf("query")
	}
	if result.scheme == "vmess" {
		payload := strings.TrimPrefix(u.Opaque, "//")
		if payload == "" {
			payload = strings.TrimPrefix(u.Host, "//")
		}
		var data []byte
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			data, err = enc.DecodeString(payload)
			if err == nil {
				break
			}
		}
		if err != nil {
			return result, fmt.Errorf("vmess_base64")
		}
		if err := json.Unmarshal(data, &result.vmess); err != nil {
			return result, fmt.Errorf("vmess_json")
		}
		if result.name == "" {
			if displayName, ok := result.vmess["ps"]; ok {
				_ = json.Unmarshal(displayName, &result.name)
			}
		}
		return result, nil
	}
	if !isSupportedShareScheme(result.scheme) {
		return result, fmt.Errorf("unknown_scheme")
	}
	if result.scheme == "ss" {
		if u.User == nil {
			return result, fmt.Errorf("userinfo")
		}
		userinfo := u.User.Username()
		if password, ok := u.User.Password(); ok {
			userinfo += ":" + password
		}
		if decoded, err := decodeSSUserinfo(userinfo); err == nil {
			userinfo = decoded
		}
		parts := strings.SplitN(userinfo, ":", 2)
		if len(parts) == 2 {
			result.method, result.password = parts[0], parts[1]
		}
	} else if u.User != nil {
		result.userinfo = u.User.Username()
		if password, ok := u.User.Password(); ok {
			result.userinfo += ":" + password
		}
	}
	result.host = strings.ToLower(u.Hostname())
	result.port = u.Port()
	result.path = u.EscapedPath()
	if decoded, err := url.PathUnescape(result.path); err == nil {
		result.path = decoded
	}
	return result, nil
}

func decodeSSUserinfo(value string) (string, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(value); err == nil && strings.Contains(string(b), ":") {
			return string(b), nil
		}
	}
	return value, nil
}

func invalidReason(err error) string {
	if err == nil {
		return "valid"
	}
	return err.Error()
}
func appendDifference(ds *[]Difference, path, kind, expected, actual string) {
	*ds = append(*ds, Difference{Path: path, Kind: kind, Expected: expected, Actual: actual})
}
func compareField(ds *[]Difference, path, e, a string) {
	if e != a {
		appendDifference(ds, path, "value_mismatch", e, a)
	}
}

func compareQuery(ds *[]Difference, path string, e, a url.Values) {
	keys := make([]string, 0, len(e)+len(a))
	seen := map[string]bool{}
	for key := range e {
		keys = append(keys, key)
		seen[key] = true
	}
	for key := range a {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		ev, eok := e[key]
		av, aok := a[key]
		field := path + ".query." + key
		if !eok {
			appendDifference(ds, field, "extra", "", strings.Join(av, ","))
			continue
		}
		if !aok {
			appendDifference(ds, field, "missing", strings.Join(ev, ","), "")
			continue
		}
		if !equalStrings(ev, av) {
			appendDifference(ds, field, "value_mismatch", strings.Join(ev, ","), strings.Join(av, ","))
		}
	}
}
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func compareVMess(ds *[]Difference, path string, e, a shareLink) {
	keys := make([]string, 0, len(e.vmess)+len(a.vmess))
	seen := map[string]bool{}
	for k := range e.vmess {
		keys = append(keys, k)
		seen[k] = true
	}
	for k := range a.vmess {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		ev, eok := e.vmess[k]
		av, aok := a.vmess[k]
		p := path + ".vmess." + k
		if !eok {
			appendDifference(ds, p, "extra", "", string(av))
		} else if !aok {
			appendDifference(ds, p, "missing", string(ev), "")
		} else if !vmessFieldEqual(k, ev, av) {
			appendDifference(ds, p, "value_mismatch", jsonScalar(ev), jsonScalar(av))
		}
	}
	// VMess carries its display name in the ps property; the URI fragment is optional.
}

func vmessFieldEqual(key string, a, b json.RawMessage) bool {
	if (key == "port" || key == "aid") && jsonScalar(a) == jsonScalar(b) {
		return true
	}
	if key == "type" && (jsonScalar(a) == "" || jsonScalar(b) == "") {
		return true
	}
	return jsonEqual(a, b)
}
func isSupportedShareScheme(scheme string) bool {
	switch scheme {
	case "ss", "vmess", "vless", "trojan", "hysteria2", "tuic", "socks5", "http":
		return true
	}
	return false
}
func jsonEqual(a, b json.RawMessage) bool {
	canonical := func(raw json.RawMessage) ([]byte, bool) {
		var value any
		if json.Unmarshal(raw, &value) != nil {
			return nil, false
		}
		data, err := json.Marshal(value)
		return data, err == nil
	}
	x, xok := canonical(a)
	y, yok := canonical(b)
	return xok && yok && string(x) == string(y)
}
func jsonScalar(v json.RawMessage) string {
	var value any
	if json.Unmarshal(v, &value) == nil {
		if text, ok := value.(string); ok {
			return text
		}
	}
	return strings.TrimSpace(string(v))
}
