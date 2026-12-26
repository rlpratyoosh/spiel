package api

import (
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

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
	Registry *game.Registry
	Stats    *stats.Service
	Rooms    *room.Manager
	WS       *ws.Handler
	WebFS    fs.FS
	Logger   *slog.Logger
}

type Server struct {
	deps Dependencies
	mux  *http.ServeMux
}

func New(deps Dependencies) *Server {
	return &Server{
		deps: deps,
		mux:  http.NewServeMux(),
	}
}

func (s *Server) Handler() http.Handler {
	return s.mux
}
