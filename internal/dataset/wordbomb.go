package dataset

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
)

const minWordBombWords = 10000

var wordBombWordRE = regexp.MustCompile(`^[a-z]{2,}$`)

type WordBombData struct {
	Words   []string
	WordSet map[string]struct{}
}

func loadWordBomb(fsys fs.FS) (*WordBombData, error) {
	words, err := readWordList(fsys, "wordbomb/words.txt", wordBombWordRE)
	if err != nil {
		return nil, err
	}
	if len(words) < minWordBombWords {
		return nil, fmt.Errorf("wordbomb words count %d is below minimum %d", len(words), minWordBombWords)
	}

	sort.Strings(words)
	wordSet := make(map[string]struct{}, len(words))
	for _, w := range words {
		wordSet[w] = struct{}{}
	}

	return &WordBombData{
		Words:   words,
		WordSet: wordSet,
	}, nil
}
