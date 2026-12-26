package wordbomb_test

import (
	"math/rand/v2"
	"testing"

	"spiel/internal/dataset"
	"spiel/internal/games/wordbomb"
)

func TestFragmentIndex_FallbackAndExhaustion(t *testing.T) {
	words := []string{"apple", "apricot", "aptitude", "banana", "bandana", "banish"}
	set := make(map[string]struct{}, len(words))
	for _, w := range words {
		set[w] = struct{}{}
	}
	idx := wordbomb.BuildFragmentIndex(&dataset.WordBombData{Words: words, WordSet: set})
	rng := rand.New(rand.NewPCG(1, 2))

	frag, ok := idx.PickFragment(rng, map[string]struct{}{}, 20)
	if !ok || frag == "" {
		t.Fatalf("expected fallback fragment when minCandidates=20 exceeds pool, got (%q, %v)", frag, ok)
	}

	if _, ok := idx.PickFragment(rng, set, 1); ok {
		t.Fatal("expected PickFragment to report exhausted when all words used")
	}
}
