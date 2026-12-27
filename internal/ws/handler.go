package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/auth"
	"spiel/internal/config"
	"spiel/internal/redisstore"
	"spiel/internal/room"
)

type HandlerDeps struct {
	Auth   *auth.Service
	Rooms  *room.Manager
	PubSub *redisstore.PubSub
	Redis  *redisstore.Client
	Hub    *Hub
	Config *config.Config
	Logger *slog.Logger
}

type Handler struct {
	auth   *auth.Service
	rooms  *room.Manager
	pubsub *redisstore.PubSub
	redis  *redisstore.Client
	hub    *Hub
	cfg    *config.Config
	logger *slog.Logger
}

func NewHandler(deps HandlerDeps) *Handler {
	return &Handler{
		auth:   deps.Auth,
		rooms:  deps.Rooms,
		pubsub: deps.PubSub,
		redis:  deps.Redis,
		hub:    deps.Hub,
		cfg:    deps.Config,
		logger: deps.Logger,
	}
}

const maxUpgradeBuffer = 1024

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSONError(w, &apperr.Error{
			Code:       apperr.CodeInvalidRequest,
			Message:    "method not allowed",
			HTTPStatus: http.StatusMethodNotAllowed,
		})
		return
	}
	ctx := r.Context()

	cookie, err := r.Cookie(auth.SessionCookieName)
	if err != nil || cookie.Value == "" {
		writeJSONError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
		return
	}
	if h.auth == nil {
		writeJSONError(w, apperr.New(apperr.CodeUnauthorized, "authentication required"))
		return
	}
	sess, err := h.auth.ValidateSession(ctx, cookie.Value)
	if err != nil {
		writeErr(w, err)
		return
	}

	if h.cfg == nil || h.cfg.BaseURL == nil {
		writeJSONError(w, apperr.New(apperr.CodeInvalidOrigin, "server base URL is not configured"))
		return
	}
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		writeJSONError(w, apperr.New(apperr.CodeInvalidOrigin, "invalid origin"))
		return
	}
	if err := ValidateOrigin(origins[0], h.cfg.BaseURL); err != nil {
		writeErr(w, err)
		return
	}

	q := r.URL.Query()
	roomParam := strings.TrimSpace(q.Get("room"))
	soloParam := strings.TrimSpace(q.Get("solo"))
	if (roomParam == "" && soloParam == "") || (roomParam != "" && soloParam != "") {
		writeJSONError(w, apperr.New(apperr.CodeInvalidRequest, "specify exactly one of room or solo query parameter"))
		return
	}

	var (
		isRoom      bool
		roomCode    string
		soloID      uuid.UUID
		scopeKey    string
		channel     string
		actor       *room.Actor
		snapshot    *room.RoomSnapshot
		subCh       <-chan []byte
		unsub       func() error
		subCancel   context.CancelFunc
	)

	subCtx, cancelSub := context.WithCancel(ctx)
	subCancel = cancelSub
	cleanupSub := func() {
		subCancel()
		if unsub != nil {
			_ = unsub()
		}
	}

	if roomParam != "" {
		isRoom = true
		roomCode = strings.ToUpper(roomParam)
		scopeKey = "room:" + roomCode

		if h.rooms == nil {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeRoomNotFound, "room not found"))
			return
		}
		var ok bool
		actor, ok = h.rooms.GetRoomActor(roomCode)
		if !ok {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeRoomNotFound, "room not found"))
			return
		}
		if h.hub != nil && !h.hub.CanRegister(sess.User.ID, scopeKey) {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeTooManyConnections, "maximum connections reached for this room"))
			return
		}

		// Subscribe to Redis Pub/Sub BEFORE reading snapshot to prevent event gaps.
		channel = redisstore.RoomEventsChannel(roomCode)
		if h.pubsub != nil {
			subCh, unsub, err = h.pubsub.Subscribe(subCtx, channel)
			if err != nil {
				subCancel()
				writeErr(w, err)
				return
			}
		}

		snapshot, _, err = h.rooms.JoinRoom(ctx, roomCode, sess.User)
		if err != nil {
			cleanupSub()
			writeErr(w, err)
			return
		}
	} else {
		parsedID, parseErr := uuid.Parse(soloParam)
		if parseErr != nil {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeInvalidRequest, "invalid solo session id"))
			return
		}
		soloID = parsedID
		scopeKey = "solo:" + soloID.String()

		if h.rooms == nil {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeNotFound, "session not found"))
			return
		}
		var ok bool
		actor, ok = h.rooms.GetSoloActor(soloID)
		if !ok {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeNotFound, "session not found"))
			return
		}
		if actor.OwnerID() != sess.User.ID {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeForbidden, "not session owner"))
			return
		}
		if h.hub != nil && !h.hub.CanRegister(sess.User.ID, scopeKey) {
			subCancel()
			writeJSONError(w, apperr.New(apperr.CodeTooManyConnections, "maximum connections reached for this session"))
			return
		}

		// Subscribe to Redis Pub/Sub BEFORE reading snapshot to prevent event gaps.
		channel = redisstore.SoloEventsChannel(soloID.String())
		if h.pubsub != nil {
			subCh, unsub, err = h.pubsub.Subscribe(subCtx, channel)
			if err != nil {
				subCancel()
				writeErr(w, err)
				return
			}
		}

		snapshot, _, err = h.rooms.JoinSolo(ctx, soloID, sess.User)
		if err != nil {
			cleanupSub()
			writeErr(w, err)
			return
		}
	}

	// Buffer incoming Pub/Sub envelopes while upgrading the WebSocket and sending snapshot.
	type bufferedEnv struct {
		env redisstore.Envelope
	}
	var bufferDone = make(chan struct{})
	var stopBuffer = make(chan struct{})
	var buffered []bufferedEnv
	if subCh != nil {
		go func() {
			defer close(bufferDone)
			for {
				select {
				case <-stopBuffer:
					return
				case <-subCtx.Done():
					return
				case raw, ok := <-subCh:
					if !ok {
						return
					}
					var env redisstore.Envelope
					if err := json.Unmarshal(raw, &env); err == nil && len(buffered) < maxUpgradeBuffer {
						buffered = append(buffered, bufferedEnv{env: env})
					}
				}
			}
		}()
	} else {
		close(bufferDone)
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Origin strictly validated above by ValidateOrigin.
	})
	if err != nil {
		if h.logger != nil {
			h.logger.Warn("websocket accept failed", "err", err, "scope", scopeKey)
		}
		close(stopBuffer)
		<-bufferDone
		cleanupSub()
		if isRoom && h.rooms != nil {
			h.rooms.RollbackJoin(roomCode, sess.User.ID)
		}
		return
	}

	client := &Client{
		conn:        conn,
		hub:         h.hub,
		actor:       actor,
		redis:       h.redis,
		userID:      sess.User.ID,
		sessionHash: sess.TokenHash,
		scopeKey:    scopeKey,
		isRoom:      isRoom,
		roomCode:    roomCode,
		soloID:      soloID,
		roomIdleTTL: h.cfg.RoomIdleTTL,
		send:        make(chan []byte, clientSendBuffer),
		logger:      h.logger,
	}

	if err := h.hub.RegisterWithCallback(client, func() {
		actor.EnqueueControl(room.ControlCommand{
			Kind:   room.CtrlUserConnected,
			UserID: sess.User.ID,
			At:     time.Now().UTC(),
		})
	}); err != nil {
		close(stopBuffer)
		<-bufferDone
		cleanupSub()
		if isRoom && h.rooms != nil {
			h.rooms.RollbackJoin(roomCode, sess.User.ID)
		}
		client.Close(websocket.StatusPolicyViolation, err.Error())
		return
	}

	defer func() {
		h.hub.UnregisterWithCallback(client, func(_ int) {
			if actor != nil {
				actor.EnqueueControl(room.ControlCommand{
					Kind:   room.CtrlUserDisconnected,
					UserID: sess.User.ID,
					At:     time.Now().UTC(),
				})
			}
		})
		cleanupSub()
		client.Close(websocket.StatusNormalClosure, "")
	}()

	connCtx, cancelConn := context.WithCancel(subCtx)
	defer cancelConn()

	// Start writeLoop and send initial snapshot + optional game.state.
	var writerWG sync.WaitGroup
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		client.writeLoop(connCtx)
		cancelConn()
	}()

	snapshotSeq := snapshot.Seq
	client.sendServerMessage(MsgRoomSnapshot, snapshot)
	if snapshot.Status == redisstore.RoomStatusPlaying && len(snapshot.GameState) > 0 {
		client.sendServerMessage(MsgGameState, json.RawMessage(snapshot.GameState))
	}

	// Stop buffering, flush buffered envelopes where Ephemeral == true || Seq > snapshotSeq.
	close(stopBuffer)
	<-bufferDone
	for _, item := range buffered {
		env := item.env
		if !env.Ephemeral && env.Seq <= snapshotSeq {
			continue
		}
		if env.TargetUserID != nil && *env.TargetUserID != client.userID {
			continue
		}
		client.Enqueue(personalizeEnvelopeMessage(env, client.userID))
	}

	// Stream live Pub/Sub envelopes for this connection.
	var liveSubWG sync.WaitGroup
	if subCh != nil {
		liveSubWG.Add(1)
		go func() {
			defer liveSubWG.Done()
			for {
				select {
				case <-connCtx.Done():
					return
				case raw, ok := <-subCh:
					if !ok {
						cancelConn()
						return
					}
					var env redisstore.Envelope
					if err := json.Unmarshal(raw, &env); err != nil {
						continue
					}
					if env.TargetUserID != nil && *env.TargetUserID != client.userID {
						continue
					}
					client.Enqueue(personalizeEnvelopeMessage(env, client.userID))
				}
			}
		}()
	}

	client.readLoop(connCtx)
	cancelConn()
	liveSubWG.Wait()
	writerWG.Wait()
}

func writeErr(w http.ResponseWriter, err error) {
	if ae, ok := apperr.As(err); ok {
		writeJSONError(w, ae)
		return
	}
	writeJSONError(w, apperr.New(apperr.CodeInternalError, "internal server error"))
}

func writeJSONError(w http.ResponseWriter, ae *apperr.Error) {
	if ae.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(ae.RetryAfter))
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(ae.HTTPStatus)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    string(ae.Code),
			"message": ae.Message,
		},
	})
}
