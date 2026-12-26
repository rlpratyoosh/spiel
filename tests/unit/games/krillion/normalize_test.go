package krillion_test

import (
	"testing"

	"spiel/internal/games/krillion"
)

func TestNormalize_UnicodeAndArticles(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"  The  Élan's  Café! ", "elans cafe"},
		{"A River", "river"},
		{"An Island", "island"},
		{"The", "the"},
		{"a", "a"},
		{"an", "an"},
		{"São Paulo", "sao paulo"},
		{"O’Connor", "oconnor"},
		{"  foo---bar  ", "foo bar"},
	}

	for _, tc := range tests {
		got := krillion.Normalize(tc.in)
		if got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
