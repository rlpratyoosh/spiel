package room_test

import (
	"strings"
	"testing"

	"spiel/internal/room"
)

func TestGenerateCode_FormatAndAlphabet(t *testing.T) {
	seen := make(map[string]struct{}, 500)
	for range 1000 {
		code, err := room.GenerateCode()
		if err != nil {
			t.Fatalf("GenerateCode: %v", err)
		}
		if len(code) != room.CodeLength {
			t.Fatalf("code %q len = %d, want %d", code, len(code), room.CodeLength)
		}
		for i := range len(code) {
			if !strings.ContainsRune(room.CodeAlphabet, rune(code[i])) {
				t.Fatalf("code %q contains invalid char %q", code, code[i])
			}
		}
		seen[code] = struct{}{}
	}
	if len(seen) < 900 {
		t.Fatalf("expected high uniqueness across 1000 codes, got %d unique", len(seen))
	}
}
