package wordbomb_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wordbombDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	dir := filepath.Clean(filepath.Join(wd, "..", "..", "..", "..", "internal", "games", "wordbomb"))
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("missing internal/games/wordbomb directory: %v", err)
	}
	return dir
}

func parseWordBombFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	path := filepath.Join(wordbombDir(t), filename)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/games/wordbomb/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse internal/games/wordbomb/%s: %v", filename, err)
	}
	return f, string(src)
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

func hasImport(f *ast.File, path string) bool {
	want := `"` + path + `"`
	for _, imp := range f.Imports {
		if imp.Path.Value == want {
			return true
		}
	}
	return false
}

func hasIntLit(f *ast.File, want string) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if found {
			return false
		}
		lit, ok := n.(*ast.BasicLit)
		if ok && lit.Kind == token.INT && lit.Value == want {
			found = true
			return false
		}
		return true
	})
	return found
}

func TestFragmentIndex_PickFragmentFallback(t *testing.T) {
	f, src := parseWordBombFile(t, "index.go")

	if hasImport(f, "crypto/rand") || hasImport(f, "time") {
		t.Fatal("index.go must be deterministic without crypto/rand or time imports")
	}

	var hasFragmentIndex bool
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if ok && ts.Name.Name == "FragmentIndex" {
				hasFragmentIndex = true
			}
		}
	}
	if !hasFragmentIndex {
		t.Fatal("expected internal/games/wordbomb/index.go to declare type FragmentIndex")
	}

	buildFn := findFunc(f, "", "BuildFragmentIndex")
	if buildFn == nil {
		t.Fatal("expected internal/games/wordbomb/index.go to declare BuildFragmentIndex(ds *dataset.WordBombData) *FragmentIndex")
	}
	if buildFn.Type.Params == nil || buildFn.Type.Params.NumFields() != 1 {
		t.Fatal("BuildFragmentIndex must take 1 parameter (*dataset.WordBombData)")
	}
	if buildFn.Type.Results == nil || buildFn.Type.Results.NumFields() != 1 {
		t.Fatal("BuildFragmentIndex must return 1 value (*FragmentIndex)")
	}

	pickFn := findFunc(f, "FragmentIndex", "PickFragment")
	if pickFn == nil {
		t.Fatal("expected (*FragmentIndex).PickFragment to be declared in index.go")
	}
	if pickFn.Type.Params == nil || pickFn.Type.Params.NumFields() != 3 {
		t.Fatal("PickFragment must take 3 parameters (rng, used, minCandidates)")
	}
	if pickFn.Type.Results == nil || pickFn.Type.Results.NumFields() != 2 {
		t.Fatal("PickFragment must return (string, bool)")
	}

	if !hasIntLit(f, "5") || !hasIntLit(f, "1") {
		t.Error("expected PickFragment fallback thresholds to include 5 and 1")
	}
	if !strings.Contains(src, "minCandidates") {
		t.Error("expected index.go to accept and apply minCandidates before falling back to 5 and 1")
	}
	if !strings.Contains(src, `""`) || !strings.Contains(src, "false") {
		t.Error("expected PickFragment to return (\"\", false) when dictionary is exhausted")
	}
}
