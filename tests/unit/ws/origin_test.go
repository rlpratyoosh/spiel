package ws_test

import (
	"net/url"
	"testing"

	"spiel/internal/ws"
)

func TestValidateOrigin(t *testing.T) {
	httpBase, _ := url.Parse("http://localhost:8080")
	httpsBase, _ := url.Parse("https://spiel.example.com")
	httpDefaultBase, _ := url.Parse("http://spiel.example.com")

	tests := []struct {
		name    string
		base    *url.URL
		origin  string
		wantErr bool
	}{
		{"exact_match", httpBase, "http://localhost:8080", false},
		{"case_insensitive_host", httpBase, "HTTP://LocalHost:8080", false},
		{"https_default_port", httpsBase, "https://spiel.example.com:443", false},
		{"http_default_port", httpDefaultBase, "http://spiel.example.com:80", false},
		{"missing", httpBase, "", true},
		{"null", httpBase, "null", true},
		{"wrong_scheme", httpBase, "https://localhost:8080", true},
		{"wrong_port", httpBase, "http://localhost:9090", true},
		{"wrong_host", httpBase, "http://evil.example.com:8080", true},
		{"userinfo_present", httpBase, "http://user@localhost:8080", true},
		{"path_present", httpBase, "http://localhost:8080/evil", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ws.ValidateOrigin(tc.origin, tc.base)
			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateOrigin(%q, %q) err = %v, wantErr = %v", tc.origin, tc.base, err, tc.wantErr)
			}
		})
	}
}
