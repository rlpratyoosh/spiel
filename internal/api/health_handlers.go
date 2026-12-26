package api

import (
	"context"
	"net/http"
	"time"
)

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	dbStatus := "ok"
	redisStatus := "ok"
	healthy := true

	if s.deps.DB == nil {
		dbStatus = "unavailable"
		healthy = false
	} else if err := s.deps.DB.Ping(ctx); err != nil {
		dbStatus = "unavailable"
		healthy = false
	}
	if s.deps.Redis == nil {
		redisStatus = "unavailable"
		healthy = false
	} else if err := s.deps.Redis.Ping(ctx); err != nil {
		redisStatus = "unavailable"
		healthy = false
	}

	status := http.StatusOK
	overall := "ok"
	if !healthy {
		status = http.StatusServiceUnavailable
		overall = "degraded"
	}
	writeJSON(w, status, map[string]string{
		"status": overall,
		"db":     dbStatus,
		"redis":  redisStatus,
	})
}
