package game

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Mode string

const (
	ModeSolo        Mode = "solo"
	ModeDaily       Mode = "daily"
	ModeMultiplayer Mode = "multiplayer"
)

type Metadata struct {
	Slug                string `json:"slug"`
	Name                string `json:"name"`
	Tagline             string `json:"tagline"`
	MinPlayers          int    `json:"min_players"`
	MaxPlayers          int    `json:"max_players"`
	SupportsSolo        bool   `json:"supports_solo"`
	SupportsDaily       bool   `json:"supports_daily"`
	SoloHasWinCondition bool   `json:"solo_has_win_condition"`
	ThemeSlug           string `json:"theme_slug"`
}

type ConfigOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type ConfigField struct {
	Key         string         `json:"key"`
	Label       string         `json:"label"`
	Type        string         `json:"type"`
	Default     any            `json:"default"`
	Min         *int           `json:"min,omitempty"`
	Max         *int           `json:"max,omitempty"`
	Options     []ConfigOption `json:"options,omitempty"`
	Description string         `json:"description,omitempty"`
}

type MatchPlayer struct {
	UserID      uuid.UUID `json:"user_id"`
	DisplayName string    `json:"display_name"`
	AvatarColor string    `json:"avatar_color"`
}

type MatchInitContext struct {
	MatchID uuid.UUID
	Seed    int64
	Mode    Mode
	Players []MatchPlayer
	Config  json.RawMessage
	SeenIDs []string
	Now     time.Time
}

type State any

type Action struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type RoomEvent struct {
	Type         string          `json:"type"`
	Payload      json.RawMessage `json:"payload,omitempty"`
	TargetUserID *uuid.UUID      `json:"-"`
}

type Transition struct {
	State          State
	NextTickAt     *time.Time
	Events         []RoomEvent
	SkipCheckpoint bool
	Finished       bool
}

type PlayerResult struct {
	UserID uuid.UUID       `json:"user_id"`
	Rank   int             `json:"rank"`
	Score  int             `json:"score"`
	Won    bool            `json:"won"`
	Stats  json.RawMessage `json:"stats,omitempty"`
}

type MatchResult struct {
	Players         []PlayerResult  `json:"players"`
	HasWinCondition bool            `json:"has_win_condition"`
	Summary         json.RawMessage `json:"summary,omitempty"`
	UsedIDs         []string        `json:"-"`
}
