package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAddr           = ":8080"
	defaultBaseURL        = "http://localhost:8080"
	defaultDBMaxConns     = 10
	minDBMaxConns         = 2
	maxDBMaxConns         = 25
	minDailySaltBytes     = 32
	defaultSessionTTL     = 720 * time.Hour
	defaultRoomIdleTTL    = 2 * time.Hour
	defaultReconnectGrace = 60 * time.Second
	defaultSecureCookies  = true
	defaultTrustProxy     = false
	defaultRealIPHeader   = "X-Real-IP"
)

type Config struct {
	Addr           string
	BaseURLRaw     string
	BaseURL        *url.URL
	WSOrigin       string
	DatabaseURL    string
	RedisURL       string
	DailySalt      string
	DataDir        string
	DBMaxConns     int32
	SessionTTL     time.Duration
	RoomIdleTTL    time.Duration
	ReconnectGrace time.Duration
	SecureCookies  bool
	TrustProxy     bool
	RealIPHeader   string
}

func LoadServeConfig(getenv func(string) string, logger *slog.Logger) (*Config, error) {
	if getenv == nil {
		return nil, errors.New("getenv function is required")
	}

	dbMaxConns, err := parseInt32Env(getenv, "SPIEL_DB_MAX_CONNS", defaultDBMaxConns)
	if err != nil {
		return nil, err
	}
	sessionTTL, err := parseDurationEnv(getenv, "SPIEL_SESSION_TTL", defaultSessionTTL)
	if err != nil {
		return nil, err
	}
	roomIdleTTL, err := parseDurationEnv(getenv, "SPIEL_ROOM_IDLE_TTL", defaultRoomIdleTTL)
	if err != nil {
		return nil, err
	}
	reconnectGrace, err := parseDurationEnv(getenv, "SPIEL_RECONNECT_GRACE", defaultReconnectGrace)
	if err != nil {
		return nil, err
	}
	secureCookies, err := parseBoolEnv(getenv, "SPIEL_SECURE_COOKIES", defaultSecureCookies)
	if err != nil {
		return nil, err
	}
	trustProxy, err := parseBoolEnv(getenv, "SPIEL_TRUST_PROXY", defaultTrustProxy)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Addr:           envOrDefault(getenv, "SPIEL_ADDR", defaultAddr),
		BaseURLRaw:     envOrDefault(getenv, "SPIEL_BASE_URL", defaultBaseURL),
		DatabaseURL:    strings.TrimSpace(getenv("SPIEL_DATABASE_URL")),
		RedisURL:       strings.TrimSpace(getenv("SPIEL_REDIS_URL")),
		DailySalt:      getenv("SPIEL_DAILY_SALT"),
		DataDir:        strings.TrimSpace(getenv("SPIEL_DATA_DIR")),
		DBMaxConns:     dbMaxConns,
		SessionTTL:     sessionTTL,
		RoomIdleTTL:    roomIdleTTL,
		ReconnectGrace: reconnectGrace,
		SecureCookies:  secureCookies,
		TrustProxy:     trustProxy,
		RealIPHeader:   envOrDefault(getenv, "SPIEL_REAL_IP_HEADER", defaultRealIPHeader),
	}

	if err := cfg.ValidateServe(logger); err != nil {
		return nil, err
	}
	return cfg, nil
}

func LoadUserCLIConfig(getenv func(string) string) (*Config, error) {
	if getenv == nil {
		return nil, errors.New("getenv function is required")
	}

	dbMaxConns, err := parseInt32Env(getenv, "SPIEL_DB_MAX_CONNS", defaultDBMaxConns)
	if err != nil {
		return nil, err
	}
	if dbMaxConns < minDBMaxConns || dbMaxConns > maxDBMaxConns {
		return nil, fmt.Errorf("SPIEL_DB_MAX_CONNS must be between %d and %d, got %d", minDBMaxConns, maxDBMaxConns, dbMaxConns)
	}

	databaseURL := strings.TrimSpace(getenv("SPIEL_DATABASE_URL"))
	if databaseURL == "" {
		return nil, errors.New("SPIEL_DATABASE_URL is required")
	}

	return &Config{
		DatabaseURL: databaseURL,
		RedisURL:    strings.TrimSpace(getenv("SPIEL_REDIS_URL")),
		DBMaxConns:  dbMaxConns,
	}, nil
}

func (c *Config) ValidateServe(logger *slog.Logger) error {
	if c == nil {
		return errors.New("config is nil")
	}
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return errors.New("SPIEL_DATABASE_URL is required")
	}
	if strings.TrimSpace(c.RedisURL) == "" {
		return errors.New("SPIEL_REDIS_URL is required")
	}
	if len(c.DailySalt) < minDailySaltBytes {
		return fmt.Errorf("SPIEL_DAILY_SALT must be at least %d UTF-8 bytes", minDailySaltBytes)
	}
	if c.DBMaxConns < minDBMaxConns || c.DBMaxConns > maxDBMaxConns {
		return fmt.Errorf("SPIEL_DB_MAX_CONNS must be between %d and %d, got %d", minDBMaxConns, maxDBMaxConns, c.DBMaxConns)
	}
	if c.SessionTTL <= 0 {
		return errors.New("SPIEL_SESSION_TTL must be positive")
	}
	if c.RoomIdleTTL <= 0 {
		return errors.New("SPIEL_ROOM_IDLE_TTL must be positive")
	}
	if c.ReconnectGrace <= 0 {
		return errors.New("SPIEL_RECONNECT_GRACE must be positive")
	}

	baseRaw := strings.TrimSpace(c.BaseURLRaw)
	var u *url.URL
	if c.BaseURL != nil {
		u = c.BaseURL
		if baseRaw == "" {
			baseRaw = u.String()
		}
	} else {
		if baseRaw == "" {
			return errors.New("SPIEL_BASE_URL is required")
		}
		parsed, err := url.Parse(baseRaw)
		if err != nil {
			return fmt.Errorf("invalid SPIEL_BASE_URL: %w", err)
		}
		u = parsed
	}

	if err := validateBaseURL(u, baseRaw); err != nil {
		return err
	}

	c.BaseURL = u
	c.BaseURLRaw = baseRaw
	c.WSOrigin = deriveWSOrigin(u)

	if u.Scheme == "https" && !c.SecureCookies && logger != nil {
		logger.Warn("SPIEL_SECURE_COOKIES is false while SPIEL_BASE_URL uses https")
	}
	return nil
}

func (c *Config) ExtractClientIP(r *http.Request, logger *slog.Logger) netip.Addr {
	if r == nil {
		return netip.Addr{}
	}
	if c != nil && c.TrustProxy && c.RealIPHeader != "" {
		values := r.Header.Values(c.RealIPHeader)
		if len(values) > 1 {
			if logger != nil {
				logger.Warn("ignoring multi-value real IP header", "header", c.RealIPHeader)
			}
		} else if len(values) == 1 {
			raw := strings.TrimSpace(values[0])
			if raw != "" {
				if strings.Contains(raw, ",") {
					if logger != nil {
						logger.Warn("ignoring comma-separated real IP header", "header", c.RealIPHeader)
					}
				} else if addr, err := netip.ParseAddr(raw); err == nil {
					return addr
				} else if logger != nil {
					logger.Warn("ignoring malformed real IP header", "header", c.RealIPHeader)
				}
			}
		}
	}
	return parseRemoteAddr(r.RemoteAddr)
}

func EffectivePort(u *url.URL) string {
	if u == nil {
		return ""
	}
	if port := u.Port(); port != "" {
		return port
	}
	switch u.Scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func validateBaseURL(u *url.URL, raw string) error {
	if u == nil {
		return errors.New("SPIEL_BASE_URL is required")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("SPIEL_BASE_URL scheme must be http or https, got %q", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("SPIEL_BASE_URL must include a host")
	}
	if u.User != nil {
		return errors.New("SPIEL_BASE_URL must not include userinfo")
	}
	if u.Path != "" {
		return errors.New("SPIEL_BASE_URL must not include a path")
	}
	if u.RawQuery != "" || strings.Contains(raw, "?") {
		return errors.New("SPIEL_BASE_URL must not include a query string")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return errors.New("SPIEL_BASE_URL must not include a fragment")
	}
	return nil
}

func deriveWSOrigin(u *url.URL) string {
	wsScheme := "ws"
	if u.Scheme == "https" {
		wsScheme = "wss"
	}
	return wsScheme + "://" + u.Host
}

func parseRemoteAddr(remoteAddr string) netip.Addr {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return netip.Addr{}
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		if addr, parseErr := netip.ParseAddr(host); parseErr == nil {
			return addr
		}
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return addr
	}
	return netip.Addr{}
}

func envOrDefault(getenv func(string) string, key, fallback string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseInt32Env(getenv func(string) string, key string, fallback int32) (int32, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return int32(v), nil
}

func parseDurationEnv(getenv func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return d, nil
}

func parseBoolEnv(getenv func(string) string, key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid %s: %w", key, err)
	}
	return b, nil
}
