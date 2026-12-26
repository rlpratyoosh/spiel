package wordle_test

import (
	"testing"

	"spiel/internal/games/wordle"
)

func TestEvaluateGuess_DuplicateLetters(t *testing.T) {
	tests := []struct {
		target string
		guess  string
		want   [5]wordle.TileState
	}{
		{
			target: "abide",
			guess:  "speed",
			want:   [5]wordle.TileState{wordle.TileAbsent, wordle.TileAbsent, wordle.TilePresent, wordle.TileAbsent, wordle.TilePresent},
		},
		{
			target: "creep",
			guess:  "speed",
			want:   [5]wordle.TileState{wordle.TileAbsent, wordle.TilePresent, wordle.TileCorrect, wordle.TileCorrect, wordle.TileAbsent},
		},
		{
			target: "apple",
			guess:  "apple",
			want:   [5]wordle.TileState{wordle.TileCorrect, wordle.TileCorrect, wordle.TileCorrect, wordle.TileCorrect, wordle.TileCorrect},
		},
		{
			target: "crane",
			guess:  "blimp",
			want:   [5]wordle.TileState{wordle.TileAbsent, wordle.TileAbsent, wordle.TileAbsent, wordle.TileAbsent, wordle.TileAbsent},
		},
		{
			target: "allee",
			guess:  "eagle",
			want:   [5]wordle.TileState{wordle.TilePresent, wordle.TilePresent, wordle.TileAbsent, wordle.TilePresent, wordle.TileCorrect},
		},
	}

	for _, tc := range tests {
		got := wordle.EvaluateGuess(tc.target, tc.guess)
		if got != tc.want {
			t.Errorf("EvaluateGuess(%q, %q) = %v, want %v", tc.target, tc.guess, got, tc.want)
		}
	}
}
