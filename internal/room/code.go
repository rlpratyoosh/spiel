package room

import (
	"crypto/rand"
	"fmt"
)

// GenerateCode returns a random CodeLength-character room code drawn uniformly
// from CodeAlphabet using crypto/rand rejection sampling.
func GenerateCode() (string, error) {
	alphabetLen := len(CodeAlphabet)
	if alphabetLen == 0 || CodeLength <= 0 {
		return "", fmt.Errorf("invalid room code configuration")
	}
	limit := 256 - (256 % alphabetLen)
	out := make([]byte, CodeLength)
	var buf [1]byte
	for i := 0; i < CodeLength; {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", fmt.Errorf("generate room code random byte: %w", err)
		}
		v := int(buf[0])
		if v >= limit {
			continue
		}
		out[i] = CodeAlphabet[v%alphabetLen]
		i++
	}
	return string(out), nil
}
