package ws

import (
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"spiel/internal/apperr"
	"spiel/internal/auth"
	"spiel/internal/redisstore"
)

type userScopeKey struct {
	userID   uuid.UUID
	scopeKey string
}

type Hub struct {
	mu          sync.RWMutex
	bySession   map[string]map[*Client]struct{}
	byUser      map[uuid.UUID]map[*Client]struct{}
	byScope     map[string]map[*Client]struct{}
	byUserScope map[userScopeKey]map[*Client]struct{}
	logger      *slog.Logger
}

func NewHub(logger *slog.Logger) *Hub {
	return &Hub{
		bySession:   make(map[string]map[*Client]struct{}),
		byUser:      make(map[uuid.UUID]map[*Client]struct{}),
		byScope:     make(map[string]map[*Client]struct{}),
		byUserScope: make(map[userScopeKey]map[*Client]struct{}),
		logger:      logger,
	}
}

func (h *Hub) CanRegister(userID uuid.UUID, scopeKey string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	usk := userScopeKey{userID: userID, scopeKey: scopeKey}
	return len(h.byUserScope[usk]) < MaxTabsPerUserScope
}

func (h *Hub) Register(c *Client) error {
	return h.RegisterWithCallback(c, nil)
}

func (h *Hub) RegisterWithCallback(c *Client, onRegistered func()) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	usk := userScopeKey{userID: c.userID, scopeKey: c.scopeKey}
	if len(h.byUserScope[usk]) >= MaxTabsPerUserScope {
		return apperr.New(apperr.CodeTooManyConnections, "maximum connections reached for this room or session")
	}

	sessKey := hex.EncodeToString(c.sessionHash)
	addClient(h.bySession, sessKey, c)
	addClient(h.byUser, c.userID, c)
	addClient(h.byScope, c.scopeKey, c)
	addClient(h.byUserScope, usk, c)
	if onRegistered != nil {
		onRegistered()
	}
	return nil
}

func (h *Hub) Unregister(c *Client) int {
	return h.UnregisterWithCallback(c, nil)
}

func (h *Hub) UnregisterWithCallback(c *Client, onUnregistered func(remaining int)) int {
	h.mu.Lock()
	defer h.mu.Unlock()

	sessKey := hex.EncodeToString(c.sessionHash)
	removeClient(h.bySession, sessKey, c)
	removeClient(h.byUser, c.userID, c)
	removeClient(h.byScope, c.scopeKey, c)

	usk := userScopeKey{userID: c.userID, scopeKey: c.scopeKey}
	removeClient(h.byUserScope, usk, c)
	remaining := len(h.byUserScope[usk])
	if onUnregistered != nil {
		onUnregistered(remaining)
	}
	return remaining
}

func (h *Hub) CloseAll(code websocket.StatusCode, reason string) {
	h.mu.RLock()
	var targets []*Client
	for _, set := range h.byScope {
		for c := range set {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range targets {
		c.Close(code, reason)
	}
}

func (h *Hub) DisconnectSession(tokenHash []byte, code websocket.StatusCode, reason string) {
	sessKey := hex.EncodeToString(tokenHash)
	h.mu.RLock()
	var targets []*Client
	for c := range h.bySession[sessKey] {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		c.Close(code, reason)
	}
}

func (h *Hub) DisconnectUser(userID uuid.UUID, code websocket.StatusCode, reason string) {
	h.mu.RLock()
	var targets []*Client
	for c := range h.byUser[userID] {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		c.Close(code, reason)
	}
}

func (h *Hub) KickUserFromScope(scopeKey string, userID uuid.UUID, code websocket.StatusCode, reason string) {
	usk := userScopeKey{userID: userID, scopeKey: scopeKey}
	h.mu.RLock()
	var targets []*Client
	for c := range h.byUserScope[usk] {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		c.Close(code, reason)
	}
}

func (h *Hub) ActiveSessions() []auth.SessionRef {
	h.mu.RLock()
	defer h.mu.RUnlock()

	refs := make([]auth.SessionRef, 0, len(h.bySession))
	for _, set := range h.bySession {
		for c := range set {
			hashCopy := make([]byte, len(c.sessionHash))
			copy(hashCopy, c.sessionHash)
			refs = append(refs, auth.SessionRef{
				TokenHash: hashCopy,
				UserID:    c.userID,
			})
			break
		}
	}
	return refs
}

func (h *Hub) DeliverEnvelope(scopeKey string, env redisstore.Envelope) {
	h.mu.RLock()
	var targets []*Client
	for c := range h.byScope[scopeKey] {
		if env.TargetUserID != nil && c.userID != *env.TargetUserID {
			continue
		}
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	if len(targets) == 0 {
		return
	}

	if len(env.PersonalStreaks) == 0 {
		for _, c := range targets {
			c.Enqueue(env.Message)
		}
		return
	}

	for _, c := range targets {
		msg := personalizeEnvelopeMessage(env, c.userID)
		c.Enqueue(msg)
	}
}

func personalizeEnvelopeMessage(env redisstore.Envelope, viewerID uuid.UUID) []byte {
	if len(env.PersonalStreaks) == 0 {
		return env.Message
	}

	var parsed struct {
		Type        string         `json:"type"`
		Payload     map[string]any `json:"payload"`
		Seq         uint64         `json:"seq,omitempty"`
		ServerNowMs int64          `json:"server_now_ms,omitempty"`
	}
	if err := json.Unmarshal(env.Message, &parsed); err != nil {
		return env.Message
	}
	if parsed.Type != MsgMatchFinished {
		return env.Message
	}
	if parsed.Payload == nil {
		parsed.Payload = make(map[string]any)
	}
	delete(parsed.Payload, "personal_streaks")
	delete(parsed.Payload, "PersonalStreaks")
	if streak, ok := env.PersonalStreaks[viewerID]; ok {
		parsed.Payload["updated_personal_streak"] = streak
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return env.Message
	}
	return out
}

func addClient[K comparable](m map[K]map[*Client]struct{}, key K, c *Client) {
	set, ok := m[key]
	if !ok {
		set = make(map[*Client]struct{})
		m[key] = set
	}
	set[c] = struct{}{}
}

func removeClient[K comparable](m map[K]map[*Client]struct{}, key K, c *Client) {
	set, ok := m[key]
	if !ok {
		return
	}
	delete(set, c)
	if len(set) == 0 {
		delete(m, key)
	}
}
