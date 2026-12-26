package arch_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func TestArch_CoreNeverImportsGames(t *testing.T) {
	root := repoRoot(t)
	corePkgs := []string{
		"internal/apperr",
		"internal/config",
		"internal/db",
		"internal/redisstore",
		"internal/game",
		"internal/room",
		"internal/ws",
		"internal/api",
		"internal/stats",
		"internal/auth",
	}

	fset := token.NewFileSet()
	for _, rel := range corePkgs {
		dir := filepath.Join(root, rel)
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
				if impPath == "spiel/internal/games" || strings.HasPrefix(impPath, "spiel/internal/games/") {
					t.Errorf("%s imports forbidden plugin package %q", path, impPath)
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("walk %s: %v", dir, err)
		}
	}
}

func TestArch_CoreHasNoGameSlugLiterals(t *testing.T) {
	root := repoRoot(t)
	checkedPkgs := []string{
		"internal/game",
		"internal/room",
		"internal/ws",
		"internal/api",
		"internal/stats",
		"internal/auth",
		"internal/db",
		"internal/redisstore",
	}
	forbidden := map[string]bool{
		"wordle":      true,
		"krillion":    true,
		"wordbomb":    true,
		"higherlower": true,
	}

	fset := token.NewFileSet()
	for _, rel := range checkedPkgs {
		dir := filepath.Join(root, rel)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Errorf("parse %s: %v", path, err)
				return nil
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				if forbidden[val] {
					t.Errorf("%s contains forbidden game slug literal %q", path, val)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Errorf("walk %s: %v", dir, err)
		}
	}
}
