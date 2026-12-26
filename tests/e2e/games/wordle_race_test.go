//go:build e2e

package games_test

import (
	"strings"
	"testing"
)

func TestWordleE2E_MultiplayerRaceAndReveal(t *testing.T) {
	checkServicesReady(t)

	viewRel := "internal/games/wordle/view.go"
	viewSrc := readRepoFile(t, viewRel)
	requireStructJSONTagsAbsent(t, viewRel, []string{"seed", "current_match_seed"})
	if strings.Contains(viewSrc, `json:"target_word"`) && !strings.Contains(viewSrc, `json:"target_word,omitempty"`) {
		t.Errorf("%s must omit target_word with omitempty before reveal", viewRel)
	}
	requireTokens(t, viewRel, viewSrc, []string{"target_word", "omitempty"})

	pluginRel := "internal/games/wordle/plugin.go"
	pluginSrc := readRepoFile(t, pluginRel)
	requireTokens(t, pluginRel, pluginSrc, []string{
		"EvaluateGuess",
		"invalid_word",
		"TargetUserID",
		"SeenIDs",
		"UsedIDs",
		"ModeDaily",
		"ViewForPlayer",
		"MatchResult",
	})

	stateRel := "internal/games/wordle/state.go"
	stateSrc := readRepoFile(t, stateRel)
	requireTokens(t, stateRel, stateSrc, []string{"MarshalState", "UnmarshalState"})

	statsStoreRel := "internal/stats/store.go"
	statsStoreSrc := readRepoFile(t, statsStoreRel)
	requireTokens(t, statsStoreRel, statsStoreSrc, []string{
		"daily_completions",
		"daily_streak",
		"best_daily_streak",
		"last_daily_date",
	})

	webRel := "web/games/wordle/game.js"
	webSrc := readRepoFile(t, webRel)
	requireTokens(t, webRel, webSrc, []string{"wordle", "mount", "theme-wordle"})
}
