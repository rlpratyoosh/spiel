package redisstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"

	"spiel/internal/apperr"
)

var ErrNotImplemented = errors.New("not implemented")

type Client struct {
	rdb *redis.Client
}

func Open(ctx context.Context, redisURL string) (*Client, error) {
	if redisURL == "" {
		return nil, errors.New("redis URL is required")
	}
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis URL: %w", err)
	}
	rdb := redis.NewClient(opts)
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, WrapUnavailable(err)
	}
	return &Client{rdb: rdb}, nil
}

func (c *Client) Raw() *redis.Client {
	if c == nil {
		return nil
	}
	return c.rdb
}

func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.rdb == nil {
		return WrapUnavailable(errors.New("redis client is nil"))
	}
	if err := c.rdb.Ping(ctx).Err(); err != nil {
		return WrapUnavailable(err)
	}
	return nil
}

func (c *Client) Close() error {
	if c == nil || c.rdb == nil {
		return nil
	}
	return c.rdb.Close()
}

func IsNotFound(err error) bool {
	return errors.Is(err, redis.Nil)
}

func WrapUnavailable(err error) error {
	if err == nil {
		return nil
	}
	if appErr, ok := apperr.As(err); ok && appErr.Code == apperr.CodeRedisUnavailable {
		return err
	}
	return apperr.Wrap(apperr.CodeRedisUnavailable, "redis unavailable", err)
}
