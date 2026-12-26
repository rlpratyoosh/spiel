package krillion_test

import (
	"go/ast"
	"strings"
	"testing"
)

var krillionRequiredFiles = []string{
	"config.go",
	"normalize.go",
	"matcher.go",
	"plugin.go",
	"state.go",
	"view.go",
}

var krillionPluginMethods = []string{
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
	"spiel/internal/games/wordbomb",
	"spiel/internal/games/higherlower",
}

func parseAllKrillionFiles(t *testing.T) (map[string]*ast.File, string) {
	t.Helper()
	files := make(map[string]*ast.File, len(krillionRequiredFiles))
	var combined strings.Builder
	for _, name := range krillionRequiredFiles {
		f, src := parseKrillionFile(t, name)
		files[name] = f
		combined.WriteString(src)
		combined.WriteByte('\n')
		for _, bad := range forbiddenCoreImports {
			if hasImport(f, bad) {
				t.Fatalf("internal/games/krillion/%s must not import %s", name, bad)
			}
		}
	}
	return files, combined.String()
}

func findFuncInFiles(files map[string]*ast.File, receiverType, name string) *ast.FuncDecl {
	for _, f := range files {
		if fn := findFunc(f, receiverType, name); fn != nil {
			return fn
		}
	}
	return nil
}

func jsonTagName(field *ast.Field) string {
	if field.Tag == nil {
		return ""
	}
	raw := strings.Trim(field.Tag.Value, "`")
	idx := strings.Index(raw, `json:"`)
	if idx < 0 {
		return ""
	}
	rest := raw[idx+len(`json:"`):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return ""
	}
	return strings.Split(rest[:end], ",")[0]
}

func TestKrillion_ZeroAnswerDisclosure(t *testing.T) {
	files, _ := parseAllKrillionFiles(t)
	viewFile := files["view.go"]

	forbiddenTags := map[string]bool{
		"canonical_id": true,
		"canonical":    true,
		"aliases":      true,
		"answer_pool":  true,
		"answers":      true,
		"entries":      true,
		"valid_answer": true,
	}

	ast.Inspect(viewFile, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok {
			return true
		}
		for _, field := range st.Fields.List {
			tag := strings.ToLower(jsonTagName(field))
			if forbiddenTags[tag] {
				t.Errorf("view.go must NEVER expose forbidden JSON field %q", tag)
			}
		}
		return true
	})

	if findFuncInFiles(files, "", "New") == nil {
		t.Fatal("expected internal/games/krillion to declare New(ds *dataset.KrillionData) *Plugin")
	}
	for _, method := range krillionPluginMethods {
		if findFuncInFiles(files, "Plugin", method) == nil {
			t.Errorf("expected (*Plugin).%s to be implemented", method)
		}
	}
}

func TestKrillion_PreviewAndAntiProbing(t *testing.T) {
	_, combined := parseAllKrillionFiles(t)

	for _, token := range []string{"invalid_answer", "rate_limited", "TargetUserID", "120", "750", "8"} {
		if !strings.Contains(combined, token) {
			t.Errorf("expected Krillion plugin to enforce anti-probing/preview contract referencing %q", token)
		}
	}
}

func TestKrillion_CollisionPenaltyAndDailyConfig(t *testing.T) {
	_, combined := parseAllKrillionFiles(t)

	if !strings.Contains(combined, "ModeDaily") {
		t.Error("expected Krillion plugin to ignore client config in ModeDaily")
	}
	if !strings.Contains(strings.ToLower(combined), "collision") {
		t.Error("expected Krillion plugin to track and apply collision penalty")
	}
	if !strings.Contains(combined, "/ 2") && !strings.Contains(combined, "/2") {
		t.Error("expected Krillion plugin to halve colliding points using integer floor division")
	}
	if !strings.Contains(combined, "350") {
		t.Error("expected Krillion solo/daily win threshold to check score >= 350")
	}
	if !strings.Contains(combined, "HasWinCondition") {
		t.Error("expected Krillion plugin to set MatchResult.HasWinCondition")
	}
}

func TestKrillion_SnapshotAndEarlyAdvance(t *testing.T) {
	files, combined := parseAllKrillionFiles(t)

	for _, action := range []string{"submit_answer", "next_round"} {
		if !strings.Contains(combined, action) {
			t.Errorf("expected Krillion plugin to handle action %q", action)
		}
	}
	if !hasImport(files["state.go"], "encoding/json") && !hasImport(files["plugin.go"], "encoding/json") {
		t.Error("expected MarshalState/UnmarshalState to serialize match state with encoding/json")
	}
	if !strings.Contains(strings.ToLower(combined), "forfeit") {
		t.Error("expected Krillion state to track per-player forfeited flag")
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

	for name, f := range files {
		if hasImport(f, "crypto/rand") {
			t.Errorf("internal/games/krillion/%s must not import crypto/rand; derive randomness solely from ctx.Seed", name)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && sel.Sel.Name == "Now" {
				t.Errorf("internal/games/krillion/%s must not call time.Now(); use passed now parameter", name)
			}
			return true
		})
	}
}
