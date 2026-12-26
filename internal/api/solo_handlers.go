package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"spiel/internal/apperr"
	"spiel/internal/game"
)

func (s *Server) handleStartSolo(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionFromContext(r.Context())
	if !ok {
		writeAppError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
		return
	}
	if s.deps.Rooms == nil {
		writeAppError(w, apperr.New(apperr.CodeInternalError, "room manager not initialized"))
		return
	}

	slug := strings.TrimSpace(r.PathValue("slug"))
	if slug == "" {
		writeAppError(w, apperr.New(apperr.CodeInvalidRequest, "game slug is required"))
		return
	}

	var req struct {
		Mode   string          `json:"mode"`
		Config json.RawMessage `json:"config"`
	}
	if err := decodeJSON(r, &req); err != nil {
		// Allow empty body to default to solo mode with empty config.
		req.Mode = string(game.ModeSolo)
		req.Config = json.RawMessage(`{}`)
	}

	mode := game.Mode(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = game.ModeSolo
	}
	cfg := req.Config
	if len(cfg) == 0 {
		cfg = json.RawMessage(`{}`)
	}

	res, err := s.deps.Rooms.StartOrResumeSolo(r.Context(), sess.User, slug, mode, cfg)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if res.Resumed {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}
