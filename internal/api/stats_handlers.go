package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"spiel/internal/apperr"
	"spiel/internal/stats"
)

// handleStatsMe serves GET /api/stats/me.
func (s *Server) handleStatsMe(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionFromContext(r.Context())
	if !ok {
		writeAppError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
		return
	}
	if s.deps.Stats == nil {
		writeAppError(w, apperr.New(apperr.CodeInternalError, "stats service not initialized"))
		return
	}

	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			writeAppError(w, apperr.New(apperr.CodeInvalidRequest, "invalid limit query parameter"))
			return
		}
		limit = parsed
	}

	games, recent, err := s.deps.Stats.GetMe(r.Context(), sess.User.ID, time.Now().UTC(), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	if games == nil {
		games = []stats.GameStatRow{}
	}
	if recent == nil {
		recent = []stats.RecentMatchRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"games":          games,
		"recent_matches": recent,
	})
}

// handleLeaderboard serves GET /api/leaderboard/{slug}.
func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" || s.deps.Registry == nil || !s.deps.Registry.Has(slug) {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "unknown game"))
		return
	}
	if s.deps.Stats == nil {
		writeAppError(w, apperr.New(apperr.CodeInternalError, "stats service not initialized"))
		return
	}

	entries, err := s.deps.Stats.GetLeaderboard(r.Context(), slug)
	if err != nil {
		writeError(w, err)
		return
	}
	if entries == nil {
		entries = []stats.LeaderboardEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"game_slug": slug,
		"entries":   entries,
	})
}
