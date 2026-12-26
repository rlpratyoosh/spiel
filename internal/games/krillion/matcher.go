package krillion

import "spiel/internal/dataset"

type MatchCandidate struct {
	CanonicalID string
	Tier        dataset.KrillionTier
	Points      int
	Distance    int
}

func TierPoints(tier dataset.KrillionTier) int {
	switch tier {
	case dataset.TierPlankton:
		return 10
	case dataset.TierTooClever:
		return 15
	case dataset.TierSchooler:
		return 30
	case dataset.TierRare:
		return 60
	case dataset.TierDeepCut:
		return 85
	case dataset.TierKrillion:
		return 100
	default:
		return 0
	}
}

func TierDisplayName(tier dataset.KrillionTier) string {
	switch tier {
	case dataset.TierPlankton:
		return "Plankton"
	case dataset.TierTooClever:
		return "Too Clever"
	case dataset.TierSchooler:
		return "Schooler"
	case dataset.TierRare:
		return "Rare"
	case dataset.TierDeepCut:
		return "Deep Cut"
	case dataset.TierKrillion:
		return "One in a Krillion"
	default:
		return "Miss"
	}
}

func isProtectedTier(tier dataset.KrillionTier) bool {
	return tier == dataset.TierDeepCut || tier == dataset.TierKrillion
}

func maxAllowedDistance(candidateRuneLen int, tier dataset.KrillionTier) int {
	if isProtectedTier(tier) {
		return 0
	}
	if candidateRuneLen < 6 {
		return 0
	}
	if candidateRuneLen < 11 {
		return 1
	}
	return 2
}

// Levenshtein computes the standard rune-wise edit distance between a and b.
func Levenshtein(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}

	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}

	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			best := del
			if ins < best {
				best = ins
			}
			if sub < best {
				best = sub
			}
			curr[j] = best
		}
		prev, curr = curr, prev
	}

	return prev[len(b)]
}

func isBetterCandidate(a, b MatchCandidate) bool {
	if (a.Distance == 0) != (b.Distance == 0) {
		return a.Distance == 0
	}
	if a.Distance != b.Distance {
		return a.Distance < b.Distance
	}
	if a.Points != b.Points {
		return a.Points < b.Points
	}
	return a.CanonicalID < b.CanonicalID
}

// MatchAnswer matches rawInput against prompt entries using normalized exact
// and tier/length-gated Levenshtein fuzzy matching.
func MatchAnswer(prompt dataset.KrillionPrompt, rawInput string) (MatchCandidate, bool) {
	normInput := Normalize(rawInput)
	if normInput == "" {
		return MatchCandidate{}, false
	}
	inputRunes := []rune(normInput)

	var best MatchCandidate
	found := false

	consider := func(entry dataset.KrillionEntry, preNormalized string, rawCandidate string) {
		normCand := preNormalized
		if normCand == "" {
			normCand = Normalize(rawCandidate)
		}
		if normCand == "" {
			return
		}
		candRunes := []rune(normCand)
		maxDist := maxAllowedDistance(len(candRunes), entry.Tier)
		dist := 0
		if normCand != normInput {
			if maxDist == 0 {
				return
			}
			dist = Levenshtein(candRunes, inputRunes)
			if dist > maxDist {
				return
			}
		}

		cand := MatchCandidate{
			CanonicalID: entry.CanonicalID,
			Tier:        entry.Tier,
			Points:      TierPoints(entry.Tier),
			Distance:    dist,
		}
		if !found || isBetterCandidate(cand, best) {
			best = cand
			found = true
		}
	}

	for _, entry := range prompt.Entries {
		consider(entry, entry.NormalizedCanonical, entry.Canonical)
		for i, alias := range entry.Aliases {
			pre := ""
			if i < len(entry.NormalizedAliases) {
				pre = entry.NormalizedAliases[i]
			}
			consider(entry, pre, alias)
		}
	}

	return best, found
}
