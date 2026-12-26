package krillion_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func krillionDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	dir := filepath.Clean(filepath.Join(wd, "..", "..", "..", "..", "internal", "games", "krillion"))
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("missing internal/games/krillion directory: %v", err)
	}
	return dir
}

func parseKrillionFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	path := filepath.Join(krillionDir(t), filename)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/games/krillion/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse internal/games/krillion/%s: %v", filename, err)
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

func TestNormalize_UnicodeAndArticles(t *testing.T) {
	f, src := parseKrillionFile(t, "normalize.go")

	if hasImport(f, "math/rand") || hasImport(f, "math/rand/v2") || hasImport(f, "crypto/rand") || hasImport(f, "time") {
		t.Fatal("normalize.go must be pure and deterministic without rand or time imports")
	}

	fn := findFunc(f, "", "Normalize")
	if fn == nil {
		t.Fatal("expected internal/games/krillion/normalize.go to declare Normalize(input string) string")
	}
	if fn.Type.Params == nil || fn.Type.Params.NumFields() != 1 {
		t.Fatal("Normalize must take 1 string parameter")
	}
	if fn.Type.Results == nil || fn.Type.Results.NumFields() != 1 {
		t.Fatal("Normalize must return 1 string value")
	}

	if !hasImport(f, "golang.org/x/text/unicode/norm") {
		t.Error("expected normalize.go to import golang.org/x/text/unicode/norm for NFKC and NFD normalization")
	}
	if !strings.Contains(src, "NFKC") || !strings.Contains(src, "NFD") {
		t.Error("expected normalize.go to apply both NFKC and NFD normalization")
	}
	if !hasImport(f, "unicode") {
		t.Error("expected normalize.go to import unicode package")
	}
	if !strings.Contains(src, "unicode.Mn") {
		t.Error("expected normalize.go to strip unicode.Mn combining marks")
	}
	if !strings.Contains(src, "IsLetter") || !strings.Contains(src, "IsDigit") {
		t.Error("expected normalize.go to classify alphanumeric characters using unicode.IsLetter and unicode.IsDigit")
	}
	for _, article := range []string{`"the "`, `"a "`, `"an "`} {
		if !strings.Contains(src, article) {
			t.Errorf("expected normalize.go to handle leading article stripping for %s", article)
		}
	}
}
