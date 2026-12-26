package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"spiel/internal/apperr"
)

func (s *Server) handleGameAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeAppError(w, &apperr.Error{
			Code:       apperr.CodeInvalidRequest,
			Message:    "method not allowed",
			HTTPStatus: http.StatusMethodNotAllowed,
		})
		return
	}
	if s.deps.WebFS == nil {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "asset not found"))
		return
	}
	rawPath := r.URL.Path
	if strings.Contains(rawPath, "..") || strings.Contains(rawPath, "\\") {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "asset not found"))
		return
	}
	if !strings.HasPrefix(rawPath, "/games/") {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "asset not found"))
		return
	}
	rest := strings.TrimPrefix(rawPath, "/games/")
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "asset not found"))
		return
	}
	slug, filename := parts[0], parts[1]
	if s.deps.Registry == nil || !s.deps.Registry.Has(slug) {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "unknown game"))
		return
	}

	var contentType string
	switch filename {
	case "game.js":
		contentType = "text/javascript; charset=utf-8"
	case "theme.css":
		contentType = "text/css; charset=utf-8"
	default:
		writeAppError(w, apperr.New(apperr.CodeNotFound, "asset not found"))
		return
	}

	fsPath := path.Join("games", slug, filename)
	data, err := fs.ReadFile(s.deps.WebFS, fsPath)
	if err != nil {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "asset not found"))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (s *Server) handleStaticOrSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/ws") {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/games/") {
		s.handleGameAsset(w, r)
		return
	}
	if s.deps.WebFS == nil {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}

	cleaned := path.Clean(r.URL.Path)
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." {
		s.serveIndexHTML(w)
		return
	}
	if strings.Contains(cleaned, "..") {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}

	info, err := fs.Stat(s.deps.WebFS, cleaned)
	if err == nil && !info.IsDir() {
		http.FileServer(http.FS(s.deps.WebFS)).ServeHTTP(w, r)
		return
	}

	if path.Ext(cleaned) != "" {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}
	s.serveIndexHTML(w)
}

func (s *Server) serveIndexHTML(w http.ResponseWriter) {
	data, err := fs.ReadFile(s.deps.WebFS, "index.html")
	if err != nil {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
