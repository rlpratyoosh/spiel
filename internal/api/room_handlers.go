package api

import (
	"net/http"
	"strings"

	"spiel/internal/apperr"
)

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionFromContext(r.Context())
	if !ok {
		writeAppError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
		return
	}
	if s.deps.Rooms == nil {
		writeAppError(w, apperr.New(apperr.CodeInternalError, "room manager not initialized"))
		return
	}
	code, err := s.deps.Rooms.CreateRoom(r.Context(), sess.User)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"code": code,
	})
}

func (s *Server) handleGetRoom(w http.ResponseWriter, r *http.Request) {
	if s.deps.Rooms == nil {
		writeAppError(w, apperr.New(apperr.CodeRoomNotFound, "room not found"))
		return
	}
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	if code == "" {
		writeAppError(w, apperr.New(apperr.CodeInvalidRequest, "room code is required"))
		return
	}
	preview, err := s.deps.Rooms.GetRoomPreview(r.Context(), code)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}
