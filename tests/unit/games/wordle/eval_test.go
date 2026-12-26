package wordle_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wordleDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	dir := filepath.Clean(filepath.Join(wd, "..", "..", "..", "..", "internal", "games", "wordle"))
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("missing internal/games/wordle directory: %v", err)
	}
	return dir
}

func parseWordleFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	path := filepath.Join(wordleDir(t), filename)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/games/wordle/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse internal/games/wordle/%s: %v", filename, err)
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

func hasStringLit(f *ast.File, want string) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if found {
			return false
		}
		lit, ok := n.(*ast.BasicLit)
		if ok && lit.Kind == token.STRING && strings.Trim(lit.Value, `"`) == want {
			found = true
			return false
		}
		return true
	})
	return found
}

func TestEvaluateGuess_DuplicateLetters(t *testing.T) {
	f, _ := parseWordleFile(t, "eval.go")

	if hasImport(f, "math/rand") || hasImport(f, "math/rand/v2") || hasImport(f, "crypto/rand") || hasImport(f, "time") {
		t.Fatal("eval.go must be pure and deterministic without rand or time imports")
	}

	var hasTileState bool
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if ok && ts.Name.Name == "TileState" {
				hasTileState = true
			}
		}
	}
	if !hasTileState {
		t.Fatal("expected internal/games/wordle/eval.go to declare type TileState")
	}

	for _, want := range []string{"absent", "present", "correct"} {
		if !hasStringLit(f, want) {
			t.Errorf("expected TileState constant value %q in eval.go", want)
		}
	}

	fn := findFunc(f, "", "EvaluateGuess")
	if fn == nil {
		t.Fatal("expected internal/games/wordle/eval.go to declare EvaluateGuess(target, guess string) [5]TileState")
	}
	if fn.Type.Params == nil || fn.Type.Params.NumFields() != 2 {
		t.Fatal("EvaluateGuess must take 2 string parameters (target, guess)")
	}
	if fn.Type.Results == nil || fn.Type.Results.NumFields() != 1 {
		t.Fatal("EvaluateGuess must return 1 value ([5]TileState)")
	}
	arr, ok := fn.Type.Results.List[0].Type.(*ast.ArrayType)
	if !ok {
		t.Fatal("EvaluateGuess must return fixed-size array [5]TileState")
	}
	lit, ok := arr.Len.(*ast.BasicLit)
	if !ok || lit.Value != "5" {
		t.Fatal("EvaluateGuess return array length must be 5")
	}
	if ident, ok := arr.Elt.(*ast.Ident); !ok || ident.Name != "TileState" {
		t.Fatal("EvaluateGuess return element type must be TileState")
	}

	if fn.Body == nil {
		t.Fatal("EvaluateGuess must have a function body")
	}
	loopCount := 0
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if _, ok := n.(*ast.ForStmt); ok {
			loopCount++
		}
		if _, ok := n.(*ast.RangeStmt); ok {
			loopCount++
		}
		return true
	})
	if loopCount < 2 {
		t.Fatalf("expected two-pass evaluation (at least 2 loops) in EvaluateGuess, found %d", loopCount)
	}
}
