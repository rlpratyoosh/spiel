package wordbomb

import (
	"math/rand/v2"
	"sort"

	"spiel/internal/dataset"
)

// FragmentIndex maps 2- and 3-letter substrings to the dictionary words containing them.
type FragmentIndex struct {
	fragments       []string
	wordsByFragment map[string][]string
}

// BuildFragmentIndex precomputes a deterministic index of all 2- and 3-letter fragments.
func BuildFragmentIndex(ds *dataset.WordBombData) *FragmentIndex {
	wordsByFragment := make(map[string][]string)
	if ds == nil || len(ds.Words) == 0 {
		return &FragmentIndex{
			fragments:       nil,
			wordsByFragment: wordsByFragment,
		}
	}

	seen := make(map[string]struct{}, 32)
	for _, word := range ds.Words {
		n := len(word)
		if n < 2 {
			continue
		}
		clear(seen)
		for size := 2; size <= 3 && size <= n; size++ {
			for i := 0; i <= n-size; i++ {
				frag := word[i : i+size]
				if _, ok := seen[frag]; ok {
					continue
				}
				seen[frag] = struct{}{}
				wordsByFragment[frag] = append(wordsByFragment[frag], word)
			}
		}
	}

	fragments := make([]string, 0, len(wordsByFragment))
	for frag := range wordsByFragment {
		fragments = append(fragments, frag)
	}
	sort.Strings(fragments)

	return &FragmentIndex{
		fragments:       fragments,
		wordsByFragment: wordsByFragment,
	}
}

// PickFragment selects a random fragment satisfying minCandidates unused words,
// falling back to >= 5 unused words and then >= 1 unused word.
// Returns ("", false) when zero unused words remain across the dictionary.
func (idx *FragmentIndex) PickFragment(rng *rand.Rand, used map[string]struct{}, minCandidates int) (string, bool) {
	if idx == nil || len(idx.fragments) == 0 || rng == nil {
		return "", false
	}

	thresholds := []int{minCandidates, 5, 1}
	eligible := make([]string, 0, 64)

	for _, threshold := range thresholds {
		if threshold < 1 {
			continue
		}
		eligible = eligible[:0]
		for _, frag := range idx.fragments {
			if idx.hasAtLeastUnused(frag, used, threshold) {
				eligible = append(eligible, frag)
			}
		}
		if len(eligible) > 0 {
			return eligible[rng.IntN(len(eligible))], true
		}
	}

	return "", false
}

func (idx *FragmentIndex) hasAtLeastUnused(frag string, used map[string]struct{}, threshold int) bool {
	words := idx.wordsByFragment[frag]
	if len(words) < threshold {
		return false
	}
	count := 0
	for _, w := range words {
		if _, burned := used[w]; burned {
			continue
		}
		count++
		if count >= threshold {
			return true
		}
	}
	return false
}
