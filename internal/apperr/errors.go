package apperr

import (
	"errors"
	"net/http"
)

type Code string

const (
	CodeUnauthorized          Code = "unauthorized"
	CodeForbidden             Code = "forbidden"
	CodeNotFound              Code = "not_found"
	CodeInvalidOrigin         Code = "invalid_origin"
	CodeInvalidRequest        Code = "invalid_request"
	CodeInvalidCredentials    Code = "invalid_credentials"
	CodeAuthBusy              Code = "auth_busy"
	CodeUnsupportedMode       Code = "unsupported_mode"
	CodeInvalidConfig         Code = "invalid_config"
	CodeDailyAlreadyCompleted Code = "daily_already_completed"
	CodeDailyAbandoned        Code = "daily_abandoned"
	CodeRoomNotFound          Code = "room_not_found"
	CodeRoomFull              Code = "room_full"
	CodeKickedCooldown        Code = "kicked_cooldown"
	CodeInvalidRoomState      Code = "invalid_room_state"
	CodePlayerCountOutOfRange Code = "player_count_out_of_range"
	CodeCannotKickSelf        Code = "cannot_kick_self"
	CodeNotHost               Code = "not_host"
	CodeTooManyRooms          Code = "too_many_rooms"
	CodeTooManySessions       Code = "too_many_sessions"
	CodeTooManyConnections    Code = "too_many_connections"
	CodeRateLimited           Code = "rate_limited"
	CodeActorOverloaded       Code = "actor_overloaded"
	CodeRedisUnavailable      Code = "redis_unavailable"
	CodeInternalError         Code = "internal_error"
)

type Error struct {
	Code       Code   `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"-"`
	RetryAfter int    `json:"-"`
	Err        error  `json:"-"`
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func New(code Code, message string) *Error {
	return &Error{
		Code:       code,
		Message:    message,
		HTTPStatus: HTTPStatusFor(code),
	}
}

func Wrap(code Code, message string, err error) *Error {
	return &Error{
		Code:       code,
		Message:    message,
		HTTPStatus: HTTPStatusFor(code),
		Err:        err,
	}
}

func WithRetryAfter(err *Error, seconds int) *Error {
	if err == nil {
		return nil
	}
	cp := *err
	cp.RetryAfter = seconds
	return &cp
}

func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func HTTPStatusFor(code Code) int {
	switch code {
	case CodeInvalidRequest, CodeUnsupportedMode, CodeInvalidConfig,
		CodeInvalidRoomState, CodePlayerCountOutOfRange, CodeCannotKickSelf:
		return http.StatusBadRequest
	case CodeUnauthorized, CodeInvalidCredentials:
		return http.StatusUnauthorized
	case CodeForbidden, CodeInvalidOrigin, CodeKickedCooldown, CodeNotHost:
		return http.StatusForbidden
	case CodeNotFound, CodeRoomNotFound:
		return http.StatusNotFound
	case CodeDailyAlreadyCompleted, CodeDailyAbandoned, CodeRoomFull:
		return http.StatusConflict
	case CodeRateLimited, CodeTooManyRooms, CodeTooManySessions, CodeTooManyConnections:
		return http.StatusTooManyRequests
	case CodeAuthBusy, CodeRedisUnavailable, CodeActorOverloaded:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
