package higherlower_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var higherLowerRequiredFiles = []string{
	"config.go",
	"plugin.go",
	"state.go",
	"view.go",
}

var higherLowerPluginMethods = []string{
	"Meta",
	"ConfigSchema",
	"ValidateConfig",
	"NewMatch",
	"HandleAction",
	"OnTick",
	"NextTickAt",
	"OnPlayerDisconnect",
	"OnPlayerReconnect",
	"ViewForPlayer",
	"MatchResult",
	"MergeExtraStats",
	"MarshalState",
	"UnmarshalState",
}

var forbiddenCoreImports = []string{
	"spiel/internal/api",
	"spiel/internal/ws",
	"spiel/internal/room",
	"spiel/internal/stats",
	"spiel/internal/auth",
	"spiel/internal/db",
	"spiel/internal/redisstore",
	"spiel/internal/games/wordle",
	"spiel/internal/games/krillion",
	"spiel/internal/games/wordbomb",
}

func higherLowerDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	dir := filepath.Clean(filepath.Join(wd, "..", "..", "..", "..", "internal", "games", "higherlower"))
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("missing internal/games/higherlower directory: %v", err)
	}
	return dir
}

func parseHigherLowerFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	path := filepath.Join(higherLowerDir(t), filename)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/games/higherlower/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse internal/games/higherlower/%s: %v", filename, err)
	}
	return f, string(src)
}

func parseAllHigherLowerFiles(t *testing.T) (map[string]*ast.File, string) {
	t.Helper()
	files := make(map[string]*ast.File, len(higherLowerRequiredFiles))
	var combined strings.Builder
	for _, name := range higherLowerRequiredFiles {
		f, src := parseHigherLowerFile(t, name)
		files[name] = f
		combined.WriteString(src)
		combined.WriteByte('\n')
		for _, bad := range forbiddenCoreImports {
			if hasImport(f, bad) {
				t.Fatalf("internal/games/higherlower/%s must not import %s", name, bad)
			}
		}
	}
	return files, combined.String()
}

func hasImport(f *ast.File, path string) bool {
	want := `"` + path + `"`
	for _, imp := range f.Imports {
		if imp.Path.Value == want {
			return true
		}
	}
	return false
}

func findFunc(f *ast.File, receiverType, name string) *ast.FuncDecl {
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != name {
			continue
		}
		if receiverType == "" {
			if fn.Recv == nil {
				return fn
			}
			continue
		}
		if fn.Recv == nil || len(fn.Recv.List) == 0 {
			continue
		}
		expr := fn.Recv.List[0].Type
		if star, ok := expr.(*ast.StarExpr); ok {
			expr = star.X
		}
		if ident, ok := expr.(*ast.Ident); ok && ident.Name == receiverType {
			return fn
		}
	}
	return nil
}

func findFuncInFiles(files map[string]*ast.File, receiverType, name string) *ast.FuncDecl {
	for _, f := range files {
		if fn := findFunc(f, receiverType, name); fn != nil {
			return fn
		}
	}
	return nil
}

func TestHigherLower_SameDeckAndChaining(t *testing.T) {
	files, combined := parseAllHigherLowerFiles(t)

	if findFuncInFiles(files, "", "New") == nil {
		t.Fatal("expected internal/games/higherlower to declare New(ds *dataset.HigherLowerData) *Plugin")
	}
	for _, method := range higherLowerPluginMethods {
		if findFuncInFiles(files, "Plugin", method) == nil {
			t.Errorf("expected (*Plugin).%s to be implemented", method)
		}
	}

	if !strings.Contains(combined, "mixed") {
		t.Error("expected Higher/Lower plugin to support mixed deck selection")
	}
	if !strings.Contains(combined, "ModeSolo") {
		t.Error("expected Higher/Lower plugin to handle ModeSolo chaining")
	}
	if !strings.Contains(combined, "Decks") {
		t.Error("expected Higher/Lower plugin to draw same-deck pairs from dataset.HigherLowerData.Decks")
	}
}

func TestHigherLower_ItemBHiddenAndExactTie(t *testing.T) {
	_, combined := parseAllHigherLowerFiles(t)
	_, viewSrc := parseHigherLowerFile(t, "view.go")

	if !strings.Contains(viewSrc, "omitempty") {
		t.Error("expected view.go to use omitempty so Item B numeric value is omitted during playing phase")
	}
	if !strings.Contains(strings.ToLower(viewSrc), "value") {
		t.Error("expected view.go to include item value field for reveal phase")
	}
	if !strings.Contains(viewSrc, "reveal") {
		t.Error("expected view.go to distinguish reveal phase before exposing Item B value")
	}
	if !strings.Contains(combined, "higher") || !strings.Contains(combined, "lower") {
		t.Error("expected Higher/Lower plugin to handle higher and lower picks")
	}
	if !strings.Contains(combined, ">=") || !strings.Contains(combined, "<=") {
		t.Error("expected Higher/Lower plugin to treat exact numeric ties as correct (>= / <=)")
	}
}

func TestHigherLower_ShowdownAndElimination(t *testing.T) {
	_, combined := parseAllHigherLowerFiles(t)

	for _, want := range []string{"showdown", "elimination", "100", "50", "10"} {
		if !strings.Contains(combined, want) {
			t.Errorf("expected Higher/Lower plugin to implement %s logic", want)
		}
	}
	if !strings.Contains(combined, "round_ms") {
		t.Error("expected Higher/Lower plugin to enforce configurable round_ms timeout")
	}
	if !strings.Contains(combined, "next_round") {
		t.Error("expected Higher/Lower plugin to support solo next_round action during reveal")
	}
	if !strings.Contains(combined, "HasWinCondition") {
		t.Error("expected Higher/Lower plugin to set MatchResult.HasWinCondition")
	}
}

func TestHigherLower_SnapshotDeterminism(t *testing.T) {
	files, combined := parseAllHigherLowerFiles(t)

	hasPCG := false
	for name, f := range files {
		if hasImport(f, "math/rand/v2") {
			hasPCG = true
		}
		if hasImport(f, "crypto/rand") {
			t.Errorf("internal/games/higherlower/%s must not import crypto/rand; derive randomness solely from ctx.Seed", name)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && sel.Sel.Name == "Now" {
				t.Errorf("internal/games/higherlower/%s must not call time.Now(); use passed now parameter", name)
			}
			return true
		})
	}
	if !hasPCG {
		t.Error("expected Higher/Lower plugin to use math/rand/v2 for deterministic PCG seeded from ctx.Seed")
	}

	if !hasImport(files["state.go"], "encoding/json") && !hasImport(files["plugin.go"], "encoding/json") {
		t.Error("expected MarshalState/UnmarshalState to serialize match state with encoding/json")
	}
	if !strings.Contains(strings.ToLower(combined), "forfeit") {
		t.Error("expected Higher/Lower state to track per-player forfeited flag")
	}

	var hasUint64 bool
	ast.Inspect(files["state.go"], func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		if ok && ident.Name == "uint64" {
			hasUint64 = true
		}
		return true
	})
	if !hasUint64 {
		t.Error("expected state.go to persist math/rand/v2 PCG uint64 state fields")
	}
}
