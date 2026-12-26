package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"spiel/internal/apperr"
)

const maxJSONBodyBytes = 64 * 1024

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAppError(w http.ResponseWriter, ae *apperr.Error) {
	if ae == nil {
		ae = apperr.New(apperr.CodeInternalError, "internal server error")
	}
	if ae.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(ae.RetryAfter))
	}
	writeJSON(w, ae.HTTPStatus, map[string]any{
		"error": map[string]string{
			"code":    string(ae.Code),
			"message": ae.Message,
		},
	})
}

func writeError(w http.ResponseWriter, err error) {
	if ae, ok := apperr.As(err); ok {
		writeAppError(w, ae)
		return
	}
	writeAppError(w, apperr.New(apperr.CodeInternalError, "internal server error"))
}

func decodeJSON(r *http.Request, dst any) error {
	empty, err := decodeOptionalJSON(r, dst)
	if err != nil {
		return err
	}
	if empty {
		return apperr.New(apperr.CodeInvalidRequest, "empty request body")
	}
	return nil
}

func decodeOptionalJSON(r *http.Request, dst any) (bool, error) {
	if r.Body == nil {
		return true, nil
	}
	defer func() { _ = r.Body.Close() }()
	limited := io.LimitReader(r.Body, maxJSONBodyBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return false, apperr.New(apperr.CodeInvalidRequest, "failed to read request body")
	}
	if len(data) > maxJSONBodyBytes {
		return false, apperr.New(apperr.CodeInvalidRequest, "request body too large")
	}
	if len(data) == 0 {
		return true, nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return false, apperr.New(apperr.CodeInvalidRequest, "invalid JSON payload")
	}
	return false, nil
}
