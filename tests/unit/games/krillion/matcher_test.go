package krillion_test

import (
	"testing"

	"spiel/internal/dataset"
	"spiel/internal/games/krillion"
)

func TestMatchAnswer_FuzzyAndExactTiers(t *testing.T) {
	prompt := dataset.KrillionPrompt{
		ID:   "p1",
		Text: "Name a test item",
		Entries: []dataset.KrillionEntry{
			{CanonicalID: "short", Canonical: "Paris", NormalizedCanonical: "paris", Tier: dataset.TierPlankton},
			{CanonicalID: "mid", Canonical: "Chicago", NormalizedCanonical: "chicago", Tier: dataset.TierSchooler},
			{CanonicalID: "long", Canonical: "Constantinople", NormalizedCanonical: "constantinople", Tier: dataset.TierRare},
			{CanonicalID: "deep", Canonical: "Timbuktu", NormalizedCanonical: "timbuktu", Tier: dataset.TierDeepCut},
			{CanonicalID: "kril", Canonical: "Valparaiso", NormalizedCanonical: "valparaiso", Tier: dataset.TierKrillion},
		},
	}

	// < 6 runes: exact only.
	if _, ok := krillion.MatchAnswer(prompt, "pariz"); ok {
		t.Error("expected <6 rune candidate to reject distance 1")
	}
	if c, ok := krillion.MatchAnswer(prompt, "Paris"); !ok || c.CanonicalID != "short" {
		t.Errorf("expected exact match for Paris, got (%+v, %v)", c, ok)
	}

	// 6..10 runes: distance <= 1.
	if c, ok := krillion.MatchAnswer(prompt, "chicagx"); !ok || c.CanonicalID != "mid" {
		t.Errorf("expected dist-1 match for chicago, got (%+v, %v)", c, ok)
	}
	if _, ok := krillion.MatchAnswer(prompt, "chicaxx"); ok {
		t.Error("expected 6..10 rune candidate to reject distance 2")
	}

	// >= 11 runes: distance <= 2.
	if c, ok := krillion.MatchAnswer(prompt, "constantinoplx"); !ok || c.CanonicalID != "long" {
		t.Errorf("expected dist-1 match for constantinople, got (%+v, %v)", c, ok)
	}
	if c, ok := krillion.MatchAnswer(prompt, "constantinopxx"); !ok || c.CanonicalID != "long" {
		t.Errorf("expected dist-2 match for constantinople, got (%+v, %v)", c, ok)
	}

	// deep_cut and krillion: exact only regardless of length.
	if _, ok := krillion.MatchAnswer(prompt, "timbuktx"); ok {
		t.Error("expected deep_cut to reject fuzzy match")
	}
	if _, ok := krillion.MatchAnswer(prompt, "valparaisx"); ok {
		t.Error("expected krillion to reject fuzzy match")
	}
}
