package krillion

import "spiel/internal/dataset"

// Normalize applies symmetric Unicode normalization for Krillion answer matching:
// NFKC -> NFD strip unicode.Mn -> lowercase -> remove apostrophes ->
// non-letter/digit to space -> collapse whitespace -> trim ->
// strip single leading "the ", "a ", or "an " only if remainder is non-empty.
func Normalize(input string) string {
	return dataset.NormalizeAnswer(input)
}
