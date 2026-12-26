package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"sort"
)

const minHigherLowerItems = 20

type DeckItem struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Subtitle string  `json:"subtitle"`
	Value    float64 `json:"value"`
}

type Deck struct {
	DeckID      string     `json:"deck_id"`
	Title       string     `json:"title"`
	MetricLabel string     `json:"metric_label"`
	Unit        string     `json:"unit"`
	Source      string     `json:"source"`
	Items       []DeckItem `json:"items"`
}

type HigherLowerData struct {
	Decks     []Deck
	DecksByID map[string]Deck
}

func loadHigherLower(fsys fs.FS) (*HigherLowerData, error) {
	files, err := fs.Glob(fsys, "higherlower/*.json")
	if err != nil {
		return nil, fmt.Errorf("glob higherlower/*.json: %w", err)
	}
	if len(files) == 0 {
		return nil, errors.New("no higherlower/*.json files found")
	}
	sort.Strings(files)

	decks := make([]Deck, 0, len(files))
	decksByID := make(map[string]Deck, len(files))

	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		var deck Deck
		if err := json.Unmarshal(raw, &deck); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		if deck.DeckID == "" {
			return nil, fmt.Errorf("%s: deck_id is empty", file)
		}
		if _, dup := decksByID[deck.DeckID]; dup {
			return nil, fmt.Errorf("%s: duplicate deck_id %q", file, deck.DeckID)
		}
		if deck.MetricLabel == "" {
			return nil, fmt.Errorf("%s: metric_label is empty", file)
		}
		if len(deck.Items) < minHigherLowerItems {
			return nil, fmt.Errorf("%s: items count %d is below minimum %d", file, len(deck.Items), minHigherLowerItems)
		}

		seenItemID := make(map[string]struct{}, len(deck.Items))
		for i, item := range deck.Items {
			if item.ID == "" {
				return nil, fmt.Errorf("%s item %d: id is empty", file, i)
			}
			if _, dup := seenItemID[item.ID]; dup {
				return nil, fmt.Errorf("%s: duplicate item id %q", file, item.ID)
			}
			seenItemID[item.ID] = struct{}{}
			if item.Name == "" {
				return nil, fmt.Errorf("%s item %q: name is empty", file, item.ID)
			}
			if math.IsNaN(item.Value) || math.IsInf(item.Value, 0) {
				return nil, fmt.Errorf("%s item %q: non-finite value %v", file, item.ID, item.Value)
			}
		}

		decks = append(decks, deck)
		decksByID[deck.DeckID] = deck
	}

	sort.Slice(decks, func(i, j int) bool {
		return decks[i].DeckID < decks[j].DeckID
	})

	return &HigherLowerData{
		Decks:     decks,
		DecksByID: decksByID,
	}, nil
}
