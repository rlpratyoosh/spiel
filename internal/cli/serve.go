package cli

import (
	"spiel/internal/dataset"
	"spiel/internal/game"
	"spiel/internal/games"
)

func RegisterGames(reg *game.Registry, bundle *dataset.Bundle) error {
	return games.RegisterAll(reg, bundle)
}
