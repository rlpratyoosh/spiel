package higherlower

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"spiel/internal/apperr"
	"spiel/internal/dataset"
	"spiel/internal/game"
)

const (
	VariantShowdown    = "showdown"
	VariantElimination = "elimination"

	DeckMixed = "mixed"

	ShowdownRounds = 10

	DefaultRoundMs = 10000
	MinRoundMs     = 5000
	MaxRoundMs     = 20000

	MultiplayerRevealDuration = 3 * time.Second
	SoloRevealDuration        = 1500 * time.Millisecond

	BaseCorrectPoints = 100
	MaxSpeedBonus     = 50
)

type Config struct {
	Variant string `json:"variant"`
	Deck    string `json:"deck"`
	RoundMs int    `json:"round_ms"`
}

func defaultConfig() Config {
	return Config{
		Variant: VariantShowdown,
		Deck:    DeckMixed,
		RoundMs: DefaultRoundMs,
	}
}

func configSchema(ds *dataset.HigherLowerData) []game.ConfigField {
	minMs := MinRoundMs
	maxMs := MaxRoundMs

	deckOptions := []game.ConfigOption{
		{Value: DeckMixed, Label: "Mixed (all decks)"},
	}
	if ds != nil {
		for _, deck := range ds.Decks {
			label := deck.Title
			if label == "" {
				label = deck.DeckID
			}
			deckOptions = append(deckOptions, game.ConfigOption{
				Value: deck.DeckID,
				Label: label,
			})
		}
	}

	return []game.ConfigField{
		{
			Key:     "variant",
			Label:   "Multiplayer Variant",
			Type:    "select",
			Default: VariantShowdown,
			Options: []game.ConfigOption{
				{Value: VariantShowdown, Label: "Showdown (10 rounds)"},
				{Value: VariantElimination, Label: "Elimination (last standing)"},
			},
			Description: "Multiplayer format: 10-round points Showdown or survival Elimination.",
		},
		{
			Key:         "deck",
			Label:       "Deck",
			Type:        "select",
			Default:     DeckMixed,
			Options:     deckOptions,
			Description: "Choose a specific comparison deck or mixed mode across all decks.",
		},
		{
			Key:         "round_ms",
			Label:       "Round Time Limit (ms)",
			Type:        "int",
			Default:     DefaultRoundMs,
			Min:         &minMs,
			Max:         &maxMs,
			Description: "Time limit per round in milliseconds (5000 to 20000).",
		},
	}
}

func parseAndValidateConfig(raw json.RawMessage, ds *dataset.HigherLowerData) (Config, json.RawMessage, error) {
	cfg := defaultConfig()
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "invalid higherlower config payload", err)
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			return Config{}, nil, apperr.New(apperr.CodeInvalidConfig, "invalid higherlower config payload: trailing data")
		}
	}

	switch cfg.Variant {
	case VariantShowdown, VariantElimination:
	default:
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			"variant must be showdown or elimination",
		)
	}

	if cfg.Deck == "" {
		cfg.Deck = DeckMixed
	}
	if cfg.Deck != DeckMixed {
		if ds != nil && len(ds.DecksByID) > 0 {
			if _, ok := ds.DecksByID[cfg.Deck]; !ok {
				return Config{}, nil, apperr.New(
					apperr.CodeInvalidConfig,
					fmt.Sprintf("unknown higherlower deck %q", cfg.Deck),
				)
			}
		}
	}

	if cfg.RoundMs < MinRoundMs || cfg.RoundMs > MaxRoundMs {
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			fmt.Sprintf("round_ms must be between %d and %d", MinRoundMs, MaxRoundMs),
		)
	}

	normalized, err := json.Marshal(cfg)
	if err != nil {
		return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "marshal higherlower config", err)
	}
	return cfg, normalized, nil
}
