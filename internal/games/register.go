package games

import (
	"errors"

	"spiel/internal/dataset"
	"spiel/internal/game"
	"spiel/internal/games/higherlower"
	"spiel/internal/games/krillion"
	"spiel/internal/games/wordbomb"
	"spiel/internal/games/wordle"
)

func RegisterAll(reg *game.Registry, bundle *dataset.Bundle) error {
	if reg == nil {
		return errors.New("registry must not be nil")
	}
	if bundle == nil {
		return errors.New("dataset bundle must not be nil")
	}

	plugins := []game.Plugin{
		higherlower.New(bundle.HigherLower),
		krillion.New(bundle.Krillion),
		wordbomb.New(bundle.WordBomb),
		wordle.New(bundle.Wordle),
	}
	for _, p := range plugins {
		if err := reg.Register(p); err != nil {
			return err
		}
	}
	return nil
}
