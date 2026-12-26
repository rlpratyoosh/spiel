package wordle_test

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var wordleRequiredFiles = []string{
	"config.go",
	"eval.go",
	"plugin.go",
	"state.go",
	"view.go",
}

var wordlePluginMethods = []string{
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
	"spiel/internal/games/krillion",
	"spiel/internal/games/wordbomb",
	"spiel/internal/games/higherlower",
}

func parseAllWordleFiles(t *testing.T) (map[string]*ast.File, string) {
	t.Helper()
	files := make(map[string]*ast.File, len(wordleRequiredFiles))
	var combined strings.Builder
	for _, name := range wordleRequiredFiles {
		f, src := parseWordleFile(t, name)
		files[name] = f
		combined.WriteString(src)
		combined.WriteByte('\n')
		for _, bad := range forbiddenCoreImports {
			if hasImport(f, bad) {
				t.Fatalf("internal/games/wordle/%s must not import %s", name, bad)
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
	parts := strings.Split(rest[:end], ",")
	return parts[0]
}

func TestWordle_InvalidGuessNoConsume(t *testing.T) {
	files, combined := parseAllWordleFiles(t)

	if findFuncInFiles(files, "", "New") == nil {
		t.Fatal("expected internal/games/wordle to declare New(ds *dataset.WordleData) *Plugin")
	}
	for _, method := range wordlePluginMethods {
		if findFuncInFiles(files, "Plugin", method) == nil {
			t.Errorf("expected (*Plugin).%s to be implemented", method)
		}
	}

	if !strings.Contains(combined, "invalid_word") {
		t.Error("expected Wordle plugin to emit invalid_word event on invalid guesses")
	}
	if !strings.Contains(combined, "TargetUserID") {
		t.Error("expected invalid_word event to set TargetUserID for private delivery")
	}
	if !strings.Contains(combined, "ValidGuesses") {
		t.Error("expected Wordle plugin to validate guesses against dataset.WordleData.ValidGuesses")
	}
}

func TestWordle_RevealBoundaryAndOpponentBoards(t *testing.T) {
	files, _ := parseAllWordleFiles(t)
	viewFile := files["view.go"]

	viewSrc, err := os.ReadFile(filepath.Join(wordleDir(t), "view.go"))
	if err != nil {
		t.Fatalf("read view.go: %v", err)
	}
	src := string(viewSrc)

	if !strings.Contains(src, "uuid.Nil") {
		t.Error("expected view.go to handle spectator/forfeited viewerID == uuid.Nil")
	}
	if !strings.Contains(src, "target_word") {
		t.Error("expected view.go to define target_word field with reveal boundary")
	}
	if !strings.Contains(src, `target_word,omitempty`) {
		t.Error("expected target_word JSON tag in view.go to use omitempty so active viewers do not receive it")
	}

	ast.Inspect(viewFile, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		nameLower := strings.ToLower(ts.Name.Name)
		if !strings.Contains(nameLower, "opponent") {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return true
		}
		for _, field := range st.Fields.List {
			tag := strings.ToLower(jsonTagName(field))
			if tag == "letters" || tag == "word" || tag == "guesses" || tag == "target_word" {
				t.Errorf("opponent view struct %s must never expose %q field", ts.Name.Name, tag)
			}
		}
		return true
	})
}

func TestWordle_DailyDeterminismAndSoloReplay(t *testing.T) {
	files, combined := parseAllWordleFiles(t)

	hasPCG := false
	for name, f := range files {
		if hasImport(f, "math/rand/v2") {
			hasPCG = true
		}
		if hasImport(f, "crypto/rand") {
			t.Errorf("internal/games/wordle/%s must not import crypto/rand; derive randomness solely from ctx.Seed", name)
		}
	}
	if !hasPCG {
		t.Error("expected Wordle plugin to use math/rand/v2 for deterministic PCG seeded from ctx.Seed")
	}
	if !strings.Contains(combined, "SeenIDs") {
		t.Error("expected Wordle plugin to honor MatchInitContext.SeenIDs for solo replay avoidance")
	}
	if !strings.Contains(combined, "UsedIDs") {
		t.Error("expected Wordle plugin to populate MatchResult.UsedIDs for solo replay tracking")
	}
	if !strings.Contains(combined, "ModeDaily") || !strings.Contains(combined, "ModeSolo") {
		t.Error("expected Wordle plugin to handle ModeDaily and ModeSolo")
	}
}

func TestWordle_ScoringAndTieBreaks(t *testing.T) {
	_, combined := parseAllWordleFiles(t)

	if !strings.Contains(combined, "HasWinCondition") {
		t.Error("expected Wordle plugin to set MatchResult.HasWinCondition")
	}
	if !strings.Contains(combined, "100") {
		t.Error("expected Wordle plugin to score solved runs using (7 - guesses_used) * 100")
	}
	if !strings.Contains(combined, "7") {
		t.Error("expected Wordle plugin scoring formula to reference 7 - guesses_used")
	}
	if !strings.Contains(strings.ToLower(combined), "duration") {
		t.Error("expected Wordle plugin to track solve duration for tie-breaking")
	}
}

func TestWordle_SnapshotDeterminism(t *testing.T) {
	files, combined := parseAllWordleFiles(t)

	if !hasImport(files["state.go"], "encoding/json") && !hasImport(files["plugin.go"], "encoding/json") {
		t.Error("expected MarshalState/UnmarshalState to serialize match state with encoding/json")
	}
	if !strings.Contains(strings.ToLower(combined), "forfeit") {
		t.Error("expected Wordle state to track per-player forfeited flag")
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
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && sel.Sel.Name == "Now" {
				t.Errorf("internal/games/wordle/%s must not call time.Now(); use passed now parameter", name)
			}
			return true
		})
	}
	_ = token.STRING
}
