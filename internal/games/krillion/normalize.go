package krillion

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Normalize applies symmetric Unicode normalization for Krillion answer matching:
// NFKC -> NFD strip unicode.Mn -> lowercase -> remove apostrophes ->
// non-letter/digit to space -> collapse whitespace -> trim ->
// strip single leading "the ", "a ", or "an " only if remainder is non-empty.
func Normalize(input string) string {
	decomposed := norm.NFD.String(norm.NFKC.String(input))
	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}

	lower := strings.ToLower(b.String())
	var cleaned strings.Builder
	cleaned.Grow(len(lower))
	for _, r := range lower {
		if r == '\'' || r == '\u2019' {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cleaned.WriteRune(r)
		} else {
			cleaned.WriteByte(' ')
		}
	}

	collapsed := strings.Join(strings.Fields(cleaned.String()), " ")
	for _, prefix := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(collapsed, prefix) {
			trimmed := strings.TrimPrefix(collapsed, prefix)
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return collapsed
}
