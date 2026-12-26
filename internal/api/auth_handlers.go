package api

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"spiel/internal/apperr"
	"spiel/internal/auth"
	"spiel/internal/ws"
)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.limiter != nil && s.deps.Config != nil {
		ip := s.deps.Config.ExtractClientIP(r, s.deps.Logger)
		if allowed, retryAfter := s.limiter.Allow(ip, time.Now()); !allowed {
			secs := int(math.Ceil(retryAfter.Seconds()))
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeAppError(w, apperr.WithRetryAfter(apperr.New(apperr.CodeRateLimited, "too many login attempts"), secs))
			return
		}
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}

	if s.deps.Auth == nil {
		writeAppError(w, apperr.New(apperr.CodeInternalError, "auth service not initialized"))
		return
	}

	user, rawToken, expiresAt, err := s.deps.Auth.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		if ae, ok := apperr.As(err); ok {
			switch ae.Code {
			case apperr.CodeAuthBusy:
				if ae.RetryAfter > 0 {
					w.Header().Set("Retry-After", strconv.Itoa(ae.RetryAfter))
				}
				writeAppError(w, ae)
				return
			case apperr.CodeInvalidCredentials:
				writeAppError(w, ae)
				return
			default:
				writeAppError(w, ae)
				return
			}
		}
		writeError(w, err)
		return
	}

	s.deps.Auth.SetSessionCookie(w, rawToken, expiresAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionFromContext(r.Context())
	if !ok {
		writeAppError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
		return
	}
	if s.deps.Auth != nil {
		if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
			tokenHash, delErr := s.deps.Auth.Logout(r.Context(), cookie.Value)
			if delErr != nil {
				writeError(w, delErr)
				return
			}
			if s.deps.Hub != nil {
				s.deps.Hub.DisconnectSession(tokenHash, ws.CloseSessionRevoked, "session_revoked")
			}
		} else if s.deps.Hub != nil {
			s.deps.Hub.DisconnectSession(sess.TokenHash, ws.CloseSessionRevoked, "session_revoked")
		}
		s.deps.Auth.ClearSessionCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionFromContext(r.Context())
	if !ok {
		writeAppError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": sess.User,
	})
}
