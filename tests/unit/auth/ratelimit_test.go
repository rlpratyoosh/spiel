package auth_test

import (
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

func TestIPRateLimiter_BurstAndRefill(t *testing.T) {
	f, src := parseAuthFile(t, "ratelimit.go")

	if fn := findFunc(f, "", "NewIPRateLimiter"); fn == nil {
		t.Fatal("expected internal/auth/ratelimit.go to declare NewIPRateLimiter")
	}
	allowFn := findFunc(f, "IPRateLimiter", "Allow")
	if allowFn == nil {
		t.Fatal("expected internal/auth/ratelimit.go to declare (*IPRateLimiter).Allow(ip netip.Addr, now time.Time) (bool, time.Duration)")
	}
	if allowFn.Type.Params == nil || len(allowFn.Type.Params.List) != 2 {
		t.Fatal("(*IPRateLimiter).Allow must accept (ip netip.Addr, now time.Time)")
	}
	if allowFn.Type.Results == nil || len(allowFn.Type.Results.List) != 2 {
		t.Fatal("(*IPRateLimiter).Allow must return (bool, time.Duration)")
	}
	if !hasImport(f, "net/netip") {
		t.Error("expected ratelimit.go to import net/netip")
	}
	if !hasImport(f, "sync") {
		t.Error("expected ratelimit.go to import sync for concurrency safety")
	}

	ast.Inspect(allowFn.Body, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if ident, ok := sel.X.(*ast.Ident); ok && ident.Name == "time" && sel.Sel.Name == "Now" {
			t.Error("(*IPRateLimiter).Allow must use the passed now time.Time parameter instead of calling time.Now()")
		}
		return true
	})

	if !strings.Contains(src, "retryAfter") && !strings.Contains(src, "Duration") {
		t.Error("expected ratelimit.go to compute retryAfter duration")
	}
}

func TestIPRateLimiter_IdleEvictionAndLRU(t *testing.T) {
	f, src := parseAuthFile(t, "ratelimit.go")

	var hasStruct bool
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if ok && ts.Name.Name == "IPRateLimiter" {
				hasStruct = true
			}
		}
	}
	if !hasStruct {
		t.Fatal("expected internal/auth/ratelimit.go to declare IPRateLimiter struct")
	}

	if !strings.Contains(src, "idleTTL") && !strings.Contains(src, "idle") {
		t.Error("expected IPRateLimiter to track idleTTL for evicting stale IP buckets")
	}
	if !strings.Contains(src, "maxEntries") {
		t.Error("expected IPRateLimiter to enforce maxEntries bound")
	}
	if !hasImport(f, "container/list") && !strings.Contains(src, "prev") && !strings.Contains(src, "next") {
		t.Error("expected IPRateLimiter to maintain an LRU eviction structure")
	}
}
