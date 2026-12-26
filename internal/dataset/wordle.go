package dataset

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

const minWordleAnswers = 365

var wordleWordRE = regexp.MustCompile(`^[a-z]{5}$`)

type WordleData struct {
	Answers      []string
	ValidGuesses map[string]struct{}
}

func loadWordle(fsys fs.FS) (*WordleData, error) {
	answers, err := readWordList(fsys, "wordle/answers.txt", wordleWordRE)
	if err != nil {
		return nil, err
	}
	if len(answers) < minWordleAnswers {
		return nil, fmt.Errorf("wordle answers count %d is below minimum %d", len(answers), minWordleAnswers)
	}

	guesses, err := readWordList(fsys, "wordle/guesses.txt", wordleWordRE)
	if err != nil {
		return nil, err
	}

	sort.Strings(answers)
	validGuesses := make(map[string]struct{}, len(answers)+len(guesses))
	for _, w := range answers {
		validGuesses[w] = struct{}{}
	}
	for _, w := range guesses {
		validGuesses[w] = struct{}{}
	}
	if len(validGuesses) < len(answers) {
		return nil, fmt.Errorf("wordle valid guesses count %d is less than answers count %d", len(validGuesses), len(answers))
	}

	return &WordleData{
		Answers:      answers,
		ValidGuesses: validGuesses,
	}, nil
}

func readWordList(fsys fs.FS, path string, pattern *regexp.Regexp) ([]string, error) {
	raw, err := fs.ReadFile(fsys, path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	lines := strings.Split(string(raw), "\n")
	seen := make(map[string]struct{}, len(lines))
	words := make([]string, 0, len(lines))
	for i, line := range lines {
		w := strings.TrimSpace(line)
		if w == "" {
			continue
		}
		if !pattern.MatchString(w) {
			return nil, fmt.Errorf("%s line %d: invalid word %q", path, i+1, w)
		}
		if _, dup := seen[w]; dup {
			continue
		}
		seen[w] = struct{}{}
		words = append(words, w)
	}
	return words, nil
}
