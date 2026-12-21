package logging

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestLogRedactionSecrets(t *testing.T) {
	var output bytes.Buffer
	logger, err := New("debug", &output)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("request https://alice:fake-pass@example.test/path ss://method:fake-ss@example.test vless://fake-uuid@example.test trojan://fake-trojan@example.test Bearer fake-bearer https://example.test/?token=fake-query&password=fake-query-pass", "access_token", "fake-token", "safe", "visible", slog.Group("nested", slog.String("api_key", "fake-api-key")), "message", "?token=fake-message")
	logger.Error("operation failed", "error", errors.New("bad https://user:fake-error-pass@example.test/?secret=fake-error-secret"))
	got := output.String()
	for _, secret := range []string{"fake-pass", "fake-ss", "fake-uuid", "fake-trojan", "fake-bearer", "fake-query", "fake-query-pass", "fake-token", "fake-api-key", "fake-message", "fake-error-pass", "fake-error-secret"} {
		if strings.Contains(got, secret) {
			t.Errorf("output contains secret %q: %s", secret, got)
		}
	}
	for _, visible := range []string{"example.test", "visible", "[REDACTED]"} {
		if !strings.Contains(got, visible) {
			t.Errorf("output missing %q: %s", visible, got)
		}
	}
}

func TestLogRedactionInvalidLevel(t *testing.T) {
	if _, err := New("verbose", &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "invalid log level") {
		t.Fatalf("New error = %v, want explicit invalid-level error", err)
	}
}

func TestLogRedactionLevelFiltering(t *testing.T) {
	var output bytes.Buffer
	logger, err := New("warn", &output)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hidden")
	logger.Warn("shown")
	if strings.Contains(output.String(), "hidden") || !strings.Contains(output.String(), "shown") {
		t.Fatalf("unexpected filtered output: %s", output.String())
	}
}
