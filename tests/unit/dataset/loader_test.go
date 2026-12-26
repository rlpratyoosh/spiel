package dataset_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"spiel/internal/dataset"
)

var (
	wordleWordRE   = regexp.MustCompile(`^[a-z]{5}$`)
	wordBombWordRE = regexp.MustCompile(`^[a-z]{2,}$`)
)

var validKrillionTiers = map[string]bool{
	"plankton":   true,
	"too_clever": true,
	"schooler":   true,
	"rare":       true,
	"deep_cut":   true,
	"krillion":   true,
}

type rawKrillionPack struct {
	PackID  string `json:"pack_id"`
	Title   string `json:"title"`
	Prompts []struct {
		ID       string `json:"id"`
		Text     string `json:"text"`
		Category string `json:"category"`
		Entries  []struct {
			CanonicalID string   `json:"canonical_id"`
			Canonical   string   `json:"canonical"`
			Aliases     []string `json:"aliases"`
			Tier        string   `json:"tier"`
		} `json:"entries"`
	} `json:"prompts"`
}

type rawHigherLowerDeck struct {
	DeckID      string `json:"deck_id"`
	Title       string `json:"title"`
	MetricLabel string `json:"metric_label"`
	Unit        string `json:"unit"`
	Source      string `json:"source"`
	Items       []struct {
		ID       string  `json:"id"`
		Name     string  `json:"name"`
		Subtitle string  `json:"subtitle"`
		Value    float64 `json:"value"`
	} `json:"items"`
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", "..", ".."))
}

func testdataDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "tests", "testdata")
}

func dataDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "data")
}

func copyDir(t *testing.T, src, dst string, skip map[string]bool) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		top := strings.Split(rel, string(filepath.Separator))[0]
		if skip[top] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatalf("copyDir(%s -> %s): %v", src, dst, err)
	}
}

func cloneValidTestdata(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	copyDir(t, testdataDir(t), dst, map[string]bool{"invalid": true})
	return dst
}

func assertValidationError(t *testing.T, err error, context string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected error, got nil", context)
	}
	if errors.Is(err, dataset.ErrNotImplemented) {
		t.Fatalf("%s: dataset.LoadAll returned ErrNotImplemented", context)
	}
}

func assertValidBundle(t *testing.T, b *dataset.Bundle) {
	t.Helper()
	if b == nil {
		t.Fatal("bundle is nil")
	}

	if b.Wordle == nil {
		t.Fatal("bundle.Wordle is nil")
	}
	if len(b.Wordle.Answers) < 365 {
		t.Fatalf("expected >= 365 Wordle answers, got %d", len(b.Wordle.Answers))
	}
	if len(b.Wordle.ValidGuesses) < len(b.Wordle.Answers) {
		t.Fatalf("expected ValidGuesses (%d) >= Answers (%d)", len(b.Wordle.ValidGuesses), len(b.Wordle.Answers))
	}
	if !sort.StringsAreSorted(b.Wordle.Answers) {
		t.Fatal("expected Wordle.Answers to be sorted ascending")
	}
	seenWordle := make(map[string]struct{}, len(b.Wordle.Answers))
	for _, w := range b.Wordle.Answers {
		if !wordleWordRE.MatchString(w) {
			t.Fatalf("invalid Wordle answer %q", w)
		}
		if _, dup := seenWordle[w]; dup {
			t.Fatalf("duplicate Wordle answer %q", w)
		}
		seenWordle[w] = struct{}{}
		if _, ok := b.Wordle.ValidGuesses[w]; !ok {
			t.Fatalf("Wordle answer %q missing from ValidGuesses", w)
		}
	}
	for w := range b.Wordle.ValidGuesses {
		if !wordleWordRE.MatchString(w) {
			t.Fatalf("invalid Wordle guess %q", w)
		}
	}

	if b.Krillion == nil {
		t.Fatal("bundle.Krillion is nil")
	}
	if len(b.Krillion.Prompts) < 7 {
		t.Fatalf("expected >= 7 Krillion prompts, got %d", len(b.Krillion.Prompts))
	}
	if len(b.Krillion.PromptsByID) != len(b.Krillion.Prompts) {
		t.Fatalf("Krillion PromptsByID len (%d) != Prompts len (%d)", len(b.Krillion.PromptsByID), len(b.Krillion.Prompts))
	}
	seenPacks := make(map[string]struct{}, len(b.Krillion.Packs))
	for _, p := range b.Krillion.Packs {
		if p.PackID == "" {
			t.Fatal("Krillion pack has empty PackID")
		}
		if _, dup := seenPacks[p.PackID]; dup {
			t.Fatalf("duplicate Krillion PackID %q", p.PackID)
		}
		seenPacks[p.PackID] = struct{}{}
	}
	for i, pr := range b.Krillion.Prompts {
		if pr.ID == "" {
			t.Fatalf("Krillion prompt %d has empty ID", i)
		}
		if i > 0 && b.Krillion.Prompts[i-1].ID >= pr.ID {
			t.Fatalf("Krillion prompts not strictly sorted ascending by ID: %q >= %q", b.Krillion.Prompts[i-1].ID, pr.ID)
		}
		if _, ok := b.Krillion.PromptsByID[pr.ID]; !ok {
			t.Fatalf("Krillion prompt %q missing from PromptsByID", pr.ID)
		}
	}

	if b.WordBomb == nil {
		t.Fatal("bundle.WordBomb is nil")
	}
	if len(b.WordBomb.Words) < 10000 {
		t.Fatalf("expected >= 10000 WordBomb words, got %d", len(b.WordBomb.Words))
	}
	if len(b.WordBomb.WordSet) != len(b.WordBomb.Words) {
		t.Fatalf("WordBomb WordSet len (%d) != Words len (%d)", len(b.WordBomb.WordSet), len(b.WordBomb.Words))
	}
	for _, w := range b.WordBomb.Words {
		if !wordBombWordRE.MatchString(w) {
			t.Fatalf("invalid WordBomb word %q", w)
		}
		if _, ok := b.WordBomb.WordSet[w]; !ok {
			t.Fatalf("WordBomb word %q missing from WordSet", w)
		}
	}

	if b.HigherLower == nil {
		t.Fatal("bundle.HigherLower is nil")
	}
	if len(b.HigherLower.Decks) < 1 {
		t.Fatalf("expected >= 1 HigherLower deck, got %d", len(b.HigherLower.Decks))
	}
	if len(b.HigherLower.DecksByID) != len(b.HigherLower.Decks) {
		t.Fatalf("HigherLower DecksByID len (%d) != Decks len (%d)", len(b.HigherLower.DecksByID), len(b.HigherLower.Decks))
	}
	seenDecks := make(map[string]struct{}, len(b.HigherLower.Decks))
	for _, d := range b.HigherLower.Decks {
		if d.DeckID == "" {
			t.Fatal("HigherLower deck has empty DeckID")
		}
		if _, dup := seenDecks[d.DeckID]; dup {
			t.Fatalf("duplicate HigherLower DeckID %q", d.DeckID)
		}
		seenDecks[d.DeckID] = struct{}{}
		if _, ok := b.HigherLower.DecksByID[d.DeckID]; !ok {
			t.Fatalf("HigherLower deck %q missing from DecksByID", d.DeckID)
		}
	}
}

func assertRawDatasetDirSchemas(t *testing.T, dir string) {
	t.Helper()

	krillionFiles, err := filepath.Glob(filepath.Join(dir, "krillion", "*.json"))
	if err != nil {
		t.Fatalf("glob krillion: %v", err)
	}
	if len(krillionFiles) == 0 {
		t.Fatalf("no krillion JSON files in %s", dir)
	}
	totalPrompts := 0
	for _, f := range krillionFiles {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		var pack rawKrillionPack
		if err := json.Unmarshal(raw, &pack); err != nil {
			t.Fatalf("unmarshal %s: %v", f, err)
		}
		for _, pr := range pack.Prompts {
			totalPrompts++
			if len(pr.Entries) == 0 {
				t.Fatalf("%s prompt %q has zero entries", f, pr.ID)
			}
			seenCID := make(map[string]struct{}, len(pr.Entries))
			for _, e := range pr.Entries {
				if !validKrillionTiers[e.Tier] {
					t.Fatalf("%s prompt %q entry %q has invalid tier %q", f, pr.ID, e.CanonicalID, e.Tier)
				}
				if _, dup := seenCID[e.CanonicalID]; dup {
					t.Fatalf("%s prompt %q has duplicate canonical_id %q", f, pr.ID, e.CanonicalID)
				}
				seenCID[e.CanonicalID] = struct{}{}
			}
		}
	}
	if totalPrompts < 7 {
		t.Fatalf("expected >= 7 total krillion prompts in %s, got %d", dir, totalPrompts)
	}

	hlFiles, err := filepath.Glob(filepath.Join(dir, "higherlower", "*.json"))
	if err != nil {
		t.Fatalf("glob higherlower: %v", err)
	}
	if len(hlFiles) == 0 {
		t.Fatalf("no higherlower JSON files in %s", dir)
	}
	for _, f := range hlFiles {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		var deck rawHigherLowerDeck
		if err := json.Unmarshal(raw, &deck); err != nil {
			t.Fatalf("unmarshal %s: %v", f, err)
		}
		if deck.MetricLabel == "" {
			t.Fatalf("%s has empty metric_label", f)
		}
		if len(deck.Items) < 20 {
			t.Fatalf("%s expected >= 20 items, got %d", f, len(deck.Items))
		}
		seenID := make(map[string]struct{}, len(deck.Items))
		for _, item := range deck.Items {
			if item.Name == "" {
				t.Fatalf("%s item %q has empty name", f, item.ID)
			}
			if _, dup := seenID[item.ID]; dup {
				t.Fatalf("%s has duplicate item id %q", f, item.ID)
			}
			seenID[item.ID] = struct{}{}
			if math.IsNaN(item.Value) || math.IsInf(item.Value, 0) {
				t.Fatalf("%s item %q has non-finite value %v", f, item.ID, item.Value)
			}
		}
	}
}

func TestLoadAll_EmbeddedBundle(t *testing.T) {
	dir := dataDir(t)
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("missing data/ directory: %v", err)
	}
	embedPath := filepath.Join(dir, "embed.go")
	embedBytes, err := os.ReadFile(embedPath)
	if err != nil {
		t.Fatalf("missing data/embed.go: %v", err)
	}
	if !strings.Contains(string(embedBytes), "//go:embed") {
		t.Fatal("data/embed.go must contain a //go:embed directive")
	}

	bundle, err := dataset.LoadAll("", os.DirFS(dir))
	if err != nil {
		t.Fatalf("dataset.LoadAll on data/ failed: %v", err)
	}
	assertValidBundle(t, bundle)
	assertRawDatasetDirSchemas(t, dir)
}

func TestLoadAll_TestdataFixtures(t *testing.T) {
	dir := testdataDir(t)

	bundleEmbedded, err := dataset.LoadAll("", os.DirFS(dir))
	if err != nil {
		t.Fatalf("dataset.LoadAll(embeddedFS) on tests/testdata failed: %v", err)
	}
	assertValidBundle(t, bundleEmbedded)
	if len(bundleEmbedded.Wordle.Answers) != 365 {
		t.Fatalf("expected 365 fixture Wordle answers, got %d", len(bundleEmbedded.Wordle.Answers))
	}
	if len(bundleEmbedded.Wordle.ValidGuesses) != 375 {
		t.Fatalf("expected 375 fixture Wordle valid guesses, got %d", len(bundleEmbedded.Wordle.ValidGuesses))
	}
	if len(bundleEmbedded.Krillion.Prompts) != 7 {
		t.Fatalf("expected 7 fixture Krillion prompts, got %d", len(bundleEmbedded.Krillion.Prompts))
	}
	if len(bundleEmbedded.WordBomb.Words) != 10000 {
		t.Fatalf("expected 10000 fixture WordBomb words, got %d", len(bundleEmbedded.WordBomb.Words))
	}
	if len(bundleEmbedded.HigherLower.Decks) != 1 {
		t.Fatalf("expected 1 fixture HigherLower deck, got %d", len(bundleEmbedded.HigherLower.Decks))
	}

	bundleDir, err := dataset.LoadAll(dir, nil)
	if err != nil {
		t.Fatalf("dataset.LoadAll(dataDir) on tests/testdata failed: %v", err)
	}
	assertValidBundle(t, bundleDir)
}

func TestLoadAll_InvalidFixtures(t *testing.T) {
	invalidDir := filepath.Join(testdataDir(t), "invalid")
	cases := []struct {
		name       string
		fixture    string
		targetPath string
	}{
		{
			name:       "krillion_dup_norm",
			fixture:    "krillion_dup_norm.json",
			targetPath: filepath.Join("krillion", "pack.json"),
		},
		{
			name:       "krillion_bad_tier",
			fixture:    "krillion_bad_tier.json",
			targetPath: filepath.Join("krillion", "pack.json"),
		},
		{
			name:       "higherlower_few_items",
			fixture:    "higherlower_few_items.json",
			targetPath: filepath.Join("higherlower", "deck.json"),
		},
		{
			name:       "wordle_short",
			fixture:    "wordle_short.txt",
			targetPath: filepath.Join("wordle", "answers.txt"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmp := cloneValidTestdata(t)
			raw, err := os.ReadFile(filepath.Join(invalidDir, tc.fixture))
			if err != nil {
				t.Fatalf("read invalid fixture %s: %v", tc.fixture, err)
			}
			if err := os.WriteFile(filepath.Join(tmp, tc.targetPath), raw, 0o644); err != nil {
				t.Fatalf("write target %s: %v", tc.targetPath, err)
			}
			_, loadErr := dataset.LoadAll(tmp, nil)
			assertValidationError(t, loadErr, tc.name)
		})
	}
}

func TestLoadAll_DataDirNoFallback(t *testing.T) {
	validFS := os.DirFS(testdataDir(t))

	t.Run("empty_dir", func(t *testing.T) {
		empty := t.TempDir()
		_, err := dataset.LoadAll(empty, validFS)
		assertValidationError(t, err, "empty SPIEL_DATA_DIR")
	})

	t.Run("missing_dir", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		_, err := dataset.LoadAll(missing, validFS)
		assertValidationError(t, err, "missing SPIEL_DATA_DIR")
	})

	t.Run("partial_dir", func(t *testing.T) {
		partial := t.TempDir()
		copyDir(t, filepath.Join(testdataDir(t), "wordle"), filepath.Join(partial, "wordle"), nil)
		_, err := dataset.LoadAll(partial, validFS)
		assertValidationError(t, err, "partial SPIEL_DATA_DIR")
	})
}

func TestLoadAll_HigherLowerNonFinite(t *testing.T) {
	t.Run("duplicate_item_id", func(t *testing.T) {
		tmp := cloneValidTestdata(t)
		raw, err := os.ReadFile(filepath.Join(tmp, "higherlower", "deck.json"))
		if err != nil {
			t.Fatalf("read deck.json: %v", err)
		}
		var deck rawHigherLowerDeck
		if err := json.Unmarshal(raw, &deck); err != nil {
			t.Fatalf("unmarshal deck.json: %v", err)
		}
		deck.Items[1].ID = deck.Items[0].ID
		mutated, err := json.Marshal(deck)
		if err != nil {
			t.Fatalf("marshal deck.json: %v", err)
		}
		if err := os.WriteFile(filepath.Join(tmp, "higherlower", "deck.json"), mutated, 0o644); err != nil {
			t.Fatalf("write deck.json: %v", err)
		}
		_, loadErr := dataset.LoadAll(tmp, nil)
		assertValidationError(t, loadErr, "duplicate item id")
	})

	t.Run("overflow_inf_value", func(t *testing.T) {
		tmp := cloneValidTestdata(t)
		raw, err := os.ReadFile(filepath.Join(tmp, "higherlower", "deck.json"))
		if err != nil {
			t.Fatalf("read deck.json: %v", err)
		}
		replaced := strings.Replace(string(raw), `"value": 1100`, `"value": 1e309`, 1)
		if replaced == string(raw) {
			t.Fatal("failed to inject overflow float value into deck.json")
		}
		if err := os.WriteFile(filepath.Join(tmp, "higherlower", "deck.json"), []byte(replaced), 0o644); err != nil {
			t.Fatalf("write deck.json: %v", err)
		}
		_, loadErr := dataset.LoadAll(tmp, nil)
		assertValidationError(t, loadErr, "infinite value")
	})

	t.Run("empty_metric_label", func(t *testing.T) {
		tmp := cloneValidTestdata(t)
		raw, err := os.ReadFile(filepath.Join(tmp, "higherlower", "deck.json"))
		if err != nil {
			t.Fatalf("read deck.json: %v", err)
		}
		replaced := strings.Replace(string(raw), `"metric_label": "Elevation"`, `"metric_label": ""`, 1)
		if replaced == string(raw) {
			t.Fatal("failed to clear metric_label in deck.json")
		}
		if err := os.WriteFile(filepath.Join(tmp, "higherlower", "deck.json"), []byte(replaced), 0o644); err != nil {
			t.Fatalf("write deck.json: %v", err)
		}
		_, loadErr := dataset.LoadAll(tmp, nil)
		assertValidationError(t, loadErr, "empty metric_label")
	})
}
