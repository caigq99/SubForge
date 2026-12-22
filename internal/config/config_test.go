package config

import (
	"strings"
	"testing"
)

func TestConfigDefaults(t *testing.T) {
	t.Setenv("SUBFORGE_LISTEN", "")
	t.Setenv("SUBFORGE_DATA_DIR", "")
	t.Setenv("SUBFORGE_LOG_LEVEL", "")
	t.Setenv("SUBFORGE_BASE_PATH", "")
	t.Setenv("SUBFORGE_ADMIN_PASSWORD", "")
	t.Setenv("PORT", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.ListenAddr != ":8080" {
		t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, ":8080")
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, "./data")
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "info")
	}
	if cfg.AdminBootstrapPassword != "" {
		t.Errorf("AdminBootstrapPassword = %q, want empty", cfg.AdminBootstrapPassword)
	}
	if cfg.BasePath != "" {
		t.Errorf("BasePath = %q, want empty", cfg.BasePath)
	}
	if !cfg.SecureCookies {
		t.Error("SecureCookies = false, want true by default")
	}
}

func TestConfigEnvironmentOverrides(t *testing.T) {
	t.Setenv("SUBFORGE_LISTEN", "127.0.0.1:9090")
	t.Setenv("SUBFORGE_DATA_DIR", "/var/lib/subforge")
	t.Setenv("SUBFORGE_LOG_LEVEL", "debug")
	t.Setenv("SUBFORGE_BASE_PATH", "/private")
	t.Setenv("SUBFORGE_COOKIE_SECURE", "false")
	t.Setenv("SUBFORGE_ADMIN_PASSWORD", "bootstrap-secret")
	t.Setenv("PORT", "9999")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.ListenAddr != "127.0.0.1:9090" || cfg.DataDir != "/var/lib/subforge" || cfg.LogLevel != "debug" || cfg.BasePath != "/private" || cfg.SecureCookies || cfg.AdminBootstrapPassword != "bootstrap-secret" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestConfigPortCompatibilityFallback(t *testing.T) {
	t.Setenv("SUBFORGE_LISTEN", "")
	t.Setenv("PORT", "9091")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.ListenAddr != ":9091" {
		t.Fatalf("ListenAddr = %q, want %q", cfg.ListenAddr, ":9091")
	}
}

func TestConfigInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		set   func()
		field string
	}{
		{name: "listen address", set: func() { t.Setenv("SUBFORGE_LISTEN", "not-an-address") }, field: "ListenAddr"},
		{name: "log level", set: func() { t.Setenv("SUBFORGE_LOG_LEVEL", "verbose") }, field: "LogLevel"},
		{name: "base path missing leading slash", set: func() { t.Setenv("SUBFORGE_BASE_PATH", "private") }, field: "BasePath"},
		{name: "base path trailing slash", set: func() { t.Setenv("SUBFORGE_BASE_PATH", "/private/") }, field: "BasePath"},
		{name: "secure cookies", set: func() { t.Setenv("SUBFORGE_COOKIE_SECURE", "sometimes") }, field: "SecureCookies"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("SUBFORGE_LISTEN", "")
			t.Setenv("SUBFORGE_LOG_LEVEL", "")
			t.Setenv("SUBFORGE_BASE_PATH", "")
			t.Setenv("SUBFORGE_COOKIE_SECURE", "")
			t.Setenv("PORT", "")
			test.set()

			_, err := Load()
			if err == nil {
				t.Fatal("Load() error = nil, want error")
			}
			if !strings.Contains(err.Error(), test.field) {
				t.Fatalf("error = %q, want field name %q", err, test.field)
			}
		})
	}
}

func TestConfigSecretNotInError(t *testing.T) {
	const secret = "super-secret-password-hash"
	t.Setenv("SUBFORGE_LISTEN", "invalid")
	t.Setenv("SUBFORGE_DATA_DIR", secret)

	_, err := Load()
	if err == nil {
		t.Fatal("Load() error = nil, want error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error contains secret: %q", err)
	}
}
