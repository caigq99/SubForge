package logging

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"strings"
)

const redacted = "[REDACTED]"

var (
	userinfoPattern = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)([^\s/@:]+):([^\s/@]+)@`)
	proxyPattern    = regexp.MustCompile(`(?i)\b(ss|vless|trojan|hysteria2?|tuic)://([^\s/?#]+)@`)
	vmessPattern    = regexp.MustCompile(`(?i)\b(vmess://)[a-z0-9+/=_-]+`)
	bearerPattern   = regexp.MustCompile(`(?i)\b(bearer\s+)[a-z0-9._~+/=-]+`)
	queryPattern    = regexp.MustCompile(`(?i)([?&;][^=&;]*(?:token|password|passwd|pwd|secret|api[_-]?key|authorization|credential)[^=&;]*=)([^&#;\s]*)`)
)

// New creates a JSON logger with the requested minimum level and redaction.
func New(level string, w io.Writer) (*slog.Logger, error) {
	var minimum slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		minimum = slog.LevelDebug
	case "info":
		minimum = slog.LevelInfo
	case "warn":
		minimum = slog.LevelWarn
	case "error":
		minimum = slog.LevelError
	default:
		return nil, errors.New("invalid log level: must be one of debug, info, warn, error")
	}
	if w == nil {
		return nil, errors.New("log writer must not be nil")
	}
	return slog.New(redactingHandler{Handler: slog.NewJSONHandler(w, &slog.HandlerOptions{Level: minimum})}), nil
}

type redactingHandler struct{ slog.Handler }

func (h redactingHandler) Handle(ctx context.Context, record slog.Record) error {
	clean := slog.NewRecord(record.Time, record.Level, redact(record.Message), record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		clean.AddAttrs(redactAttr(attr))
		return true
	})
	return h.Handler.Handle(ctx, clean)
}

func (h redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		clean[i] = redactAttr(attr)
	}
	return redactingHandler{Handler: h.Handler.WithAttrs(clean)}
}

func (h redactingHandler) WithGroup(name string) slog.Handler {
	return redactingHandler{Handler: h.Handler.WithGroup(name)}
}

func redactAttr(attr slog.Attr) slog.Attr {
	attr.Value = attr.Value.Resolve()
	if sensitiveKey(attr.Key) {
		attr.Value = slog.StringValue(redacted)
		return attr
	}
	if attr.Value.Kind() == slog.KindGroup {
		group := attr.Value.Group()
		for i := range group {
			group[i] = redactAttr(group[i])
		}
		attr.Value = slog.GroupValue(group...)
	} else if attr.Value.Kind() == slog.KindString {
		attr.Value = slog.StringValue(redact(attr.Value.String()))
	} else if attr.Value.Kind() == slog.KindAny {
		if err, ok := attr.Value.Any().(error); ok {
			attr.Value = slog.StringValue(redact(err.Error()))
		}
	}
	return attr
}

func sensitiveKey(key string) bool {
	key = strings.ToLower(strings.NewReplacer("-", "", "_", "", ".", "").Replace(key))
	for _, word := range []string{"password", "passwd", "pwd", "token", "secret", "apikey", "authorization", "cookie", "privatekey", "credential"} {
		if strings.Contains(key, word) {
			return true
		}
	}
	return false
}

func redact(value string) string {
	value = userinfoPattern.ReplaceAllString(value, `${1}`+redacted+`@`)
	value = proxyPattern.ReplaceAllString(value, `${1}://`+redacted+`@`)
	value = vmessPattern.ReplaceAllString(value, `${1}`+redacted)
	value = bearerPattern.ReplaceAllString(value, `${1}`+redacted)
	return queryPattern.ReplaceAllString(value, `${1}`+redacted)
}
