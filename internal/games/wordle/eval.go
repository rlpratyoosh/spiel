package wordle

type TileState string

const (
	TileAbsent  TileState = "absent"
	TilePresent TileState = "present"
	TileCorrect TileState = "correct"
)

// EvaluateGuess performs deterministic two-pass Wordle evaluation.
// Greens (exact matches) are locked in the first pass so yellows (present)
// are strictly capped by remaining unmatched target letter occurrences.
func EvaluateGuess(target, guess string) [5]TileState {
	var result [5]TileState
	var remaining [26]int

	for i := 0; i < 5; i++ {
		if guess[i] == target[i] {
			result[i] = TileCorrect
		} else {
			result[i] = TileAbsent
			idx := target[i] - 'a'
			if idx < 26 {
				remaining[idx]++
			}
		}
	}

	for i := 0; i < 5; i++ {
		if result[i] == TileCorrect {
			continue
		}
		idx := guess[i] - 'a'
		if idx < 26 && remaining[idx] > 0 {
			result[i] = TilePresent
			remaining[idx]--
		}
	}

	return result
}
