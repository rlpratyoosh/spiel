package ws_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"spiel/internal/ws"
)

func wsRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func TestValidateOrigin(t *testing.T) {
	if ws.MaxFrameBytes != 16*1024 {
		t.Fatalf("MaxFrameBytes = %d, want %d", ws.MaxFrameBytes, 16*1024)
	}
	if ws.MaxMsgsPerSecond != 20 {
		t.Fatalf("MaxMsgsPerSecond = %d, want 20", ws.MaxMsgsPerSecond)
	}
	if ws.KeepaliveInterval != 25*time.Second {
		t.Fatalf("KeepaliveInterval = %v, want 25s", ws.KeepaliveInterval)
	}
	if ws.MaxTabsPerUserScope != 3 {
		t.Fatalf("MaxTabsPerUserScope = %d, want 3", ws.MaxTabsPerUserScope)
	}
	if ws.CloseSessionRevoked != 4001 {
		t.Fatalf("CloseSessionRevoked = %d, want 4001", ws.CloseSessionRevoked)
	}
	if ws.CloseKicked != 4003 {
		t.Fatalf("CloseKicked = %d, want 4003", ws.CloseKicked)
	}

	path := filepath.Join(wsRepoRoot(t), "internal", "ws", "origin.go")
	srcBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing internal/ws/origin.go: %v", err)
	}
	src := string(srcBytes)

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, srcBytes, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	var foundFunc bool
	ast.Inspect(f, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "ValidateOrigin" {
			return true
		}
		foundFunc = true
		if fn.Type.Params == nil || len(fn.Type.Params.List) != 2 {
			t.Errorf("ValidateOrigin must accept (originHeader string, baseURL *url.URL)")
		}
		if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
			t.Errorf("ValidateOrigin must return a single error")
		}
		return false
	})
	if !foundFunc {
		t.Fatalf("internal/ws/origin.go must declare ValidateOrigin")
	}

	requiredSnippets := []string{
		"null",
		"CodeInvalidOrigin",
		"EffectivePort",
		"EqualFold",
	}
	for _, snippet := range requiredSnippets {
		if !strings.Contains(src, snippet) {
			t.Errorf("internal/ws/origin.go missing required check referencing %q", snippet)
		}
	}
}
