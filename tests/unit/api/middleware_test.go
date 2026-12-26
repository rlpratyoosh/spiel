package api_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/coder/websocket"

	"spiel/internal/api"
	"spiel/internal/apperr"
	"spiel/internal/config"
	"spiel/internal/game"
)

func apiRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	baseURL, err := url.Parse("http://localhost:8080")
	if err != nil {
		t.Fatalf("parse base URL: %v", err)
	}
	cfg := &config.Config{
		Addr:       ":8080",
		BaseURLRaw: "http://localhost:8080",
		BaseURL:    baseURL,
		WSOrigin:   "ws://localhost:8080",
	}
	webFS := fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte("<!doctype html><html><body>spiel</body></html>"),
		},
		"favicon.svg": &fstest.MapFile{
			Data: []byte("<svg></svg>"),
		},
	}
	srv := api.New(api.Dependencies{
		Config:   cfg,
		Registry: game.NewRegistry(),
		WebFS:    webFS,
	})
	return srv.Handler()
}

func assertJSONErrorCode(t *testing.T, rec *httptest.ResponseRecorder, wantCode apperr.Code) {
	t.Helper()
	ct := rec.Header().Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json; body=%q", ct, rec.Body.String())
		return
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Errorf("decode error JSON %q: %v", rec.Body.String(), err)
		return
	}
	if body.Error.Code != string(wantCode) {
		t.Errorf("error.code = %q, want %q", body.Error.Code, wantCode)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want %q", got, "nosniff")
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q, want %q", got, "DENY")
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want %q", got, "no-referrer")
	}

	csp := rec.Header().Get("Content-Security-Policy")
	wantConnect := "connect-src 'self' ws://localhost:8080"
	if !strings.Contains(csp, wantConnect) {
		t.Errorf("Content-Security-Policy = %q, want substring %q", csp, wantConnect)
	}
	if strings.Contains(csp, "ws: ") || strings.Contains(csp, "wss: ") {
		t.Errorf("Content-Security-Policy must not contain wildcard ws:/wss:, got %q", csp)
	}
	for _, directive := range []string{"default-src 'self'", "style-src 'self'", "script-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, directive) {
			t.Errorf("Content-Security-Policy = %q, missing %q", csp, directive)
		}
	}

	mwPath := filepath.Join(apiRepoRoot(t), "internal", "api", "middleware.go")
	if _, err := os.Stat(mwPath); err != nil {
		t.Fatalf("missing internal/api/middleware.go: %v", err)
	}
}

func TestRequireCSRF(t *testing.T) {
	h := newTestServer(t)
	methods := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

	for _, method := range methods {
		t.Run("missing_"+method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/api/rooms", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Errorf("%s without header status = %d, want 403", method, rec.Code)
			}
			assertJSONErrorCode(t, rec, apperr.CodeForbidden)
		})

		t.Run("mismatch_"+method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/api/rooms", nil)
			req.Header.Set("X-Requested-With", "wrong")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Errorf("%s mismatched header status = %d, want 403", method, rec.Code)
			}
			assertJSONErrorCode(t, rec, apperr.CodeForbidden)
		})
	}

	t.Run("valid_header_passes_csrf", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/rooms", nil)
		req.Header.Set("X-Requested-With", "spiel")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code == http.StatusForbidden {
			t.Errorf("POST /api/rooms with X-Requested-With: spiel returned 403 forbidden")
		}
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("POST /api/rooms without session status = %d, want 401", rec.Code)
		}
	})
}

func TestStaticHandlers_NoAPIFallbackAndSlugCheck(t *testing.T) {
	h := newTestServer(t)

	t.Run("unknown_api_returns_json_404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Errorf("GET /api/does-not-exist status = %d, want 404", rec.Code)
		}
		if strings.Contains(strings.ToLower(rec.Body.String()), "<!doctype html") {
			t.Errorf("GET /api/does-not-exist must never fall back to index.html")
		}
		assertJSONErrorCode(t, rec, apperr.CodeNotFound)
	})

	for _, target := range []string{
		"/games/unknown/game.js",
		"/games/unknown/theme.css",
		"/games/../secret/game.js",
	} {
		t.Run("invalid_slug_"+target, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want 404", target, rec.Code)
			}
			if strings.Contains(strings.ToLower(rec.Body.String()), "<!doctype html") {
				t.Errorf("GET %s must never fall back to index.html", target)
			}
		})
	}

	staticPath := filepath.Join(apiRepoRoot(t), "internal", "api", "static_handlers.go")
	if _, err := os.Stat(staticPath); err != nil {
		t.Fatalf("missing internal/api/static_handlers.go: %v", err)
	}
}

func TestAccessLog_PreservesWebSocketHijack(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	handlerDone := make(chan struct{})

	wsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			t.Errorf("websocket.Accept failed: %v", err)
			return
		}
		_ = conn.Close(websocket.StatusNormalClosure, "ok")
	})

	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		api.AccessLog(logger)(wsHandler).ServeHTTP(w, r)
	})
	srv := httptest.NewServer(wrapped)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, resp, err := websocket.Dial(t.Context(), wsURL, nil)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("websocket.Dial failed (status %d): %v", status, err)
	}
	_ = conn.CloseNow()
	<-handlerDone

	var entry struct {
		Status int    `json:"status"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(logBuf.Bytes()), &entry); err != nil {
		t.Fatalf("decode access log %q: %v", logBuf.String(), err)
	}
	if entry.Status != http.StatusSwitchingProtocols {
		t.Errorf("logged status = %d, want %d", entry.Status, http.StatusSwitchingProtocols)
	}
	if entry.Path != "/ws" {
		t.Errorf("logged path = %q, want /ws", entry.Path)
	}
}
