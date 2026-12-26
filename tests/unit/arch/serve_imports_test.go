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
)

func TestArch_OnlyServeImportsGames(t *testing.T) {
	root := repoRoot(t)
	allowedRel := filepath.Join("internal", "cli", "serve.go")
	fset := token.NewFileSet()

	for _, topDir := range []string{"cmd", "internal"} {
		dir := filepath.Join(root, topDir)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if strings.HasPrefix(rel, filepath.Join("internal", "games")+string(filepath.Separator)) || rel == allowedRel {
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
				if impPath == "spiel/internal/games" || strings.HasPrefix(impPath, "spiel/internal/games/") {
					t.Errorf("%s imports %q; only %s may import internal/games", rel, impPath, allowedRel)
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("walk %s: %v", dir, err)
		}
	}

	servePath := filepath.Join(root, allowedRel)
	if _, err := os.Stat(servePath); err != nil {
		t.Fatalf("missing %s: %v", allowedRel, err)
	}
	f, err := parser.ParseFile(fset, servePath, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse %s: %v", allowedRel, err)
	}
	importsGames := false
	for _, imp := range f.Imports {
		impPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if impPath == "spiel/internal/games" {
			importsGames = true
			break
		}
	}
	if !importsGames {
		t.Errorf("%s must import spiel/internal/games to call RegisterAll", allowedRel)
	}
}
