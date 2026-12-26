package krillion_test

import (
	"go/ast"
	"strings"
	"testing"
)

func findStruct(f *ast.File, name string) *ast.StructType {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != name {
				continue
			}
			if st, ok := ts.Type.(*ast.StructType); ok {
				return st
			}
		}
	}
	return nil
}

func structHasField(st *ast.StructType, name string) bool {
	for _, field := range st.Fields.List {
		for _, ident := range field.Names {
			if ident.Name == name {
				return true
			}
		}
	}
	return false
}

func TestMatchAnswer_FuzzyThresholdsOnCandidate(t *testing.T) {
	f, src := parseKrillionFile(t, "matcher.go")

	cand := findStruct(f, "MatchCandidate")
	if cand == nil {
		t.Fatal("expected internal/games/krillion/matcher.go to declare struct MatchCandidate")
	}
	for _, field := range []string{"CanonicalID", "Tier", "Points", "Distance"} {
		if !structHasField(cand, field) {
			t.Errorf("expected MatchCandidate to have field %s", field)
		}
	}

	matchFn := findFunc(f, "", "MatchAnswer")
	if matchFn == nil {
		t.Fatal("expected internal/games/krillion/matcher.go to declare MatchAnswer(prompt dataset.KrillionPrompt, rawInput string) (MatchCandidate, bool)")
	}
	if matchFn.Type.Params == nil || matchFn.Type.Params.NumFields() != 2 {
		t.Fatal("MatchAnswer must take 2 parameters (prompt, rawInput)")
	}
	if matchFn.Type.Results == nil || matchFn.Type.Results.NumFields() != 2 {
		t.Fatal("MatchAnswer must return 2 values (MatchCandidate, bool)")
	}

	levFn := findFunc(f, "", "Levenshtein")
	if levFn == nil {
		t.Fatal("expected internal/games/krillion/matcher.go to declare Levenshtein(a, b []rune) int")
	}
	if levFn.Type.Params == nil || levFn.Type.Params.NumFields() != 2 {
		t.Fatal("Levenshtein must take 2 rune slice parameters")
	}
	if levFn.Type.Results == nil || levFn.Type.Results.NumFields() != 1 {
		t.Fatal("Levenshtein must return 1 int value")
	}

	if !strings.Contains(src, "Normalize(") {
		t.Error("expected matcher.go to call Normalize on candidate and input strings")
	}
	if !strings.Contains(src, "6") || !strings.Contains(src, "11") {
		t.Error("expected matcher.go to enforce candidate rune-length thresholds (<6 exact, 6..10 dist <=1, >=11 dist <=2)")
	}
}

func TestMatchAnswer_ProtectedNicheTiers(t *testing.T) {
	_, src := parseKrillionFile(t, "matcher.go")
	lower := strings.ToLower(src)

	if !strings.Contains(lower, "deep_cut") && !strings.Contains(lower, "deepcut") {
		t.Error("expected matcher.go to explicitly protect deep_cut tier from fuzzy matching")
	}
	if !strings.Contains(lower, "krillion") {
		t.Error("expected matcher.go to explicitly protect krillion tier from fuzzy matching")
	}
}

func TestMatchAnswer_DeterministicTieBreak(t *testing.T) {
	_, src := parseKrillionFile(t, "matcher.go")

	for _, field := range []string{"Distance", "Points", "CanonicalID"} {
		if !strings.Contains(src, field) {
			t.Errorf("expected matcher.go tie-breaker to compare %s", field)
		}
	}
}
