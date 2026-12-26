package room_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"spiel/internal/room"
)

func parseRoomFile(t *testing.T, filename string) (*ast.File, string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	path := filepath.Clean(filepath.Join(wd, "..", "..", "..", "internal", "room", filename))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing required file internal/room/%s: %v", filename, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parse internal/room/%s: %v", filename, err)
	}
	return f, string(src)
}

func hasImport(f *ast.File, path string) bool {
	for _, imp := range f.Imports {
		val, err := strconv.Unquote(imp.Path.Value)
		if err == nil && val == path {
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
		if receiverType == "" && fn.Recv == nil {
			return fn
		}
		if receiverType != "" && fn.Recv != nil && len(fn.Recv.List) > 0 {
			expr := fn.Recv.List[0].Type
			if star, ok := expr.(*ast.StarExpr); ok {
				expr = star.X
			}
			if ident, ok := expr.(*ast.Ident); ok && ident.Name == receiverType {
				return fn
			}
		}
	}
	return nil
}

func TestGenerateCode_FormatAndAlphabet(t *testing.T) {
	if room.CodeLength != 4 {
		t.Fatalf("CodeLength = %d, want 4", room.CodeLength)
	}
	if len(room.CodeAlphabet) != 31 {
		t.Fatalf("len(CodeAlphabet) = %d, want 31", len(room.CodeAlphabet))
	}
	seen := make(map[rune]bool, len(room.CodeAlphabet))
	for _, ch := range room.CodeAlphabet {
		if strings.ContainsRune("0O1IL", ch) {
			t.Errorf("CodeAlphabet must not contain ambiguous char %q", ch)
		}
		if seen[ch] {
			t.Errorf("CodeAlphabet contains duplicate char %q", ch)
		}
		seen[ch] = true
	}

	f, src := parseRoomFile(t, "code.go")
	if !hasImport(f, "crypto/rand") {
		t.Error("expected internal/room/code.go to import crypto/rand")
	}
	if hasImport(f, "math/rand") || hasImport(f, "math/rand/v2") {
		t.Error("internal/room/code.go must use crypto/rand, not math/rand")
	}
	fn := findFunc(f, "", "GenerateCode")
	if fn == nil {
		t.Fatal("expected internal/room/code.go to declare GenerateCode() (string, error)")
	}
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 0 {
		t.Error("expected GenerateCode to take no parameters")
	}
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 2 {
		t.Error("expected GenerateCode to return (string, error)")
	}
	if !strings.Contains(src, "CodeAlphabet") || !strings.Contains(src, "CodeLength") {
		t.Error("expected GenerateCode to use CodeAlphabet and CodeLength")
	}
}
