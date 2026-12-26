package krillion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"spiel/internal/apperr"
	"spiel/internal/game"
)

const (
	DefaultPreviewSeconds = 3
	MinPreviewSeconds     = 0
	MaxPreviewSeconds     = 5

	DefaultRoundSeconds = 25
	MinRoundSeconds     = 15
	MaxRoundSeconds     = 60

	RevealSeconds      = 4
	TotalPrompts       = 7
	MaxAttempts        = 8
	MaxRawAnswerBytes  = 120
	SubmissionCooldown = 750 * time.Millisecond
	SoloWinScore       = 350
)

type Config struct {
	PreviewSeconds int `json:"preview_seconds"`
	RoundSeconds   int `json:"round_seconds"`
}

func defaultConfig() Config {
	return Config{
		PreviewSeconds: DefaultPreviewSeconds,
		RoundSeconds:   DefaultRoundSeconds,
	}
}

func configSchema() []game.ConfigField {
	minPreview := MinPreviewSeconds
	maxPreview := MaxPreviewSeconds
	minRound := MinRoundSeconds
	maxRound := MaxRoundSeconds
	return []game.ConfigField{
		{
			Key:         "preview_seconds",
			Label:       "Prompt Preview (s)",
			Type:        "int",
			Default:     DefaultPreviewSeconds,
			Min:         &minPreview,
			Max:         &maxPreview,
			Description: "Seconds before answering opens so everyone can read the prompt (0 to 5).",
		},
		{
			Key:         "round_seconds",
			Label:       "Round Timer (s)",
			Type:        "int",
			Default:     DefaultRoundSeconds,
			Min:         &minRound,
			Max:         &maxRound,
			Description: "Active answering duration per prompt in seconds (15 to 60).",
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
			return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "invalid krillion config payload", err)
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			return Config{}, nil, apperr.New(apperr.CodeInvalidConfig, "invalid krillion config payload: trailing data")
		}
	}

	if cfg.PreviewSeconds < MinPreviewSeconds || cfg.PreviewSeconds > MaxPreviewSeconds {
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			fmt.Sprintf("preview_seconds must be between %d and %d", MinPreviewSeconds, MaxPreviewSeconds),
		)
	}
	if cfg.RoundSeconds < MinRoundSeconds || cfg.RoundSeconds > MaxRoundSeconds {
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			fmt.Sprintf("round_seconds must be between %d and %d", MinRoundSeconds, MaxRoundSeconds),
		)
	}

	normalized, err := json.Marshal(cfg)
	if err != nil {
		return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "marshal krillion config", err)
	}
	return cfg, normalized, nil
}
