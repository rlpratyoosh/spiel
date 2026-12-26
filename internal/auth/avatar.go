package auth

import (
	"crypto/sha256"
	"encoding/binary"
	"strings"
)

var avatarPalette = []string{
	"#2563eb",
	"#0d9488",
	"#16a34a",
	"#ca8a04",
	"#ea580c",
	"#dc2626",
	"#9333ea",
	"#db2777",
}

func AvatarColorForUsername(username string) string {
	normalized := strings.ToLower(strings.TrimSpace(username))
	sum := sha256.Sum256([]byte(normalized))
	idx := binary.BigEndian.Uint32(sum[:4]) % uint32(len(avatarPalette))
	return avatarPalette[idx]
}
