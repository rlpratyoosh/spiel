package api

import (
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"spiel/internal/apperr"
	"spiel/internal/auth"
	"spiel/internal/config"
	"spiel/internal/game"
	"spiel/internal/redisstore"
	"spiel/internal/room"
	"spiel/internal/stats"
	"spiel/internal/ws"
)

type Dependencies struct {
	Config   *config.Config
	DB       *pgxpool.Pool
	Redis    *redisstore.Client
	Auth     *auth.Service
	Limiter  *auth.IPRateLimiter
	Registry *game.Registry
	Stats    *stats.Service
	Rooms    *room.Manager
	WS       *ws.Handler
	Hub      *ws.Hub
	WebFS    fs.FS
	Logger   *slog.Logger
}

type Server struct {
	deps    Dependencies
	limiter *auth.IPRateLimiter
	mux     *http.ServeMux
	handler http.Handler
}

func New(deps Dependencies) *Server {
	limiter := deps.Limiter
	if limiter == nil {
		limiter = auth.NewIPRateLimiter(10, 10, 10000, 15*time.Minute)
	}
	s := &Server{
		deps:    deps,
		limiter: limiter,
		mux:     http.NewServeMux(),
	}
	s.registerRoutes()

	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/games/") {
			s.handleGameAsset(w, r)
			return
		}
		if p == "/ws" {
			if s.deps.WS == nil {
				writeAppError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
				return
			}
			s.deps.WS.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/api/") || p == "/api" {
			RequireCSRF(s.mux).ServeHTTP(w, r)
			return
		}
		s.mux.ServeHTTP(w, r)
	})

	s.handler = AccessLog(deps.Logger)(SecurityHeaders(deps.Config)(root))
	return s
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)

	s.mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	s.mux.Handle("POST /api/auth/logout", s.RequireAuth(http.HandlerFunc(s.handleLogout)))
	s.mux.Handle("GET /api/auth/me", s.RequireAuth(http.HandlerFunc(s.handleMe)))

	s.mux.Handle("GET /api/games", s.RequireAuth(http.HandlerFunc(s.handleListGames)))
	s.mux.Handle("GET /api/stats/me", s.RequireAuth(http.HandlerFunc(s.handleStatsMe)))
	s.mux.Handle("GET /api/leaderboard/{slug}", s.RequireAuth(http.HandlerFunc(s.handleLeaderboard)))

	s.mux.Handle("POST /api/rooms", s.RequireAuth(http.HandlerFunc(s.handleCreateRoom)))
	s.mux.Handle("GET /api/rooms/{code}", s.RequireAuth(http.HandlerFunc(s.handleGetRoom)))

	s.mux.Handle("POST /api/solo/{slug}", s.RequireAuth(http.HandlerFunc(s.handleStartSolo)))

	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
	})

	s.mux.HandleFunc("/", s.handleStaticOrSPA)
}

func (s *Server) Handler() http.Handler {
	return s.handler
}
