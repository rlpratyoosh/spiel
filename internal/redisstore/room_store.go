package redisstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type RoomStatus string

const (
	RoomStatusLobby     RoomStatus = "lobby"
	RoomStatusPlaying   RoomStatus = "playing"
	RoomStatusPostMatch RoomStatus = "postmatch"
)

type SeatStatus string

const (
	SeatConnected    SeatStatus = "connected"
	SeatReconnecting SeatStatus = "reconnecting"
	SeatSpectating   SeatStatus = "spectating"
	SeatForfeited    SeatStatus = "forfeited"
)

type RoomRecord struct {
	Code                  string            `json:"code"`
	HostID                uuid.UUID         `json:"host_id"`
	Status                RoomStatus        `json:"status"`
	SelectedGame          string            `json:"selected_game"`
	GameConfig            json.RawMessage   `json:"game_config"`
	CurrentMatchID        *uuid.UUID        `json:"current_match_id,omitempty"`
	CurrentMatchSeed      int64             `json:"current_match_seed,omitempty"`
	CurrentMatchStartedAt *time.Time        `json:"current_match_started_at,omitempty"`
	SessionScores         map[uuid.UUID]int `json:"session_scores"`
	NextJoinSeq           uint64            `json:"next_join_seq"`
	Seq                   uint64            `json:"seq"`
	CreatedAt             time.Time         `json:"created_at"`
}

type PlayerSeat struct {
	UserID         uuid.UUID  `json:"user_id"`
	Status         SeatStatus `json:"status"`
	Ready          bool       `json:"ready"`
	JoinSeq        uint64     `json:"join_seq"`
	DisconnectedAt *time.Time `json:"disconnected_at,omitempty"`
	TabCount       int        `json:"tab_count"`
}

type RoomStore struct {
	client *Client
	ttl    time.Duration
}

func NewRoomStore(client *Client, ttl time.Duration) *RoomStore {
	return &RoomStore{
		client: client,
		ttl:    ttl,
	}
}

func (s *RoomStore) TryCreateRoom(ctx context.Context, rec RoomRecord) (bool, error) {
	payload, err := json.Marshal(rec)
	if err != nil {
		return false, fmt.Errorf("marshal room record: %w", err)
	}
	created, err := s.client.rdb.SetNX(ctx, RoomMetaKey(rec.Code), payload, s.ttl).Result()
	if err != nil {
		return false, WrapUnavailable(err)
	}
	return created, nil
}

func (s *RoomStore) LoadRoom(ctx context.Context, code string) (*RoomRecord, error) {
	raw, err := s.client.rdb.Get(ctx, RoomMetaKey(code)).Bytes()
	if err != nil {
		if IsNotFound(err) {
			return nil, err
		}
		return nil, WrapUnavailable(err)
	}
	var rec RoomRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("unmarshal room record %s: %w", code, err)
	}
	if rec.SessionScores == nil {
		rec.SessionScores = make(map[uuid.UUID]int)
	}
	return &rec, nil
}

func (s *RoomStore) LoadPlayers(ctx context.Context, code string) (map[uuid.UUID]PlayerSeat, error) {
	entries, err := s.client.rdb.HGetAll(ctx, RoomPlayersKey(code)).Result()
	if err != nil {
		return nil, WrapUnavailable(err)
	}
	players := make(map[uuid.UUID]PlayerSeat, len(entries))
	for field, val := range entries {
		userID, err := uuid.Parse(field)
		if err != nil {
			return nil, fmt.Errorf("parse player id %q in room %s: %w", field, code, err)
		}
		var seat PlayerSeat
		if err := json.Unmarshal([]byte(val), &seat); err != nil {
			return nil, fmt.Errorf("unmarshal player seat %s in room %s: %w", field, code, err)
		}
		players[userID] = seat
	}
	return players, nil
}

func (s *RoomStore) LoadKicks(ctx context.Context, code string) (map[uuid.UUID]time.Time, error) {
	entries, err := s.client.rdb.HGetAll(ctx, RoomKicksKey(code)).Result()
	if err != nil {
		return nil, WrapUnavailable(err)
	}
	kicks := make(map[uuid.UUID]time.Time, len(entries))
	for field, val := range entries {
		userID, err := uuid.Parse(field)
		if err != nil {
			return nil, fmt.Errorf("parse kicked user id %q in room %s: %w", field, code, err)
		}
		unixNano, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse kick expiry %q in room %s: %w", val, code, err)
		}
		kicks[userID] = time.Unix(0, unixNano).UTC()
	}
	return kicks, nil
}

func (s *RoomStore) LoadMatchState(ctx context.Context, code string) ([]byte, error) {
	raw, err := s.client.rdb.Get(ctx, RoomMatchKey(code)).Bytes()
	if err != nil {
		if IsNotFound(err) {
			return nil, err
		}
		return nil, WrapUnavailable(err)
	}
	return raw, nil
}

func (s *RoomStore) SaveCheckpoint(ctx context.Context, rec RoomRecord, players map[uuid.UUID]PlayerSeat, matchBytes []byte) error {
	metaBytes, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("marshal room record: %w", err)
	}

	pipe := s.client.rdb.TxPipeline()
	metaKey := RoomMetaKey(rec.Code)
	playersKey := RoomPlayersKey(rec.Code)
	kicksKey := RoomKicksKey(rec.Code)
	matchKey := RoomMatchKey(rec.Code)

	pipe.Set(ctx, metaKey, metaBytes, s.ttl)
	pipe.Del(ctx, playersKey)
	if len(players) > 0 {
		fields := make(map[string]any, len(players))
		for id, seat := range players {
			seatBytes, marshalErr := json.Marshal(seat)
			if marshalErr != nil {
				return fmt.Errorf("marshal player seat %s: %w", id, marshalErr)
			}
			fields[id.String()] = seatBytes
		}
		pipe.HSet(ctx, playersKey, fields)
		pipe.Expire(ctx, playersKey, s.ttl)
	}

	if len(matchBytes) > 0 {
		pipe.Set(ctx, matchKey, matchBytes, s.ttl)
	} else {
		pipe.Del(ctx, matchKey)
	}
	pipe.Expire(ctx, kicksKey, s.ttl)

	if _, err := pipe.Exec(ctx); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *RoomStore) SetKick(ctx context.Context, code string, userID uuid.UUID, expiresAt time.Time) error {
	kicksKey := RoomKicksKey(code)
	pipe := s.client.rdb.TxPipeline()
	pipe.HSet(ctx, kicksKey, userID.String(), strconv.FormatInt(expiresAt.UTC().UnixNano(), 10))
	pipe.Expire(ctx, kicksKey, s.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *RoomStore) DeleteKick(ctx context.Context, code string, userID uuid.UUID) error {
	if err := s.client.rdb.HDel(ctx, RoomKicksKey(code), userID.String()).Err(); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *RoomStore) RefreshTTL(ctx context.Context, code string) error {
	pipe := s.client.rdb.TxPipeline()
	pipe.Expire(ctx, RoomMetaKey(code), s.ttl)
	pipe.Expire(ctx, RoomPlayersKey(code), s.ttl)
	pipe.Expire(ctx, RoomKicksKey(code), s.ttl)
	pipe.Expire(ctx, RoomMatchKey(code), s.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *RoomStore) DeleteRoom(ctx context.Context, code string) error {
	err := s.client.rdb.Del(
		ctx,
		RoomMetaKey(code),
		RoomPlayersKey(code),
		RoomKicksKey(code),
		RoomMatchKey(code),
	).Err()
	if err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *RoomStore) ScanRoomCodes(ctx context.Context) ([]string, error) {
	seen := make(map[string]struct{})
	var codes []string
	var cursor uint64
	prefix := "spiel:room:"
	for {
		keys, nextCursor, err := s.client.rdb.Scan(ctx, cursor, RoomScanPattern, 100).Result()
		if err != nil {
			return nil, WrapUnavailable(err)
		}
		for _, key := range keys {
			code := strings.TrimPrefix(key, prefix)
			if len(code) != 4 || strings.Contains(code, ":") {
				continue
			}
			if _, ok := seen[code]; ok {
				continue
			}
			seen[code] = struct{}{}
			codes = append(codes, code)
		}
		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}
	return codes, nil
}
