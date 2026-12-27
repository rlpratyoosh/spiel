package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/api"
	"spiel/internal/config"
	"spiel/internal/game"
)

type stubGamePlugin struct {
	slug string
}

func (p stubGamePlugin) Meta() game.Metadata {
	return game.Metadata{
		Slug:       p.slug,
		Name:       p.slug,
		MinPlayers: 1,
		MaxPlayers: 8,
		ThemeSlug:  p.slug,
	}
}

func (stubGamePlugin) ConfigSchema() []game.ConfigField { return nil }
func (stubGamePlugin) ValidateConfig(raw json.RawMessage) (json.RawMessage, error) {
	return raw, nil
}
func (stubGamePlugin) NewMatch(game.MatchInitContext) (game.Transition, error) {
	return game.Transition{}, nil
}
func (stubGamePlugin) HandleAction(game.State, uuid.UUID, game.Action, time.Time) (game.Transition, error) {
	return game.Transition{}, nil
}
func (stubGamePlugin) OnTick(game.State, time.Time) (game.Transition, error) {
	return game.Transition{}, nil
}
func (stubGamePlugin) NextTickAt(game.State) *time.Time { return nil }
func (stubGamePlugin) OnPlayerDisconnect(game.State, uuid.UUID, time.Time) (game.Transition, error) {
	return game.Transition{}, nil
}
func (stubGamePlugin) OnPlayerReconnect(game.State, uuid.UUID, time.Time) (game.Transition, error) {
	return game.Transition{}, nil
}
func (stubGamePlugin) ViewForPlayer(game.State, uuid.UUID) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}
func (stubGamePlugin) MatchResult(game.State) (*game.MatchResult, bool) { return nil, false }
func (stubGamePlugin) MergeExtraStats(existing, _ json.RawMessage) (json.RawMessage, error) {
	return existing, nil
}
func (stubGamePlugin) MarshalState(game.State) ([]byte, error)   { return []byte(`{}`), nil }
func (stubGamePlugin) UnmarshalState([]byte) (game.State, error) { return struct{}{}, nil }

func TestStaticHandlers_RegisteredGameAssets(t *testing.T) {
	webDir := filepath.Join(apiRepoRoot(t), "web")
	info, err := os.Stat(webDir)
	if err != nil {
		t.Fatalf("web directory missing: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("web path is not a directory: %s", webDir)
	}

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

	reg := game.NewRegistry()
	slugs := []string{"wordle", "krillion", "wordbomb", "higherlower"}
	for _, slug := range slugs {
		if err := reg.Register(stubGamePlugin{slug: slug}); err != nil {
			t.Fatalf("register stub plugin %q: %v", slug, err)
		}
	}

	srv := api.New(api.Dependencies{
		Config:   cfg,
		Registry: reg,
		WebFS:    os.DirFS(webDir),
	})
	h := srv.Handler()

	for _, slug := range slugs {
		t.Run(slug+"_game_js", func(t *testing.T) {
			target := "/games/" + slug + "/game.js"
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
			}
			ct := strings.ToLower(rec.Header().Get("Content-Type"))
			if !strings.Contains(ct, "javascript") {
				t.Errorf("GET %s Content-Type = %q, want javascript", target, ct)
			}
			if !strings.Contains(rec.Body.String(), "export default") {
				t.Errorf("GET %s body must export default plugin object", target)
			}
		})

		t.Run(slug+"_theme_css", func(t *testing.T) {
			target := "/games/" + slug + "/theme.css"
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
			}
			ct := strings.ToLower(rec.Header().Get("Content-Type"))
			if !strings.Contains(ct, "text/css") {
				t.Errorf("GET %s Content-Type = %q, want text/css", target, ct)
			}
			if len(strings.TrimSpace(rec.Body.String())) == 0 {
				t.Errorf("GET %s body must be non-empty", target)
			}
		})

		t.Run(slug+"_disallowed_file", func(t *testing.T) {
			target := "/games/" + slug + "/secret.txt"
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want 404", target, rec.Code)
			}
		})
	}

	for _, target := range []string{
		"/games/unknown/game.js",
		"/games/unknown/theme.css",
		"/games/../index.html",
		"/games/wordle/../krillion/game.js",
	} {
		t.Run("rejected_"+target, func(t *testing.T) {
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

	for _, target := range []string{
		"/",
		"/js/main.js",
		"/games/wordle/theme.css",
		"/games/wordle/game.js",
	} {
		t.Run("cache_headers_"+target, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
				t.Errorf("GET %s Cache-Control = %q, want %q", target, cc, "no-cache")
			}
			etag := rec.Header().Get("ETag")
			if etag == "" {
				t.Fatalf("GET %s missing ETag header", target)
			}

			reval := httptest.NewRequest(http.MethodGet, target, nil)
			reval.Header.Set("If-None-Match", etag)
			revalRec := httptest.NewRecorder()
			h.ServeHTTP(revalRec, reval)

			if revalRec.Code != http.StatusNotModified {
				t.Errorf("conditional GET %s status = %d, want 304", target, revalRec.Code)
			}
			if revalRec.Body.Len() != 0 {
				t.Errorf("conditional GET %s returned %d bytes, want empty body", target, revalRec.Body.Len())
			}
		})
	}
}
