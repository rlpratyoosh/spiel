package dataset

import (
	"errors"
	"io/fs"
)

var ErrNotImplemented = errors.New("not implemented")

type Bundle struct {
	Wordle      *WordleData
	Krillion    *KrillionData
	WordBomb    *WordBombData
	HigherLower *HigherLowerData
}

type WordleData struct {
	Answers      []string
	ValidGuesses map[string]struct{}
}

type KrillionTier string

type KrillionPrompt struct {
	ID string
}

type KrillionPack struct {
	PackID string
}

type KrillionData struct {
	Packs       []KrillionPack
	Prompts     []KrillionPrompt
	PromptsByID map[string]KrillionPrompt
}

type WordBombData struct {
	Words   []string
	WordSet map[string]struct{}
}

type Deck struct {
	DeckID string
}

type HigherLowerData struct {
	Decks     []Deck
	DecksByID map[string]Deck
}

func LoadAll(dataDir string, embeddedFS fs.FS) (*Bundle, error) {
	return nil, ErrNotImplemented
}
