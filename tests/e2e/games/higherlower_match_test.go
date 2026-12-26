//go:build e2e

package games_test

import (
	"testing"
)

func TestHigherLowerE2E_ShowdownEliminationAndSolo(t *testing.T) {
	checkServicesReady(t)

	pluginRel := "internal/games/higherlower/plugin.go"
	pluginSrc := readRepoFile(t, pluginRel)
	requireTokens(t, pluginRel, pluginSrc, []string{
		"showdown",
		"elimination",
		"HasWinCondition",
		"next_round",
		"round_ms",
		"elapsed_ms",
		"ViewForPlayer",
		"MatchResult",
	})

	viewRel := "internal/games/higherlower/view.go"
	viewSrc := readRepoFile(t, viewRel)
	requireStructJSONTagsAbsent(t, viewRel, []string{"seed", "current_match_seed"})
	requireTokens(t, viewRel, viewSrc, []string{"omitempty"})

	stateRel := "internal/games/higherlower/state.go"
	stateSrc := readRepoFile(t, stateRel)
	requireTokens(t, stateRel, stateSrc, []string{"MarshalState", "UnmarshalState"})

	webRel := "web/games/higherlower/game.js"
	webSrc := readRepoFile(t, webRel)
	requireTokens(t, webRel, webSrc, []string{"higherlower", "mount", "theme-higherlower"})
}
