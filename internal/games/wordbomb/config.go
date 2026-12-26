package wordbomb

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"spiel/internal/apperr"
	"spiel/internal/game"
)

const (
	DefaultStartingLives = 3
	MaxLives             = 3

	DefaultInitialFuseMs = 10000
	MinInitialFuseMs     = 6000
	MaxInitialFuseMs     = 15000
	MinFuseMs            = 3500
	FuseDecayPerTurnMs   = 250

	MaxTypingDraftLen = 64

	DifficultyEasy   = "easy"
	DifficultyNormal = "normal"
	DifficultyHard   = "hard"

	AlphabetMode21 = "21"
	AlphabetMode26 = "26"

	alphabet21 = "abcdefghijklmnoprstuw"
	alphabet26 = "abcdefghijklmnopqrstuvwxyz"
)

type Config struct {
	StartingLives int    `json:"starting_lives"`
	InitialFuseMs int    `json:"initial_fuse_ms"`
	Difficulty    string `json:"difficulty"`
	AlphabetMode  string `json:"alphabet_mode"`
}

func defaultConfig() Config {
	return Config{
		StartingLives: DefaultStartingLives,
		InitialFuseMs: DefaultInitialFuseMs,
		Difficulty:    DifficultyNormal,
		AlphabetMode:  AlphabetMode21,
	}
}

func configSchema() []game.ConfigField {
	minLives := 1
	maxLives := MaxLives
	minFuse := MinInitialFuseMs
	maxFuse := MaxInitialFuseMs
	return []game.ConfigField{
		{
			Key:         "starting_lives",
			Label:       "Starting Lives",
			Type:        "int",
			Default:     DefaultStartingLives,
			Min:         &minLives,
			Max:         &maxLives,
			Description: "Lives each player starts with (1 to 3).",
		},
		{
			Key:         "initial_fuse_ms",
			Label:       "Initial Fuse (ms)",
			Type:        "int",
			Default:     DefaultInitialFuseMs,
			Min:         &minFuse,
			Max:         &maxFuse,
			Description: "Starting turn fuse duration in milliseconds (6000 to 15000).",
		},
		{
			Key:     "difficulty",
			Label:   "Fragment Difficulty",
			Type:    "select",
			Default: DifficultyNormal,
			Options: []game.ConfigOption{
				{Value: DifficultyEasy, Label: "Easy (50+ words)"},
				{Value: DifficultyNormal, Label: "Normal (20+ words)"},
				{Value: DifficultyHard, Label: "Hard (8+ words)"},
			},
			Description: "Minimum unused candidate words required for each drawn fragment.",
		},
		{
			Key:     "alphabet_mode",
			Label:   "Bonus Checklist Alphabet",
			Type:    "select",
			Default: AlphabetMode21,
			Options: []game.ConfigOption{
				{Value: AlphabetMode21, Label: "21 letters (no Q, V, X, Y, Z)"},
				{Value: AlphabetMode26, Label: "26 letters (full A-Z)"},
			},
			Description: "Alphabet checklist size for earning a bonus life.",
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
			return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "invalid wordbomb config payload", err)
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			return Config{}, nil, apperr.New(apperr.CodeInvalidConfig, "invalid wordbomb config payload: trailing data")
		}
	}

	if cfg.StartingLives < 1 || cfg.StartingLives > MaxLives {
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			fmt.Sprintf("starting_lives must be between 1 and %d", MaxLives),
		)
	}
	if cfg.InitialFuseMs < MinInitialFuseMs || cfg.InitialFuseMs > MaxInitialFuseMs {
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			fmt.Sprintf("initial_fuse_ms must be between %d and %d", MinInitialFuseMs, MaxInitialFuseMs),
		)
	}
	switch cfg.Difficulty {
	case DifficultyEasy, DifficultyNormal, DifficultyHard:
	default:
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			"difficulty must be one of easy, normal, or hard",
		)
	}
	switch cfg.AlphabetMode {
	case AlphabetMode21, AlphabetMode26:
	default:
		return Config{}, nil, apperr.New(
			apperr.CodeInvalidConfig,
			"alphabet_mode must be 21 or 26",
		)
	}

	normalized, err := json.Marshal(cfg)
	if err != nil {
		return Config{}, nil, apperr.Wrap(apperr.CodeInvalidConfig, "marshal wordbomb config", err)
	}
	return cfg, normalized, nil
}

func minCandidatesForDifficulty(difficulty string) int {
	switch difficulty {
	case DifficultyEasy:
		return 50
	case DifficultyHard:
		return 8
	default:
		return 20
	}
}

func fuseDurationMs(initialFuseMs int, turnIndex int) int {
	decay := turnIndex * FuseDecayPerTurnMs
	fuse := initialFuseMs - decay
	if fuse < 3500 {
		return 3500
	}
	return fuse
}

func alphabetForMode(mode string) string {
	if mode == AlphabetMode26 {
		return alphabet26
	}
	return alphabet21
}

func checklistTargetMask(mode string) uint32 {
	alpha := alphabetForMode(mode)
	var mask uint32
	for i := 0; i < len(alpha); i++ {
		mask |= 1 << uint(alpha[i]-'a')
	}
	return mask
}
