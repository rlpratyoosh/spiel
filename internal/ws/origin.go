package ws

import (
	"net/url"
	"strings"

	"spiel/internal/apperr"
	"spiel/internal/config"
)

func ValidateOrigin(originHeader string, baseURL *url.URL) error {
	trimmed := strings.TrimSpace(originHeader)
	if trimmed == "" || strings.EqualFold(trimmed, "null") {
		return apperr.New(apperr.CodeInvalidOrigin, "missing or null Origin header")
	}
	if baseURL == nil {
		return apperr.New(apperr.CodeInvalidOrigin, "server base URL is not configured")
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return apperr.New(apperr.CodeInvalidOrigin, "malformed Origin header")
	}
	if parsed.Scheme == "" || parsed.Host == "" || parsed.Hostname() == "" {
		return apperr.New(apperr.CodeInvalidOrigin, "Origin header must include scheme and host")
	}
	if parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return apperr.New(apperr.CodeInvalidOrigin, "Origin header must contain only scheme, host, and optional port")
	}
	if !strings.EqualFold(parsed.Scheme, baseURL.Scheme) {
		return apperr.New(apperr.CodeInvalidOrigin, "Origin scheme does not match")
	}
	if !strings.EqualFold(parsed.Hostname(), baseURL.Hostname()) {
		return apperr.New(apperr.CodeInvalidOrigin, "Origin host does not match")
	}
	if config.EffectivePort(parsed) != config.EffectivePort(baseURL) {
		return apperr.New(apperr.CodeInvalidOrigin, "Origin port does not match")
	}
	return nil
}
