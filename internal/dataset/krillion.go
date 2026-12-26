package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const minKrillionPrompts = 7

type KrillionTier string

const (
	TierPlankton  KrillionTier = "plankton"
	TierTooClever KrillionTier = "too_clever"
	TierSchooler  KrillionTier = "schooler"
	TierRare      KrillionTier = "rare"
	TierDeepCut   KrillionTier = "deep_cut"
	TierKrillion  KrillionTier = "krillion"
)

var validKrillionTiers = map[KrillionTier]bool{
	TierPlankton:  true,
	TierTooClever: true,
	TierSchooler:  true,
	TierRare:      true,
	TierDeepCut:   true,
	TierKrillion:  true,
}

type KrillionEntry struct {
	CanonicalID         string       `json:"canonical_id"`
	Canonical           string       `json:"canonical"`
	Aliases             []string     `json:"aliases"`
	Tier                KrillionTier `json:"tier"`
	NormalizedCanonical string       `json:"-"`
	NormalizedAliases   []string     `json:"-"`
}

type KrillionPrompt struct {
	ID       string          `json:"id"`
	Text     string          `json:"text"`
	Category string          `json:"category"`
	Entries  []KrillionEntry `json:"entries"`
}

type KrillionPack struct {
	PackID  string           `json:"pack_id"`
	Title   string           `json:"title"`
	Prompts []KrillionPrompt `json:"prompts"`
}

type KrillionData struct {
	Packs       []KrillionPack
	Prompts     []KrillionPrompt
	PromptsByID map[string]KrillionPrompt
}

func NormalizeAnswer(s string) string {
	decomposed := norm.NFD.String(norm.NFKC.String(s))
	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}

	lower := strings.ToLower(b.String())
	var cleaned strings.Builder
	cleaned.Grow(len(lower))
	for _, r := range lower {
		if r == '\'' || r == '\u2019' {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cleaned.WriteRune(r)
		} else {
			cleaned.WriteByte(' ')
		}
	}

	collapsed := strings.Join(strings.Fields(cleaned.String()), " ")
	for _, prefix := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(collapsed, prefix) {
			trimmed := strings.TrimPrefix(collapsed, prefix)
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return collapsed
}

func loadKrillion(fsys fs.FS) (*KrillionData, error) {
	files, err := fs.Glob(fsys, "krillion/*.json")
	if err != nil {
		return nil, fmt.Errorf("glob krillion/*.json: %w", err)
	}
	if len(files) == 0 {
		return nil, errors.New("no krillion/*.json files found")
	}
	sort.Strings(files)

	seenPacks := make(map[string]struct{}, len(files))
	seenPrompts := make(map[string]struct{})
	packs := make([]KrillionPack, 0, len(files))
	prompts := make([]KrillionPrompt, 0)

	for _, file := range files {
		raw, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		var pack KrillionPack
		if err := json.Unmarshal(raw, &pack); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		if pack.PackID == "" {
			return nil, fmt.Errorf("%s: pack_id is empty", file)
		}
		if _, dup := seenPacks[pack.PackID]; dup {
			return nil, fmt.Errorf("%s: duplicate pack_id %q", file, pack.PackID)
		}
		seenPacks[pack.PackID] = struct{}{}

		for i := range pack.Prompts {
			pr := &pack.Prompts[i]
			if pr.ID == "" {
				return nil, fmt.Errorf("%s: prompt %d has empty id", file, i)
			}
			if strings.TrimSpace(pr.Text) == "" {
				return nil, fmt.Errorf("%s prompt %q: text is empty", file, pr.ID)
			}
			if _, dup := seenPrompts[pr.ID]; dup {
				return nil, fmt.Errorf("%s: duplicate prompt id %q", file, pr.ID)
			}
			seenPrompts[pr.ID] = struct{}{}

			if len(pr.Entries) == 0 {
				return nil, fmt.Errorf("%s prompt %q: must have at least 1 entry", file, pr.ID)
			}

			seenCanonicalID := make(map[string]struct{}, len(pr.Entries))
			seenNorm := make(map[string]string, len(pr.Entries))

			for j := range pr.Entries {
				e := &pr.Entries[j]
				if e.CanonicalID == "" {
					return nil, fmt.Errorf("%s prompt %q entry %d: empty canonical_id", file, pr.ID, j)
				}
				if _, dup := seenCanonicalID[e.CanonicalID]; dup {
					return nil, fmt.Errorf("%s prompt %q: duplicate canonical_id %q", file, pr.ID, e.CanonicalID)
				}
				seenCanonicalID[e.CanonicalID] = struct{}{}

				if !validKrillionTiers[e.Tier] {
					return nil, fmt.Errorf("%s prompt %q entry %q: invalid tier %q", file, pr.ID, e.CanonicalID, e.Tier)
				}

				normCanon := NormalizeAnswer(e.Canonical)
				if normCanon == "" {
					return nil, fmt.Errorf("%s prompt %q entry %q: canonical normalizes to empty string", file, pr.ID, e.CanonicalID)
				}
				if prevID, exists := seenNorm[normCanon]; exists && prevID != e.CanonicalID {
					return nil, fmt.Errorf("%s prompt %q: normalized collision %q between %q and %q", file, pr.ID, normCanon, prevID, e.CanonicalID)
				}
				seenNorm[normCanon] = e.CanonicalID
				e.NormalizedCanonical = normCanon

				if len(e.Aliases) > 0 {
					e.NormalizedAliases = make([]string, len(e.Aliases))
					for k, alias := range e.Aliases {
						normAlias := NormalizeAnswer(alias)
						if normAlias == "" {
							return nil, fmt.Errorf("%s prompt %q entry %q alias %d: normalizes to empty string", file, pr.ID, e.CanonicalID, k)
						}
						if prevID, exists := seenNorm[normAlias]; exists && prevID != e.CanonicalID {
							return nil, fmt.Errorf("%s prompt %q: normalized collision %q between %q and %q", file, pr.ID, normAlias, prevID, e.CanonicalID)
						}
						seenNorm[normAlias] = e.CanonicalID
						e.NormalizedAliases[k] = normAlias
					}
				}
			}

			prompts = append(prompts, *pr)
		}

		packs = append(packs, pack)
	}

	if len(prompts) < minKrillionPrompts {
		return nil, fmt.Errorf("krillion prompt count %d is below minimum %d", len(prompts), minKrillionPrompts)
	}

	sort.Slice(prompts, func(i, j int) bool {
		return prompts[i].ID < prompts[j].ID
	})

	promptsByID := make(map[string]KrillionPrompt, len(prompts))
	for _, pr := range prompts {
		promptsByID[pr.ID] = pr
	}

	return &KrillionData{
		Packs:       packs,
		Prompts:     prompts,
		PromptsByID: promptsByID,
	}, nil
}
