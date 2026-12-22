package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

const (
	defaultListenAddr = ":8080"
	defaultDataDir    = "./data"
	defaultLogLevel   = "info"
)

// Config contains the settings needed to start SubForge.
type Config struct {
	ListenAddr             string
	DataDir                string
	LogLevel               string
	AdminBootstrapPassword string
	BasePath               string
	SecureCookies          bool
}

// Load reads configuration from the environment and validates it.
func Load() (*Config, error) {
	listenAddr := os.Getenv("SUBFORGE_LISTEN")
	if listenAddr == "" {
		// PORT is retained as a compatibility fallback for existing deployments.
		if port := os.Getenv("PORT"); port != "" {
			listenAddr = ":" + port
		} else {
			listenAddr = defaultListenAddr
		}
	}

	secureCookies, err := boolOrEnv("SUBFORGE_COOKIE_SECURE", true)
	if err != nil {
		return nil, fmt.Errorf("config SecureCookies: %w", err)
	}
	cfg := &Config{
		ListenAddr:             listenAddr,
		DataDir:                defaultOrEnv("SUBFORGE_DATA_DIR", defaultDataDir),
		LogLevel:               defaultOrEnv("SUBFORGE_LOG_LEVEL", defaultLogLevel),
		BasePath:               os.Getenv("SUBFORGE_BASE_PATH"),
		SecureCookies:          secureCookies,
		AdminBootstrapPassword: os.Getenv("SUBFORGE_ADMIN_PASSWORD"),
	}

	if err := validateListenAddr(cfg.ListenAddr); err != nil {
		return nil, fmt.Errorf("config ListenAddr: %w", err)
	}
	if !isLogLevel(cfg.LogLevel) {
		return nil, fmt.Errorf("config LogLevel: must be one of debug, info, warn, error")
	}
	if err := validateBasePath(cfg.BasePath); err != nil {
		return nil, fmt.Errorf("config BasePath: %w", err)
	}

	return cfg, nil
}

func defaultOrEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func boolOrEnv(name string, fallback bool) (bool, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("must be a boolean")
	}
	return parsed, nil
}

func validateListenAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("must be a valid host:port address")
	}
	if host != "" && strings.TrimSpace(host) == "" {
		return fmt.Errorf("host must not be blank")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	return nil
}

func isLogLevel(level string) bool {
	switch level {
	case "debug", "info", "warn", "error":
		return true
	default:
		return false
	}
}

func validateBasePath(path string) error {
	if path == "" {
		return nil
	}
	if !strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
		return fmt.Errorf("must start with / and must not end with /")
	}
	return nil
}
