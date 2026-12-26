package wordbomb_test

import (
	"go/ast"
	"strings"
	"testing"
)

var wordbombRequiredFiles = []string{
	"config.go",
	"index.go",
	"plugin.go",
	"state.go",
	"view.go",
}

var wordbombPluginMethods = []string{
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
	"spiel/internal/games/krillion",
	"spiel/internal/games/higherlower",
}

func parseAllWordBombFiles(t *testing.T) (map[string]*ast.File, string) {
	t.Helper()
	files := make(map[string]*ast.File, len(wordbombRequiredFiles))
	var combined strings.Builder
	for _, name := range wordbombRequiredFiles {
		f, src := parseWordBombFile(t, name)
		files[name] = f
		combined.WriteString(src)
		combined.WriteByte('\n')
		for _, bad := range forbiddenCoreImports {
			if hasImport(f, bad) {
				t.Fatalf("internal/games/wordbomb/%s must not import %s", name, bad)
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

func TestWordBomb_FuseDecayAndBurnedWords(t *testing.T) {
	files, combined := parseAllWordBombFiles(t)

	if findFuncInFiles(files, "", "New") == nil {
		t.Fatal("expected internal/games/wordbomb to declare New(ds *dataset.WordBombData) *Plugin")
	}
	for _, method := range wordbombPluginMethods {
		if findFuncInFiles(files, "Plugin", method) == nil {
			t.Errorf("expected (*Plugin).%s to be implemented", method)
		}
	}

	for _, want := range []string{"3500", "250"} {
		if !strings.Contains(combined, want) {
			t.Errorf("expected Word Bomb fuse decay formula max(3500, initial_fuse_ms - turn_index * 250) to reference %s", want)
		}
	}
	if !strings.Contains(combined, "WordSet") {
		t.Error("expected Word Bomb plugin to validate submitted words against dataset.WordBombData.WordSet")
	}
	if !strings.Contains(combined, "submit_word") {
		t.Error("expected Word Bomb plugin to handle submit_word action")
	}
	if !strings.Contains(strings.ToLower(combined), "used") {
		t.Error("expected Word Bomb plugin to track used/burned words across turns and eliminated players")
	}
}

func TestWordBomb_TypingSkipCheckpoint(t *testing.T) {
	_, combined := parseAllWordBombFiles(t)

	if !strings.Contains(combined, "typing") {
		t.Error("expected Word Bomb plugin to handle typing action")
	}
	if !strings.Contains(combined, "typing_update") {
		t.Error("expected Word Bomb plugin to emit typing_update event")
	}
	if !strings.Contains(combined, "SkipCheckpoint") {
		t.Error("expected typing action to return Transition with SkipCheckpoint: true")
	}
	if !strings.Contains(combined, "64") {
		t.Error("expected typing draft to be capped at 64 ASCII characters")
	}
}

func TestWordBomb_BonusChecklistAndExhaustion(t *testing.T) {
	_, combined := parseAllWordBombFiles(t)

	for _, want := range []string{"21", "26"} {
		if !strings.Contains(combined, want) {
			t.Errorf("expected Word Bomb bonus checklist to support %s-letter alphabet mode", want)
		}
	}
	if !strings.Contains(strings.ToLower(combined), "lives") {
		t.Error("expected Word Bomb plugin to track player lives capped at 3")
	}
	if !strings.Contains(strings.ToLower(combined), "checklist") && !strings.Contains(strings.ToLower(combined), "letters") {
		t.Error("expected Word Bomb plugin to track per-player bonus letter checklist")
	}
	if !strings.Contains(combined, "PickFragment") {
		t.Error("expected Word Bomb plugin to draw fragments via FragmentIndex.PickFragment")
	}
}

func TestWordBomb_SoloExtraStatsAndSnapshot(t *testing.T) {
	files, combined := parseAllWordBombFiles(t)

	hasPCG := false
	for name, f := range files {
		if hasImport(f, "math/rand/v2") {
			hasPCG = true
		}
		if hasImport(f, "crypto/rand") {
			t.Errorf("internal/games/wordbomb/%s must not import crypto/rand; derive randomness solely from ctx.Seed", name)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && sel.Sel.Name == "Now" {
				t.Errorf("internal/games/wordbomb/%s must not call time.Now(); use passed now parameter", name)
			}
			return true
		})
	}
	if !hasPCG {
		t.Error("expected Word Bomb plugin to use math/rand/v2 for deterministic PCG seeded from ctx.Seed")
	}

	if !strings.Contains(combined, "HasWinCondition") {
		t.Error("expected Word Bomb plugin to set MatchResult.HasWinCondition")
	}
	if !strings.Contains(combined, "best_word_streak") {
		t.Error("expected Word Bomb MergeExtraStats to maintain extra.best_word_streak")
	}
	if !hasImport(files["state.go"], "encoding/json") && !hasImport(files["plugin.go"], "encoding/json") {
		t.Error("expected MarshalState/UnmarshalState to serialize match state with encoding/json")
	}
	if !strings.Contains(strings.ToLower(combined), "forfeit") {
		t.Error("expected Word Bomb state to track per-player forfeited flag")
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
}
