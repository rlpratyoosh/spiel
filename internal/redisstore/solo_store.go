package redisstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type SoloRecord struct {
	SessionID             uuid.UUID       `json:"session_id"`
	UserID                uuid.UUID       `json:"user_id"`
	GameSlug              string          `json:"game_slug"`
	Mode                  string          `json:"mode"`
	PlayDate              string          `json:"play_date,omitempty"`
	Status                RoomStatus      `json:"status"`
	Config                json.RawMessage `json:"config"`
	CurrentMatchID        *uuid.UUID      `json:"current_match_id,omitempty"`
	CurrentMatchSeed      int64           `json:"current_match_seed,omitempty"`
	CurrentMatchStartedAt *time.Time      `json:"current_match_started_at,omitempty"`
	SeenIDs               []string        `json:"seen_ids,omitempty"`
	Seq                   uint64          `json:"seq"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

type SoloStore struct {
	client *Client
	ttl    time.Duration
}

func NewSoloStore(client *Client, ttl time.Duration) *SoloStore {
	return &SoloStore{
		client: client,
		ttl:    ttl,
	}
}

func (s *SoloStore) Create(ctx context.Context, rec SoloRecord, matchBytes []byte) error {
	return s.SaveCheckpoint(ctx, rec, matchBytes)
}

func (s *SoloStore) Load(ctx context.Context, sessionID uuid.UUID) (*SoloRecord, error) {
	raw, err := s.client.rdb.Get(ctx, SoloMetaKey(sessionID.String())).Bytes()
	if err != nil {
		if IsNotFound(err) {
			return nil, err
		}
		return nil, WrapUnavailable(err)
	}
	var rec SoloRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("unmarshal solo record %s: %w", sessionID, err)
	}
	return &rec, nil
}

func (s *SoloStore) LoadMatchState(ctx context.Context, sessionID uuid.UUID) ([]byte, error) {
	raw, err := s.client.rdb.Get(ctx, SoloMatchKey(sessionID.String())).Bytes()
	if err != nil {
		if IsNotFound(err) {
			return nil, err
		}
		return nil, WrapUnavailable(err)
	}
	return raw, nil
}

func (s *SoloStore) SaveCheckpoint(ctx context.Context, rec SoloRecord, matchBytes []byte) error {
	metaBytes, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("marshal solo record: %w", err)
	}

	idStr := rec.SessionID.String()
	pipe := s.client.rdb.TxPipeline()
	pipe.Set(ctx, SoloMetaKey(idStr), metaBytes, s.ttl)
	if len(matchBytes) > 0 {
		pipe.Set(ctx, SoloMatchKey(idStr), matchBytes, s.ttl)
	} else {
		pipe.Del(ctx, SoloMatchKey(idStr))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *SoloStore) ExistsBoth(ctx context.Context, sessionID uuid.UUID) (bool, error) {
	idStr := sessionID.String()
	count, err := s.client.rdb.Exists(ctx, SoloMetaKey(idStr), SoloMatchKey(idStr)).Result()
	if err != nil {
		return false, WrapUnavailable(err)
	}
	return count == 2, nil
}

func (s *SoloStore) RefreshTTL(ctx context.Context, sessionID uuid.UUID) error {
	idStr := sessionID.String()
	pipe := s.client.rdb.TxPipeline()
	pipe.Expire(ctx, SoloMetaKey(idStr), s.ttl)
	pipe.Expire(ctx, SoloMatchKey(idStr), s.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *SoloStore) Delete(ctx context.Context, sessionID uuid.UUID) error {
	idStr := sessionID.String()
	if err := s.client.rdb.Del(ctx, SoloMetaKey(idStr), SoloMatchKey(idStr)).Err(); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (s *SoloStore) ScanSessionIDs(ctx context.Context) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{})
	var ids []uuid.UUID
	var cursor uint64
	prefix := "spiel:solo:"
	for {
		keys, nextCursor, err := s.client.rdb.Scan(ctx, cursor, SoloScanPattern, 100).Result()
		if err != nil {
			return nil, WrapUnavailable(err)
		}
		for _, key := range keys {
			rawID := strings.TrimPrefix(key, prefix)
			if rawID == "" || strings.Contains(rawID, ":") {
				continue
			}
			id, err := uuid.Parse(rawID)
			if err != nil {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}
	return ids, nil
}
