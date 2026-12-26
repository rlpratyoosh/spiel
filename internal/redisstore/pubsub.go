package redisstore

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/google/uuid"
)

type Envelope struct {
	Seq             uint64            `json:"seq"`
	Ephemeral       bool              `json:"ephemeral,omitempty"`
	TargetUserID    *uuid.UUID        `json:"target_user_id,omitempty"`
	PersonalStreaks map[uuid.UUID]int `json:"personal_streaks,omitempty"`
	Message         json.RawMessage   `json:"message"`
}

type RevocationReason string

const (
	RevocationPasswd RevocationReason = "passwd"
	RevocationDelete RevocationReason = "delete"
)

type RevocationEvent struct {
	UserID uuid.UUID        `json:"user_id"`
	Reason RevocationReason `json:"reason"`
}

type PubSub struct {
	client *Client
}

func NewPubSub(client *Client) *PubSub {
	return &PubSub{client: client}
}

func (p *PubSub) PublishEnvelope(ctx context.Context, channel string, env Envelope) error {
	payload, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	if err := p.client.rdb.Publish(ctx, channel, payload).Err(); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (p *PubSub) PublishRevocation(ctx context.Context, evt RevocationEvent) error {
	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("marshal revocation event: %w", err)
	}
	if err := p.client.rdb.Publish(ctx, ChannelAuthRevocations, payload).Err(); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (p *PubSub) Subscribe(ctx context.Context, channel string) (<-chan []byte, func() error, error) {
	sub := p.client.rdb.Subscribe(ctx, channel)
	if _, err := sub.Receive(ctx); err != nil {
		_ = sub.Close()
		return nil, nil, WrapUnavailable(err)
	}

	out := make(chan []byte, 64)
	stopCh := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(out)
		defer close(done)
		ch := sub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				payload := []byte(msg.Payload)
				select {
				case out <- payload:
				case <-ctx.Done():
					return
				case <-stopCh:
					return
				}
			}
		}
	}()

	var once sync.Once
	var closeErr error
	unsub := func() error {
		once.Do(func() {
			close(stopCh)
			closeErr = sub.Close()
		})
		<-done
		return closeErr
	}
	return out, unsub, nil
}
