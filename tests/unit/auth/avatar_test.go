package auth_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var hexColorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func authDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	dir := filepath.Clean(filepath.Join(wd, "..", "..", "..", "internal", "auth"))
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("stat internal/auth: %v", err)
	}
	return dir
}

func parseAuthFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	path := filepath.Join(authDir(t), filename)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/auth/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse internal/auth/%s: %v", filename, err)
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

func TestAvatarColorForUsername_Deterministic(t *testing.T) {
	f, src := parseAuthFile(t, "avatar.go")

	fn := findFunc(f, "", "AvatarColorForUsername")
	if fn == nil {
		t.Fatal("expected internal/auth/avatar.go to declare AvatarColorForUsername(username string) string")
	}
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		t.Fatal("AvatarColorForUsername must take exactly 1 parameter")
	}
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		t.Fatal("AvatarColorForUsername must return 1 string value")
	}

	if hasImport(f, "math/rand") || hasImport(f, "math/rand/v2") || hasImport(f, "crypto/rand") || hasImport(f, "time") {
		t.Fatal("AvatarColorForUsername must be deterministic and must not import rand or time packages")
	}

	var paletteCount int
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		val := strings.Trim(lit.Value, `"`)
		if hexColorRE.MatchString(val) {
			paletteCount++
		}
		return true
	})
	if paletteCount < 4 {
		t.Fatalf("expected at least 4 accessible hex palette entries in avatar.go, found %d", paletteCount)
	}

	if !strings.Contains(src, "sha256") && !strings.Contains(src, "fnv") {
		t.Errorf("expected deterministic hash (sha256 or fnv) in avatar.go")
	}
}
