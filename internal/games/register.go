package games

import (
	"errors"

	"spiel/internal/dataset"
	"spiel/internal/game"
)

var ErrNotImplemented = errors.New("not implemented")

func RegisterAll(reg *game.Registry, bundle *dataset.Bundle) error {
	return ErrNotImplemented
}
