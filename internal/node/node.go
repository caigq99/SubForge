package node

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type Protocol string

const (
	ProtocolSS        Protocol = "ss"
	ProtocolVMess     Protocol = "vmess"
	ProtocolVLESS     Protocol = "vless"
	ProtocolTrojan    Protocol = "trojan"
	ProtocolHysteria2 Protocol = "hysteria2"
	ProtocolTUIC      Protocol = "tuic"
	ProtocolSOCKS5    Protocol = "socks5"
	ProtocolHTTP      Protocol = "http"
)

func (p Protocol) IsSupported() bool {
	switch p {
	case ProtocolSS, ProtocolVMess, ProtocolVLESS, ProtocolTrojan, ProtocolHysteria2, ProtocolTUIC, ProtocolSOCKS5, ProtocolHTTP:
		return true
	default:
		return false
	}
}

type Node struct {
	ID              string                     `json:"id,omitempty"`
	Name            string                     `json:"name"`
	Protocol        Protocol                   `json:"protocol"`
	Server          string                     `json:"server"`
	Port            int                        `json:"port"`
	Auth            Auth                       `json:"auth,omitempty"`
	Transport       Transport                  `json:"transport,omitempty"`
	TLS             TLS                        `json:"tls,omitempty"`
	ProtocolOptions ProtocolOptions            `json:"protocolOptions,omitempty"`
	Source          Source                     `json:"source,omitempty"`
	Extensions      map[string]json.RawMessage `json:"extensions,omitempty"`
}

type Auth struct {
	UUID     string `json:"uuid,omitempty"`
	Password string `json:"password,omitempty"`
	Username string `json:"username,omitempty"`
	Cipher   string `json:"cipher,omitempty"`
	AlterID  int    `json:"alterId,omitempty"`
	Flow     string `json:"flow,omitempty"`
}

type Transport struct {
	Type        string            `json:"type,omitempty"`
	Path        string            `json:"path,omitempty"`
	Host        string            `json:"host,omitempty"`
	ServiceName string            `json:"serviceName,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
}

type TLS struct {
	Enabled     bool     `json:"enabled,omitempty"`
	ServerName  string   `json:"serverName,omitempty"`
	Insecure    bool     `json:"insecure,omitempty"`
	ALPN        []string `json:"alpn,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	Reality     *Reality `json:"reality,omitempty"`
}

type Reality struct {
	PublicKey string `json:"publicKey,omitempty"`
	ShortID   string `json:"shortId,omitempty"`
	SpiderX   string `json:"spiderX,omitempty"`
}

type ProtocolOptions struct {
	Plugin            string `json:"plugin,omitempty"`
	PluginOpts        string `json:"pluginOpts,omitempty"`
	Obfs              string `json:"obfs,omitempty"`
	ObfsPassword      string `json:"obfsPassword,omitempty"`
	CongestionControl string `json:"congestionControl,omitempty"`
	UDP               *bool  `json:"udp,omitempty"`
}

type Source struct {
	Type     string `json:"type,omitempty"`
	ID       string `json:"id,omitempty"`
	Name     string `json:"name,omitempty"`
	Index    int    `json:"index,omitempty"`
	HasIndex bool   `json:"-"`
}

func (s Source) MarshalJSON() ([]byte, error) {
	type sourceJSON struct {
		Type  string `json:"type,omitempty"`
		ID    string `json:"id,omitempty"`
		Name  string `json:"name,omitempty"`
		Index *int   `json:"index,omitempty"`
	}
	v := sourceJSON{Type: s.Type, ID: s.ID, Name: s.Name}
	if s.HasIndex || s.Index != 0 {
		v.Index = &s.Index
	}
	return json.Marshal(v)
}

func (s *Source) UnmarshalJSON(data []byte) error {
	type sourceJSON struct {
		Type  string `json:"type"`
		ID    string `json:"id"`
		Name  string `json:"name"`
		Index *int   `json:"index"`
	}
	var v sourceJSON
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	s.Type, s.ID, s.Name = v.Type, v.ID, v.Name
	s.Index, s.HasIndex = 0, v.Index != nil
	if v.Index != nil {
		s.Index = *v.Index
	}
	return nil
}

// UnmarshalJSON stores unknown top-level fields in Extensions. They are emitted
// under extensions on marshal, preserving their values while keeping a stable schema.
func (n *Node) UnmarshalJSON(data []byte) error {
	type nodeAlias Node
	var decoded nodeAlias
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	known := map[string]bool{"id": true, "name": true, "protocol": true, "server": true, "port": true, "auth": true, "transport": true, "tls": true, "protocolOptions": true, "source": true, "extensions": true}
	if decoded.Extensions == nil {
		decoded.Extensions = make(map[string]json.RawMessage)
	}
	for key, value := range fields {
		if !known[key] {
			decoded.Extensions[key] = append(json.RawMessage(nil), value...)
		}
	}
	*n = Node(decoded)
	return nil
}

func (n Node) Validate() error {
	if strings.TrimSpace(n.Name) == "" {
		return fmt.Errorf("name: must not be empty")
	}
	if strings.TrimSpace(n.Server) == "" {
		return fmt.Errorf("server: must not be empty")
	}
	if n.Port < 1 || n.Port > 65535 {
		return fmt.Errorf("port: must be between 1 and 65535")
	}
	if !n.Protocol.IsSupported() {
		return fmt.Errorf("protocol: unsupported protocol")
	}
	if err := n.validateProtocol(); err != nil {
		return err
	}
	return nil
}

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Normalize returns a deterministic normalized copy. SOCKS5 has no transport
// or TLS semantics, while HTTP has no transport semantics.
func (n Node) Normalize() (Node, error) {
	n.Name = strings.TrimSpace(n.Name)
	n.Protocol = Protocol(strings.ToLower(strings.TrimSpace(string(n.Protocol))))
	n.Server = strings.ToLower(strings.TrimSpace(n.Server))
	if n.Protocol == ProtocolSOCKS5 || n.Protocol == ProtocolHTTP {
		n.Transport = Transport{}
	}
	if n.Protocol == ProtocolSOCKS5 {
		n.TLS = TLS{}
	} else {
		if n.Protocol != ProtocolHTTP {
			n.Transport.Type = strings.ToLower(strings.TrimSpace(n.Transport.Type))
			if n.Transport.Type == "" {
				n.Transport.Type = "tcp"
			}
			n.Transport.Path = strings.TrimSpace(n.Transport.Path)
			if n.Transport.Type == "ws" && n.Transport.Path == "" {
				n.Transport.Path = "/"
			}
			n.Transport.Host = strings.TrimSpace(n.Transport.Host)
			n.Transport.ServiceName = strings.TrimSpace(n.Transport.ServiceName)
			if n.Transport.Headers != nil {
				headers := make(map[string]string, len(n.Transport.Headers))
				for k, v := range n.Transport.Headers {
					key := httpCanonicalHeaderKey(strings.TrimSpace(k))
					if key != "" {
						headers[key] = strings.TrimSpace(v)
					}
				}
				n.Transport.Headers = headers
			}
		}
		n.TLS.ServerName = strings.TrimSpace(n.TLS.ServerName)
		n.TLS.Fingerprint = strings.ToLower(strings.TrimSpace(n.TLS.Fingerprint))
		alpn := make([]string, 0, len(n.TLS.ALPN))
		seen := make(map[string]bool, len(n.TLS.ALPN))
		for _, item := range n.TLS.ALPN {
			item = strings.TrimSpace(item)
			if item != "" && !seen[item] {
				seen[item] = true
				alpn = append(alpn, item)
			}
		}
		n.TLS.ALPN = alpn
		if n.TLS.Reality != nil || n.TLS.ServerName != "" {
			n.TLS.Enabled = true
		} else if n.Protocol == ProtocolTrojan || n.Protocol == ProtocolHysteria2 || n.Protocol == ProtocolTUIC {
			n.TLS.Enabled = true
		}
	}
	n.Auth.UUID = strings.ToLower(strings.TrimSpace(n.Auth.UUID))
	n.Auth.Password = strings.TrimSpace(n.Auth.Password)
	n.Auth.Username = strings.TrimSpace(n.Auth.Username)
	n.Auth.Cipher = strings.ToLower(strings.TrimSpace(n.Auth.Cipher))
	n.Auth.Flow = strings.ToLower(strings.TrimSpace(n.Auth.Flow))
	n.ProtocolOptions.Obfs = strings.ToLower(strings.TrimSpace(n.ProtocolOptions.Obfs))
	n.ProtocolOptions.CongestionControl = strings.ToLower(strings.TrimSpace(n.ProtocolOptions.CongestionControl))
	if err := n.Validate(); err != nil {
		return Node{}, err
	}
	return n, nil
}

func httpCanonicalHeaderKey(key string) string {
	parts := strings.Split(strings.ToLower(key), "-")
	for i := range parts {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "-")
}

func (n Node) validateProtocol() error {
	bad := func(field string) error { return fmt.Errorf("%s.%s: invalid or required", n.Protocol, field) }
	if n.TLS.Reality != nil && n.Protocol != ProtocolVLESS {
		return bad("tls.reality")
	}
	switch n.Protocol {
	case ProtocolSS:
		if n.Auth.Cipher == "" {
			return bad("auth.cipher")
		}
		if n.Auth.Password == "" {
			return bad("auth.password")
		}
	case ProtocolVMess, ProtocolVLESS:
		if !uuidPattern.MatchString(n.Auth.UUID) {
			return bad("auth.uuid")
		}
		if n.Protocol == ProtocolVMess && n.Auth.AlterID < 0 {
			return bad("auth.alterId")
		}
		if n.Protocol == ProtocolVLESS && n.Auth.Flow != "" && n.Auth.Flow != "xtls-rprx-vision" {
			return bad("auth.flow")
		}
	case ProtocolTrojan, ProtocolHysteria2:
		if n.Auth.Password == "" {
			return bad("auth.password")
		}
		if n.Protocol == ProtocolHysteria2 && n.ProtocolOptions.Obfs != "" {
			if n.ProtocolOptions.Obfs != "salamander" {
				return bad("protocolOptions.obfs")
			}
			if n.ProtocolOptions.ObfsPassword == "" {
				return bad("protocolOptions.obfsPassword")
			}
		}
	case ProtocolTUIC:
		if !uuidPattern.MatchString(n.Auth.UUID) {
			return bad("auth.uuid")
		}
		if n.Auth.Password == "" {
			return bad("auth.password")
		}
		if v := n.ProtocolOptions.CongestionControl; v != "" && v != "bbr" && v != "cubic" && v != "new_reno" {
			return bad("protocolOptions.congestionControl")
		}
	case ProtocolSOCKS5, ProtocolHTTP:
		if n.Auth.Password != "" && n.Auth.Username == "" {
			return bad("auth.username")
		}
	}
	if n.Protocol != ProtocolSOCKS5 && n.Protocol != ProtocolHTTP {
		if n.Transport.Type != "" {
			switch n.Transport.Type {
			case "tcp", "ws", "grpc", "h2", "httpupgrade":
			default:
				return bad("transport.type")
			}
		}
		if n.Transport.Type == "grpc" && n.Transport.ServiceName == "" {
			return bad("transport.serviceName")
		}
	}
	if n.TLS.Reality != nil && n.TLS.Reality.PublicKey == "" {
		return bad("tls.reality.publicKey")
	}
	if !n.TLS.Enabled && (n.TLS.Insecure || n.TLS.ServerName != "") {
		return bad("tls")
	}
	return nil
}

// Redacted returns an independent copy with credentials replaced by a marker.
func (n Node) Redacted() Node {
	if n.Auth.UUID != "" {
		n.Auth.UUID = "***"
	}
	if n.Auth.Password != "" {
		n.Auth.Password = "***"
	}
	if n.Auth.Username != "" {
		n.Auth.Username = "***"
	}
	if n.Auth.Flow != "" {
		n.Auth.Flow = "***"
	}
	if n.TLS.Reality != nil {
		r := *n.TLS.Reality
		if r.PublicKey != "" {
			r.PublicKey = "***"
		}
		if r.ShortID != "" {
			r.ShortID = "***"
		}
		n.TLS.Reality = &r
	}
	if n.ProtocolOptions.ObfsPassword != "" {
		n.ProtocolOptions.ObfsPassword = "***"
	}
	if n.Extensions != nil {
		copied := make(map[string]json.RawMessage, len(n.Extensions))
		for key, raw := range n.Extensions {
			copied[key] = redactRaw(raw)
		}
		n.Extensions = copied
	}
	return n
}

func (n Node) RedactedJSON() ([]byte, error) { return json.Marshal(n.Redacted()) }

func redactRaw(raw json.RawMessage) json.RawMessage {
	var value any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&value) != nil {
		return append(json.RawMessage(nil), raw...)
	}
	return marshalRedacted(value)
}

func marshalRedacted(value any) json.RawMessage {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if isSecretKey(key) {
				v[key] = "***"
			} else {
				v[key] = json.RawMessage(marshalRedacted(child))
			}
		}
	case []any:
		for i, child := range v {
			v[i] = json.RawMessage(marshalRedacted(child))
		}
	}
	b, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

func isSecretKey(key string) bool {
	k := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(key))
	for _, marker := range []string{"password", "passwd", "uuid", "token", "secret", "privatekey", "publickey", "shortid", "username", "credential", "auth"} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}
