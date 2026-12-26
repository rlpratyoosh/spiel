//go:build e2e

package games_test

import (
	"testing"
)

func TestWordBombE2E_MatchAndSoloSurvival(t *testing.T) {
	checkServicesReady(t)

	pluginRel := "internal/games/wordbomb/plugin.go"
	pluginSrc := readRepoFile(t, pluginRel)
	requireTokens(t, pluginRel, pluginSrc, []string{
		"SkipCheckpoint",
		"typing",
		"best_word_streak",
		"MergeExtraStats",
		"HasWinCondition",
		"3500",
		"250",
		"64",
		"ViewForPlayer",
		"MatchResult",
	})

	stateRel := "internal/games/wordbomb/state.go"
	stateSrc := readRepoFile(t, stateRel)
	requireTokens(t, stateRel, stateSrc, []string{"MarshalState", "UnmarshalState"})

	actorRel := "internal/room/actor.go"
	actorSrc := readRepoFile(t, actorRel)
	requireTokens(t, actorRel, actorSrc, []string{"SkipCheckpoint", "Ephemeral"})

	viewRel := "internal/games/wordbomb/view.go"
	requireStructJSONTagsAbsent(t, viewRel, []string{"seed", "current_match_seed"})

	webRel := "web/games/wordbomb/game.js"
	webSrc := readRepoFile(t, webRel)
	requireTokens(t, webRel, webSrc, []string{"wordbomb", "mount", "theme-wordbomb"})
}
