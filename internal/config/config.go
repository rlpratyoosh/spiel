package config

import (
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"time"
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

var ErrNotImplemented = errors.New("not implemented")

func LoadServeConfig(getenv func(string) string, logger *slog.Logger) (*Config, error) {
	return nil, ErrNotImplemented
}

func LoadUserCLIConfig(getenv func(string) string) (*Config, error) {
	return nil, ErrNotImplemented
}

func (c *Config) ValidateServe(logger *slog.Logger) error {
	return ErrNotImplemented
}

func (c *Config) ExtractClientIP(r *http.Request, logger *slog.Logger) netip.Addr {
	return netip.Addr{}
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
