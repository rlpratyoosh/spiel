package arch_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"spiel/internal/dataset"
	"spiel/internal/game"
	"spiel/internal/games"
)

func TestArch_NoCrossPluginOrCoreImports(t *testing.T) {
	root := repoRoot(t)
	slugs := []string{"wordle", "krillion", "wordbomb", "higherlower"}
	forbiddenCore := []string{
		"spiel/internal/api",
		"spiel/internal/ws",
		"spiel/internal/room",
		"spiel/internal/stats",
		"spiel/internal/auth",
		"spiel/internal/db",
		"spiel/internal/redisstore",
	}

	fset := token.NewFileSet()
	for _, slug := range slugs {
		dir := filepath.Join(root, "internal", "games", slug)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Errorf("parse %s: %v", path, err)
				return nil
			}
			for _, imp := range f.Imports {
				impPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				for _, core := range forbiddenCore {
					if impPath == core || strings.HasPrefix(impPath, core+"/") {
						t.Errorf("%s imports forbidden core package %q", path, impPath)
					}
				}
				for _, other := range slugs {
					if other == slug {
						continue
					}
					otherPkg := "spiel/internal/games/" + other
					if impPath == otherPkg || strings.HasPrefix(impPath, otherPkg+"/") {
						t.Errorf("%s imports sibling plugin package %q", path, impPath)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("walk %s: %v", dir, err)
		}
	}
}

func TestArch_RegisterAllRegistersFourPlugins(t *testing.T) {
	reg := game.NewRegistry()
	bundle := &dataset.Bundle{
		Wordle:      &dataset.WordleData{},
		Krillion:    &dataset.KrillionData{},
		WordBomb:    &dataset.WordBombData{},
		HigherLower: &dataset.HigherLowerData{},
	}

	if err := games.RegisterAll(reg, bundle); err != nil {
		t.Fatalf("games.RegisterAll returned error: %v", err)
	}

	want := []string{"higherlower", "krillion", "wordbomb", "wordle"}
	got := reg.Slugs()
	if len(got) != len(want) {
		t.Fatalf("registered slugs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("slug[%d] = %q, want %q", i, got[i], want[i])
		}
		if !reg.Has(want[i]) {
			t.Errorf("registry missing plugin %q", want[i])
		}
	}
}
