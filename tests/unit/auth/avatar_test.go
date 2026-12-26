package auth_test

import (
	"slices"
	"testing"

	"spiel/internal/auth"
)

func TestAvatarColorForUsername_Deterministic(t *testing.T) {
	palette := []string{
		"#2563eb",
		"#0d9488",
		"#16a34a",
		"#ca8a04",
		"#ea580c",
		"#dc2626",
		"#9333ea",
		"#db2777",
	}

	c1 := auth.AvatarColorForUsername("alice")
	c2 := auth.AvatarColorForUsername("alice")
	c3 := auth.AvatarColorForUsername("ALICE")
	if c1 != c2 || c1 != c3 {
		t.Fatalf("AvatarColorForUsername not deterministic/case-insensitive: %q %q %q", c1, c2, c3)
	}
	if !slices.Contains(palette, c1) {
		t.Fatalf("color %q not in palette %v", c1, palette)
	}

	seen := make(map[string]bool)
	for _, u := range []string{"alice", "bob", "charlie", "dave", "eve", "frank", "grace", "heidi", "ivan", "judy", "mallory", "oscar", "peggy", "trent", "victor", "walter"} {
		col := auth.AvatarColorForUsername(u)
		if !slices.Contains(palette, col) {
			t.Fatalf("user %q got invalid color %q", u, col)
		}
		seen[col] = true
	}
	if len(seen) < 2 {
		t.Fatalf("expected palette distribution, got only %d distinct colors", len(seen))
	}
}
