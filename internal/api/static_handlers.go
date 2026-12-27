package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"spiel/internal/apperr"
)

func etagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "" || etag == "" {
		return false
	}
	for _, raw := range strings.Split(ifNoneMatch, ",") {
		candidate := strings.TrimSpace(raw)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func contentTypeForPath(filename string, data []byte) string {
	ext := strings.ToLower(path.Ext(filename))
	switch ext {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".json":
		return "application/json; charset=utf-8"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return http.DetectContentType(data)
}

func serveEmbeddedBytes(w http.ResponseWriter, r *http.Request, contentType string, data []byte) {
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`

	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", etag)

	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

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
	serveEmbeddedBytes(w, r, contentType, data)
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
		s.serveIndexHTML(w, r)
		return
	}
	if strings.Contains(cleaned, "..") {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}

	info, err := fs.Stat(s.deps.WebFS, cleaned)
	if err == nil && !info.IsDir() {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeAppError(w, &apperr.Error{
				Code:       apperr.CodeInvalidRequest,
				Message:    "method not allowed",
				HTTPStatus: http.StatusMethodNotAllowed,
			})
			return
		}
		data, readErr := fs.ReadFile(s.deps.WebFS, cleaned)
		if readErr != nil {
			writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
			return
		}
		serveEmbeddedBytes(w, r, contentTypeForPath(cleaned, data), data)
		return
	}

	if path.Ext(cleaned) != "" {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}
	s.serveIndexHTML(w, r)
}

func (s *Server) serveIndexHTML(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(s.deps.WebFS, "index.html")
	if err != nil {
		writeAppError(w, apperr.New(apperr.CodeNotFound, "not found"))
		return
	}
	rendered := s.injectPageMeta(data, r)
	serveEmbeddedBytes(w, r, "text/html; charset=utf-8", rendered)
}
