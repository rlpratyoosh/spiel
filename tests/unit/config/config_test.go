package config_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"spiel/internal/apperr"
	"spiel/internal/config"
)

const validDailySalt = "0123456789abcdef0123456789abcdef"

func mapEnv(m map[string]string) func(string) string {
	return func(key string) string {
		return m[key]
	}
}

func validServeEnv() map[string]string {
	return map[string]string{
		"SPIEL_DATABASE_URL": "postgres://spiel:secret@127.0.0.1:5432/spiel?sslmode=disable",
		"SPIEL_REDIS_URL":    "redis://127.0.0.1:6379/0",
		"SPIEL_DAILY_SALT":   validDailySalt,
	}
}

func validServeConfig() *config.Config {
	u, _ := url.Parse("http://localhost:8080")
	return &config.Config{
		Addr:           ":8080",
		BaseURLRaw:     "http://localhost:8080",
		BaseURL:        u,
		WSOrigin:       "ws://localhost:8080",
		DatabaseURL:    "postgres://spiel:secret@127.0.0.1:5432/spiel?sslmode=disable",
		RedisURL:       "redis://127.0.0.1:6379/0",
		DailySalt:      validDailySalt,
		DBMaxConns:     10,
		SessionTTL:     720 * time.Hour,
		RoomIdleTTL:    2 * time.Hour,
		ReconnectGrace: 60 * time.Second,
		SecureCookies:  true,
		TrustProxy:     false,
		RealIPHeader:   "X-Real-IP",
	}
}

func discardLogger() *slog.Logger {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func TestConfig_LoadServeDefaults(t *testing.T) {
	cfg, err := config.LoadServeConfig(mapEnv(validServeEnv()), discardLogger())
	if err != nil {
		t.Fatalf("LoadServeConfig returned unexpected error: %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, ":8080")
	}
	if cfg.BaseURLRaw != "http://localhost:8080" {
		t.Errorf("BaseURLRaw = %q, want %q", cfg.BaseURLRaw, "http://localhost:8080")
	}
	if cfg.WSOrigin != "ws://localhost:8080" {
		t.Errorf("WSOrigin = %q, want %q", cfg.WSOrigin, "ws://localhost:8080")
	}
	if cfg.DBMaxConns != 10 {
		t.Errorf("DBMaxConns = %d, want 10", cfg.DBMaxConns)
	}
	if cfg.SessionTTL != 720*time.Hour {
		t.Errorf("SessionTTL = %v, want %v", cfg.SessionTTL, 720*time.Hour)
	}
	if cfg.RoomIdleTTL != 2*time.Hour {
		t.Errorf("RoomIdleTTL = %v, want %v", cfg.RoomIdleTTL, 2*time.Hour)
	}
	if cfg.ReconnectGrace != 60*time.Second {
		t.Errorf("ReconnectGrace = %v, want %v", cfg.ReconnectGrace, 60*time.Second)
	}
	if !cfg.SecureCookies {
		t.Errorf("SecureCookies = false, want true")
	}
	if cfg.TrustProxy {
		t.Errorf("TrustProxy = true, want false")
	}
	if cfg.RealIPHeader != "X-Real-IP" {
		t.Errorf("RealIPHeader = %q, want %q", cfg.RealIPHeader, "X-Real-IP")
	}
}

func TestConfig_ValidateServe(t *testing.T) {
	if err := validServeConfig().ValidateServe(discardLogger()); err != nil {
		t.Fatalf("valid config failed ValidateServe: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*config.Config)
	}{
		{
			name:   "missing database url",
			mutate: func(c *config.Config) { c.DatabaseURL = "" },
		},
		{
			name:   "missing redis url",
			mutate: func(c *config.Config) { c.RedisURL = "" },
		},
		{
			name:   "short daily salt",
			mutate: func(c *config.Config) { c.DailySalt = strings.Repeat("a", 31) },
		},
		{
			name:   "db max conns below min",
			mutate: func(c *config.Config) { c.DBMaxConns = 1 },
		},
		{
			name:   "db max conns above max",
			mutate: func(c *config.Config) { c.DBMaxConns = 26 },
		},
		{
			name:   "zero session ttl",
			mutate: func(c *config.Config) { c.SessionTTL = 0 },
		},
		{
			name:   "negative room idle ttl",
			mutate: func(c *config.Config) { c.RoomIdleTTL = -time.Minute },
		},
		{
			name:   "zero reconnect grace",
			mutate: func(c *config.Config) { c.ReconnectGrace = 0 },
		},
		{
			name:   "base url with path",
			mutate: func(c *config.Config) { c.BaseURLRaw = "https://spiel.example.com/app"; c.BaseURL = nil },
		},
		{
			name:   "base url with query",
			mutate: func(c *config.Config) { c.BaseURLRaw = "https://spiel.example.com?foo=bar"; c.BaseURL = nil },
		},
		{
			name:   "base url with fragment",
			mutate: func(c *config.Config) { c.BaseURLRaw = "https://spiel.example.com#section"; c.BaseURL = nil },
		},
		{
			name:   "base url with userinfo",
			mutate: func(c *config.Config) { c.BaseURLRaw = "https://user:pass@spiel.example.com"; c.BaseURL = nil },
		},
		{
			name:   "base url non-http scheme",
			mutate: func(c *config.Config) { c.BaseURLRaw = "ws://spiel.example.com"; c.BaseURL = nil },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validServeConfig()
			tc.mutate(cfg)
			if err := cfg.ValidateServe(discardLogger()); err == nil {
				t.Fatalf("expected ValidateServe error for %s, got nil", tc.name)
			}
		})
	}
}

func TestConfig_HTTPSInsecureCookieWarning(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	env := validServeEnv()
	env["SPIEL_BASE_URL"] = "https://spiel.example.com"
	env["SPIEL_SECURE_COOKIES"] = "false"

	cfg, err := config.LoadServeConfig(mapEnv(env), logger)
	if err != nil {
		t.Fatalf("LoadServeConfig returned unexpected error: %v", err)
	}
	if cfg.SecureCookies {
		t.Errorf("SecureCookies = true, want false")
	}
	if !strings.Contains(buf.String(), "WARN") {
		t.Errorf("expected WARN log for https with insecure cookies, got: %q", buf.String())
	}
}

func TestConfig_EffectivePort(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"http://example.com", "80"},
		{"https://example.com", "443"},
		{"http://example.com:8080", "8080"},
		{"https://example.com:8443", "8443"},
		{"ftp://example.com", ""},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		if got := config.EffectivePort(u); got != tc.want {
			t.Errorf("EffectivePort(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if got := config.EffectivePort(nil); got != "" {
		t.Errorf("EffectivePort(nil) = %q, want empty string", got)
	}
}

func TestConfig_ExtractClientIP(t *testing.T) {
	newReq := func(remoteAddr, headerName, headerVal string) *http.Request {
		req, err := http.NewRequest(http.MethodPost, "http://localhost:8080/api/auth/login", nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.RemoteAddr = remoteAddr
		if headerName != "" && headerVal != "" {
			req.Header.Set(headerName, headerVal)
		}
		return req
	}

	t.Run("ignores header when trust proxy disabled", func(t *testing.T) {
		cfg := validServeConfig()
		cfg.TrustProxy = false
		cfg.RealIPHeader = "X-Real-IP"
		req := newReq("192.0.2.1:12345", "X-Real-IP", "203.0.113.9")
		got := cfg.ExtractClientIP(req, discardLogger())
		if got.String() != "192.0.2.1" {
			t.Fatalf("ExtractClientIP = %q, want %q", got.String(), "192.0.2.1")
		}
	})

	t.Run("parses trimmed single ip when trust proxy enabled", func(t *testing.T) {
		cfg := validServeConfig()
		cfg.TrustProxy = true
		cfg.RealIPHeader = "X-Real-IP"
		req := newReq("192.0.2.1:12345", "X-Real-IP", "  203.0.113.42  ")
		got := cfg.ExtractClientIP(req, discardLogger())
		if got.String() != "203.0.113.42" {
			t.Fatalf("ExtractClientIP = %q, want %q", got.String(), "203.0.113.42")
		}
	})

	t.Run("warns and falls back on comma-separated header", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		cfg := validServeConfig()
		cfg.TrustProxy = true
		cfg.RealIPHeader = "X-Forwarded-For"
		req := newReq("192.0.2.5:54321", "X-Forwarded-For", "203.0.113.10, 10.0.0.1")
		got := cfg.ExtractClientIP(req, logger)
		if got.String() != "192.0.2.5" {
			t.Fatalf("ExtractClientIP = %q, want %q", got.String(), "192.0.2.5")
		}
		if !strings.Contains(buf.String(), "WARN") {
			t.Errorf("expected WARN log for multi-value header, got: %q", buf.String())
		}
	})

	t.Run("warns and falls back on malformed header", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		cfg := validServeConfig()
		cfg.TrustProxy = true
		cfg.RealIPHeader = "X-Real-IP"
		req := newReq("192.0.2.7:22222", "X-Real-IP", "not-an-ip")
		got := cfg.ExtractClientIP(req, logger)
		if got.String() != "192.0.2.7" {
			t.Fatalf("ExtractClientIP = %q, want %q", got.String(), "192.0.2.7")
		}
		if !strings.Contains(buf.String(), "WARN") {
			t.Errorf("expected WARN log for malformed header, got: %q", buf.String())
		}
	})
}

func TestApperr_HTTPStatusAndWrap(t *testing.T) {
	wrapped := apperr.Wrap(apperr.CodeRedisUnavailable, "redis down", apperr.New(apperr.CodeInternalError, "conn reset"))
	got, ok := apperr.As(wrapped)
	if !ok {
		t.Fatal("expected apperr.As to unwrap *apperr.Error")
	}
	if got.Code != apperr.CodeRedisUnavailable {
		t.Errorf("Code = %q, want %q", got.Code, apperr.CodeRedisUnavailable)
	}
	if got.HTTPStatus != http.StatusServiceUnavailable {
		t.Errorf("HTTPStatus = %d, want %d", got.HTTPStatus, http.StatusServiceUnavailable)
	}
	withRetry := apperr.WithRetryAfter(got, 1)
	if withRetry.RetryAfter != 1 {
		t.Errorf("RetryAfter = %d, want 1", withRetry.RetryAfter)
	}
}
