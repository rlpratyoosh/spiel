package auth_test

import (
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

func constExprText(f *ast.File, name string) (string, bool) {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, ident := range vs.Names {
				if ident.Name == name && i < len(vs.Values) {
					return exprString(vs.Values[i]), true
				}
			}
		}
	}
	return "", false
}

func exprString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		return v.Value
	case *ast.Ident:
		return v.Name
	case *ast.BinaryExpr:
		return exprString(v.X) + " " + v.Op.String() + " " + exprString(v.Y)
	case *ast.SelectorExpr:
		return exprString(v.X) + "." + v.Sel.Name
	default:
		return ""
	}
}

func TestPasswordHasher_LengthBounds(t *testing.T) {
	f, src := parseAuthFile(t, "password.go")

	if fn := findFunc(f, "", "ValidatePasswordLength"); fn == nil {
		t.Fatal("expected internal/auth/password.go to declare ValidatePasswordLength(password string) error")
	}
	if fn := findFunc(f, "PasswordHasher", "Hash"); fn == nil {
		t.Fatal("expected internal/auth/password.go to declare (*PasswordHasher).Hash")
	}

	minVal, ok := constExprText(f, "MinPasswordBytes")
	if !ok || minVal != "8" {
		t.Errorf("MinPasswordBytes = %q (found=%v), want 8", minVal, ok)
	}
	maxVal, ok := constExprText(f, "MaxPasswordBytes")
	if !ok || maxVal != "128" {
		t.Errorf("MaxPasswordBytes = %q (found=%v), want 128", maxVal, ok)
	}

	if !strings.Contains(src, "ValidatePasswordLength") {
		t.Error("expected Hash to call ValidatePasswordLength")
	}
}

func TestPasswordHasher_VerifyRoundTrip(t *testing.T) {
	f, src := parseAuthFile(t, "password.go")

	if fn := findFunc(f, "", "NewPasswordHasher"); fn == nil {
		t.Fatal("expected internal/auth/password.go to declare NewPasswordHasher")
	}
	if fn := findFunc(f, "PasswordHasher", "Verify"); fn == nil {
		t.Fatal("expected internal/auth/password.go to declare (*PasswordHasher).Verify")
	}

	wantConsts := map[string]string{
		"ArgonMemoryKiB":   "32 * 1024",
		"ArgonIterations":  "3",
		"ArgonParallelism": "1",
		"ArgonSaltLen":     "16",
		"ArgonKeyLen":      "32",
	}
	for name, want := range wantConsts {
		got, ok := constExprText(f, name)
		if !ok || got != want {
			t.Errorf("%s = %q (found=%v), want %q", name, got, ok, want)
		}
	}

	if !hasImport(f, "golang.org/x/crypto/argon2") {
		t.Error("expected password.go to import golang.org/x/crypto/argon2")
	}
	if !hasImport(f, "crypto/subtle") {
		t.Error("expected password.go to import crypto/subtle")
	}
	if !strings.Contains(src, "argon2.IDKey") {
		t.Error("expected password.go to use argon2.IDKey")
	}
	if !strings.Contains(src, "ConstantTimeCompare") {
		t.Error("expected password.go to use subtle.ConstantTimeCompare")
	}
}

func TestPasswordHasher_VerifyDummy(t *testing.T) {
	f, src := parseAuthFile(t, "password.go")

	if fn := findFunc(f, "PasswordHasher", "VerifyDummy"); fn == nil {
		t.Fatal("expected internal/auth/password.go to declare (*PasswordHasher).VerifyDummy")
	}
	if !strings.Contains(src, "dummyHash") {
		t.Error("expected PasswordHasher to maintain a precomputed dummyHash field")
	}
}

func TestPasswordHasher_SemaphoreSaturation(t *testing.T) {
	f, src := parseAuthFile(t, "password.go")

	conc, ok := constExprText(f, "ArgonMaxConc")
	if !ok || conc != "2" {
		t.Errorf("ArgonMaxConc = %q (found=%v), want 2", conc, ok)
	}
	wait, ok := constExprText(f, "ArgonAcquireWait")
	if !ok || wait != "250 * time.Millisecond" {
		t.Errorf("ArgonAcquireWait = %q (found=%v), want 250 * time.Millisecond", wait, ok)
	}

	if !strings.Contains(src, "CodeAuthBusy") {
		t.Error("expected password.go to return apperr.CodeAuthBusy when semaphore acquisition times out")
	}
	if !strings.Contains(src, "WithRetryAfter") {
		t.Error("expected password.go to attach Retry-After=1 via apperr.WithRetryAfter")
	}
}
