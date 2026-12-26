package api

import (
	"net/http"

	"spiel/internal/game"
)

type gameListItem struct {
	Meta         game.Metadata      `json:"meta"`
	ConfigSchema []game.ConfigField `json:"config_schema"`
}

func (s *Server) handleListGames(w http.ResponseWriter, _ *http.Request) {
	var items []gameListItem
	if s.deps.Registry != nil {
		for _, p := range s.deps.Registry.List() {
			items = append(items, gameListItem{
				Meta:         p.Meta(),
				ConfigSchema: p.ConfigSchema(),
			})
		}
	}
	if items == nil {
		items = []gameListItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"games": items,
	})
}
