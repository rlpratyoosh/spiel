package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spiel/internal/api"
	"spiel/internal/auth"
	"spiel/internal/config"
	"spiel/internal/game"
	"spiel/internal/room"
	"spiel/web"
)

type metaStubPlugin struct {
	stubGamePlugin
	name    string
	tagline string
}

func (p metaStubPlugin) Meta() game.Metadata {
	return game.Metadata{
		Slug:       p.slug,
		Name:       p.name,
		Tagline:    p.tagline,
		MinPlayers: 1,
		MaxPlayers: 8,
		ThemeSlug:  p.slug,
	}
}

func TestPageMeta_SSRAndOGImages(t *testing.T) {
	baseURL, err := url.Parse("https://play.example.com")
	if err != nil {
		t.Fatalf("parse base URL: %v", err)
	}
	cfg := &config.Config{
		Addr:       ":8080",
		BaseURLRaw: "https://play.example.com",
		BaseURL:    baseURL,
		WSOrigin:   "wss://play.example.com",
	}

	reg := game.NewRegistry()
	for _, p := range []metaStubPlugin{
		{stubGamePlugin: stubGamePlugin{slug: "wordle"}, name: "Wordle", tagline: "Crack the 5-letter word in six guesses."},
		{stubGamePlugin: stubGamePlugin{slug: "wordbomb"}, name: "Word Bomb", tagline: "Type a valid unused word containing the fragment before the fuse runs out."},
		{stubGamePlugin: stubGamePlugin{slug: "krillion"}, name: "Krillion", tagline: "Dive deeper with rare valid answers across seven prompts."},
		{stubGamePlugin: stubGamePlugin{slug: "higherlower"}, name: "Higher / Lower", tagline: "Compare two items and call higher or lower before time runs out."},
	} {
		if err := reg.Register(p); err != nil {
			t.Fatalf("register %s: %v", p.slug, err)
		}
	}

	mgr := room.NewManager(room.ManagerDeps{
		Registry:       reg,
		ReconnectGrace: 5 * time.Second,
		RoomIdleTTL:    time.Minute,
	})
	t.Cleanup(func() {
		_ = mgr.Shutdown(context.Background())
	})

	host := auth.User{
		ID:          uuid.New(),
		Username:    "secret_host",
		DisplayName: "SecretHostName",
	}
	roomCode, err := mgr.CreateRoom(context.Background(), host)
	if err != nil {
		t.Fatalf("create room: %v", err)
	}

	srv := api.New(api.Dependencies{
		Config:   cfg,
		Registry: reg,
		Rooms:    mgr,
		WebFS:    web.FS,
	})
	h := srv.Handler()

	cases := []struct {
		name     string
		path     string
		contains []string
		excludes []string
	}{
		{
			name: "hub",
			path: "/",
			contains: []string{
				`<title>spiel - Private Browser Games</title>`,
				`property="og:image" content="https://play.example.com/og/default.png"`,
				`property="og:url" content="https://play.example.com/"`,
				`name="twitter:card" content="summary_large_image"`,
				`name="theme-color" content="#050a14"`,
			},
			excludes: []string{
				`name="robots" content="noindex`,
			},
		},
		{
			name: "login",
			path: "/login",
			contains: []string{
				`<title>Sign in | spiel</title>`,
				`property="og:title" content="Sign in | spiel"`,
				`property="og:url" content="https://play.example.com/login"`,
				`property="og:image" content="https://play.example.com/og/default.png"`,
			},
		},
		{
			name: "stats",
			path: "/stats",
			contains: []string{
				`<title>Stats | spiel</title>`,
				`name="robots" content="noindex, nofollow"`,
				`property="og:url" content="https://play.example.com/stats"`,
			},
		},
		{
			name: "leaderboard_wordle",
			path: "/leaderboard/wordle",
			contains: []string{
				`<title>Wordle Leaderboard | spiel</title>`,
				`property="og:image" content="https://play.example.com/og/wordle.png"`,
				`name="theme-color" content="#04120c"`,
				`Crack the 5-letter word in six guesses.`,
			},
		},
		{
			name: "leaderboard_unknown",
			path: "/leaderboard/unknown",
			contains: []string{
				`<title>Leaderboard | spiel</title>`,
				`property="og:image" content="https://play.example.com/og/default.png"`,
			},
		},
		{
			name: "live_room_no_host_leak",
			path: "/room/" + strings.ToLower(roomCode),
			contains: []string{
				`<title>Join Room ` + roomCode + ` | spiel</title>`,
				`property="og:url" content="https://play.example.com/room/` + roomCode + `"`,
				`Lobby, 1/16 player`,
				`name="robots" content="noindex, nofollow"`,
			},
			excludes: []string{
				"SecretHostName",
				"secret_host",
			},
		},
		{
			name: "solo",
			path: "/solo/11111111-1111-1111-1111-111111111111",
			contains: []string{
				`<title>Solo Match | spiel</title>`,
				`name="robots" content="noindex, nofollow"`,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
			}
			body := rec.Body.String()
			for _, want := range tc.contains {
				if !strings.Contains(body, want) {
					t.Errorf("GET %s missing %q in HTML head", tc.path, want)
				}
			}
			for _, forbid := range tc.excludes {
				if strings.Contains(body, forbid) {
					t.Errorf("GET %s leaked forbidden string %q", tc.path, forbid)
				}
			}
		})
	}

	for _, img := range []string{
		"/og/default.png",
		"/og/wordle.png",
		"/og/wordbomb.png",
		"/og/krillion.png",
		"/og/higherlower.png",
	} {
		t.Run("og_image_"+img, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, img, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", img, rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
				t.Errorf("GET %s Content-Type = %q, want image/png", img, ct)
			}
			if rec.Body.Len() == 0 {
				t.Errorf("GET %s returned empty body", img)
			}
		})
	}
}
