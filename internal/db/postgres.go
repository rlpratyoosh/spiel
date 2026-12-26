package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotImplemented = errors.New("not implemented")

func Open(ctx context.Context, databaseURL string, maxConns int32) (*pgxpool.Pool, error) {
	return nil, ErrNotImplemented
}
