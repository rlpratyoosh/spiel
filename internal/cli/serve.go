package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spiel/data"
	"spiel/internal/api"
	"spiel/internal/auth"
	"spiel/internal/config"
	"spiel/internal/dataset"
	"spiel/internal/db"
	"spiel/internal/game"
	"spiel/internal/games"
	"spiel/internal/redisstore"
	"spiel/internal/room"
	"spiel/internal/stats"
	"spiel/internal/ws"
	"spiel/web"
)

const shutdownTimeout = 15 * time.Second

func RegisterGames(reg *game.Registry, bundle *dataset.Bundle) error {
	return games.RegisterAll(reg, bundle)
}

type revocationAdapter struct {
	hub   *ws.Hub
	rooms *room.Manager
}

func (a revocationAdapter) DisconnectSession(tokenHash []byte, code websocket.StatusCode, reason string) {
	a.hub.DisconnectSession(tokenHash, code, reason)
}

func (a revocationAdapter) DisconnectUser(userID uuid.UUID, code websocket.StatusCode, reason string) {
	a.hub.DisconnectUser(userID, code, reason)
}

func (a revocationAdapter) HandleUserDeleted(ctx context.Context, userID uuid.UUID) {
	a.rooms.HandleUserDeleted(ctx, userID)
}

func (a revocationAdapter) ActiveSessions() []auth.SessionRef {
	return a.hub.ActiveSessions()
}

func runServe(ctx context.Context, stderr io.Writer, getenv func(string) string) int {
	logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// 1. config.LoadServeConfig + fail-fast validation
	cfg, err := config.LoadServeConfig(getenv, logger)
	if err != nil {
		fmt.Fprintf(stderr, "config error: %v\n", err)
		return 1
	}

	// 2. db.Open + db.Migrate
	pool, err := db.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		fmt.Fprintf(stderr, "postgres error: %v\n", err)
		return 1
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		fmt.Fprintf(stderr, "migration error: %v\n", err)
		return 1
	}

	// 3. redisstore.Open + Ping
	redisClient, err := redisstore.Open(ctx, cfg.RedisURL)
	if err != nil {
		fmt.Fprintf(stderr, "redis error: %v\n", err)
		return 1
	}
	defer func() { _ = redisClient.Close() }()

	if err := redisClient.Ping(ctx); err != nil {
		fmt.Fprintf(stderr, "redis ping error: %v\n", err)
		return 1
	}

	// 4. dataset.LoadAll(cfg.DataDir, data.FS)
	bundle, err := dataset.LoadAll(cfg.DataDir, data.FS)
	if err != nil {
		fmt.Fprintf(stderr, "dataset error: %v\n", err)
		return 1
	}

	// 5. game.NewRegistry + games.RegisterAll
	registry := game.NewRegistry()
	if err := RegisterGames(registry, bundle); err != nil {
		fmt.Fprintf(stderr, "game registration error: %v\n", err)
		return 1
	}

	// 6. auth.NewPasswordHasher + auth.NewService
	hasher, err := auth.NewPasswordHasher()
	if err != nil {
		fmt.Fprintf(stderr, "password hasher error: %v\n", err)
		return 1
	}
	pubsub := redisstore.NewPubSub(redisClient)
	authSvc := auth.NewService(pool, hasher, pubsub, cfg.SessionTTL, cfg.SecureCookies)

	// 7. stats.NewStore + stats.NewService
	statsStore := stats.NewStore(pool)
	statsSvc := stats.NewService(statsStore, registry)

	// 8. ws.NewHub + room.NewManager + room.Recover
	hub := ws.NewHub(logger)
	roomStore := redisstore.NewRoomStore(redisClient, cfg.RoomIdleTTL)
	soloStore := redisstore.NewSoloStore(redisClient, cfg.RoomIdleTTL)
	roomMgr := room.NewManager(room.ManagerDeps{
		Registry:       registry,
		RoomStore:      roomStore,
		SoloStore:      soloStore,
		PubSub:         pubsub,
		Stats:          statsSvc,
		LookupUsers:    lookupUsersFunc(pool),
		DailySalt:      cfg.DailySalt,
		ReconnectGrace: cfg.ReconnectGrace,
		RoomIdleTTL:    cfg.RoomIdleTTL,
		Logger:         logger,
	})
	if err := roomMgr.Recover(ctx); err != nil {
		fmt.Fprintf(stderr, "room recovery error: %v\n", err)
		return 1
	}

	// 9. auth.NewRevalidator (background goroutine)
	revalCtx, cancelReval := context.WithCancel(ctx)
	defer cancelReval()
	revalidator := auth.NewRevalidator(authSvc, pubsub, revocationAdapter{hub: hub, rooms: roomMgr})
	revalDone := make(chan struct{})
	go func() {
		defer close(revalDone)
		_ = revalidator.Run(revalCtx)
	}()

	// 10. api.New + http.Server ListenAndServe
	wsHandler := ws.NewHandler(ws.HandlerDeps{
		Auth:   authSvc,
		Rooms:  roomMgr,
		PubSub: pubsub,
		Redis:  redisClient,
		Hub:    hub,
		Config: cfg,
		Logger: logger,
	})
	limiter := auth.NewIPRateLimiter(10, 10, 10000, 15*time.Minute)
	apiSrv := api.New(api.Dependencies{
		Config:   cfg,
		DB:       pool,
		Redis:    redisClient,
		Auth:     authSvc,
		Limiter:  limiter,
		Registry: registry,
		Stats:    statsSvc,
		Rooms:    roomMgr,
		WS:       wsHandler,
		Hub:      hub,
		WebFS:    web.FS,
		Logger:   logger,
	})

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	sigCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("spiel server listening", "addr", cfg.Addr, "base_url", cfg.BaseURLRaw)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(stderr, "http server error: %v\n", err)
			cancelReval()
			<-revalDone
			return 1
		}
	case <-sigCtx.Done():
		logger.Info("shutdown signal received")
	}

	// 11. Graceful shutdown: stop accept -> snapshot all actors -> close WS 1001 Going Away -> wait in-flight DB writes -> drain pools.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http server shutdown error", "err", err)
	}
	if err := roomMgr.Shutdown(shutdownCtx); err != nil {
		logger.Warn("room manager shutdown error", "err", err)
	}
	hub.CloseAll(websocket.StatusGoingAway, "server shutting down")
	cancelReval()
	<-revalDone

	return 0
}

func lookupUsersFunc(pool *pgxpool.Pool) room.UserLookupFunc {
	return func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]auth.User, error) {
		result := make(map[uuid.UUID]auth.User, len(ids))
		if pool == nil || len(ids) == 0 {
			return result, nil
		}
		rows, err := pool.Query(ctx, `
			SELECT id, username, display_name, avatar_color, role, created_at
			FROM users
			WHERE id = ANY($1)`, ids)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var u auth.User
			if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.AvatarColor, &u.Role, &u.CreatedAt); err != nil {
				return nil, err
			}
			result[u.ID] = u
		}
		return result, rows.Err()
	}
}
