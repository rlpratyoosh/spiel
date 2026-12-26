package wordle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"spiel/internal/apperr"
	"spiel/internal/game"
)

const (
	DefaultRoundSeconds = 180
	MinRoundSeconds     = 60
	MaxRoundSeconds     = 600
	MaxGuesses          = 6
)

type Config struct {
	RoundSeconds int `json:"round_seconds"`
}

func defaultConfig() Config {
	return Config{
		RoundSeconds: DefaultRoundSeconds,
	}
}

func configSchema() []game.ConfigField {
	minVal := 0
	maxVal := MaxRoundSeconds
	return []game.ConfigField{
		{
			Key:         "round_seconds",
			Label:       "Round Time Limit (s)",
			Type:        "int",
			Default:     DefaultRoundSeconds,
			Min:         &minVal,
			Max:         &maxVal,
			Description: "Time limit in seconds for multiplayer races (60 to 600, or 0 for untimed).",
		},
	}
}

func parseAndValidateConfig(raw json.RawMessage) (Config, json.RawMessage, error) {
	cfg := defaultConfig()
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "invalid wordle config payload", err)
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			return Config{}, nil, apperr.New(apperr.CodeInvalidConfig, "invalid wordle config payload: trailing data")
		}
	}

	if cfg.RoundSeconds != 0 && (cfg.RoundSeconds < MinRoundSeconds || cfg.RoundSeconds > MaxRoundSeconds) {
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			fmt.Sprintf("round_seconds must be 0 (untimed) or between %d and %d", MinRoundSeconds, MaxRoundSeconds),
		)
	}

	normalized, err := json.Marshal(cfg)
	if err != nil {
		return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "marshal wordle config", err)
	}
	return cfg, normalized, nil
}
