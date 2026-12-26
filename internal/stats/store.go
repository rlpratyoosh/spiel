package stats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spiel/internal/game"
)

const (
	defaultRecentMatchesLimit = 20
	maxRecentMatchesLimit     = 50
)

type GameStatRow struct {
	GameSlug        string          `json:"game_slug"`
	GamesPlayed     int             `json:"games_played"`
	Wins            int             `json:"wins"`
	CurrentStreak   int             `json:"current_streak"`
	BestStreak      int             `json:"best_streak"`
	BestScore       int             `json:"best_score"`
	DailyStreak     int             `json:"daily_streak"`
	BestDailyStreak int             `json:"best_daily_streak"`
	LastDailyDate   *string         `json:"last_daily_date,omitempty"`
	Extra           json.RawMessage `json:"extra"`
	DailyStatus     *string         `json:"daily_status,omitempty"`
}

type RecentMatchRow struct {
	MatchID    uuid.UUID       `json:"match_id"`
	GameSlug   string          `json:"game_slug"`
	Mode       string          `json:"mode"`
	RoomCode   *string         `json:"room_code,omitempty"`
	Rank       int             `json:"rank"`
	Score      int             `json:"score"`
	Won        bool            `json:"won"`
	Stats      json.RawMessage `json:"stats"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
}

type LeaderboardEntry struct {
	Rank        int       `json:"rank"`
	UserID      uuid.UUID `json:"user_id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	AvatarColor string    `json:"avatar_color"`
	BestScore   int       `json:"best_score"`
	Wins        int       `json:"wins"`
	BestStreak  int       `json:"best_streak"`
	GamesPlayed int       `json:"games_played"`
}

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) ReserveDaily(ctx context.Context, in ReserveDailyInput) (ReserveDailyResult, error) {
	if s == nil || s.pool == nil {
		return ReserveDailyResult{}, errors.New("stats store not initialized")
	}

	configBytes := normalizeJSON(in.Config)
	startedAt := in.StartedAt.UTC()
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ReserveDailyResult{}, fmt.Errorf("begin reserve daily tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO matches (id, game_slug, mode, status, seed, config, started_at, metadata)
		VALUES ($1, $2, 'daily', 'in_progress', $3, $4, $5, '{}')`,
		in.MatchID, in.GameSlug, in.Seed, configBytes, startedAt); err != nil {
		return ReserveDailyResult{}, fmt.Errorf("insert daily match: %w", err)
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO daily_completions (user_id, game_slug, play_date, match_id, status)
		VALUES ($1, $2, $3::date, $4, 'in_progress')
		ON CONFLICT (user_id, game_slug, play_date) DO NOTHING`,
		in.UserID, in.GameSlug, in.PlayDate, in.MatchID)
	if err != nil {
		return ReserveDailyResult{}, fmt.Errorf("insert daily completion: %w", err)
	}

	if tag.RowsAffected() == 1 {
		if err := tx.Commit(ctx); err != nil {
			return ReserveDailyResult{}, fmt.Errorf("commit reserve daily tx: %w", err)
		}
		return ReserveDailyResult{
			Inserted:        true,
			ExistingMatchID: in.MatchID,
			ExistingStatus:  "in_progress",
		}, nil
	}

	// Conflict: rollback so the unused matches row is discarded, then read the existing reservation.
	_ = tx.Rollback(ctx)

	var res ReserveDailyResult
	err = s.pool.QueryRow(ctx, `
		SELECT match_id, status
		FROM daily_completions
		WHERE user_id = $1 AND game_slug = $2 AND play_date = $3::date`,
		in.UserID, in.GameSlug, in.PlayDate).
		Scan(&res.ExistingMatchID, &res.ExistingStatus)
	if err != nil {
		return ReserveDailyResult{}, fmt.Errorf("load existing daily completion: %w", err)
	}
	res.Inserted = false
	return res, nil
}

func (s *Store) AbandonDailyIfMissing(ctx context.Context, userID uuid.UUID, gameSlug, playDate string, matchID uuid.UUID) error {
	if s == nil || s.pool == nil {
		return errors.New("stats store not initialized")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin abandon daily tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE daily_completions
		SET score = 0, status = 'abandoned'
		WHERE user_id = $1 AND game_slug = $2 AND play_date = $3::date AND match_id = $4 AND status = 'in_progress'`,
		userID, gameSlug, playDate, matchID)
	if err != nil {
		return fmt.Errorf("abandon daily completion: %w", err)
	}

	if tag.RowsAffected() > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE matches
			SET status = 'abandoned', finished_at = NOW()
			WHERE id = $1 AND status = 'in_progress'`,
			matchID); err != nil {
			return fmt.Errorf("abandon daily match: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit abandon daily tx: %w", err)
	}
	return nil
}

func (s *Store) AbandonMatch(ctx context.Context, matchID uuid.UUID, finishedAt time.Time) error {
	if s == nil || s.pool == nil {
		return errors.New("stats store not initialized")
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE matches
		SET status = 'abandoned', finished_at = $2
		WHERE id = $1 AND status = 'in_progress'`,
		matchID, finishedAt.UTC())
	if err != nil {
		return fmt.Errorf("abandon match %s: %w", matchID, err)
	}
	return nil
}

func (s *Store) FinishMatch(ctx context.Context, in FinishMatchInput) (FinishMatchOutput, error) {
	if s == nil || s.pool == nil {
		return FinishMatchOutput{}, errors.New("stats store not initialized")
	}
	if in.Result == nil {
		return FinishMatchOutput{}, errors.New("match result is required")
	}

	configBytes := normalizeJSON(in.Config)
	metadataBytes := normalizeJSON(in.Result.Summary)
	startedAt := in.StartedAt.UTC()
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	finishedAt := in.FinishedAt.UTC()
	if finishedAt.IsZero() {
		finishedAt = startedAt
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return FinishMatchOutput{}, fmt.Errorf("begin finish match tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var rowsAffected int64
	if in.Mode == game.ModeDaily {
		tag, execErr := tx.Exec(ctx, `
			UPDATE matches
			SET status = 'finished', finished_at = $2, metadata = $3
			WHERE id = $1 AND status = 'in_progress'`,
			in.MatchID, finishedAt, metadataBytes)
		if execErr != nil {
			return FinishMatchOutput{}, fmt.Errorf("finish daily match row: %w", execErr)
		}
		rowsAffected = tag.RowsAffected()
	} else {
		tag, execErr := tx.Exec(ctx, `
			INSERT INTO matches (id, game_slug, mode, status, room_code, seed, config, started_at, finished_at, metadata)
			VALUES ($1, $2, $3, 'finished', $4, $5, $6, $7, $8, $9)
			ON CONFLICT (id) DO NOTHING`,
			in.MatchID, in.GameSlug, string(in.Mode), in.RoomCode, in.Seed, configBytes, startedAt, finishedAt, metadataBytes)
		if execErr != nil {
			return FinishMatchOutput{}, fmt.Errorf("insert finished match row: %w", execErr)
		}
		rowsAffected = tag.RowsAffected()
	}

	if rowsAffected == 0 {
		if err := tx.Commit(ctx); err != nil {
			return FinishMatchOutput{}, fmt.Errorf("commit idempotent finish match: %w", err)
		}
		return FinishMatchOutput{
			Persisted:       false,
			PersonalStreaks: map[uuid.UUID]int{},
		}, nil
	}

	userIDs := make([]uuid.UUID, 0, len(in.Result.Players))
	for _, p := range in.Result.Players {
		userIDs = append(userIDs, p.UserID)
	}
	if len(userIDs) == 0 {
		_ = tx.Rollback(ctx)
		return FinishMatchOutput{
			Persisted:       false,
			PersonalStreaks: map[uuid.UUID]int{},
		}, nil
	}

	// Deleted-user guard: lock surviving users in FK-compatible share mode.
	rows, err := tx.Query(ctx, `SELECT id FROM users WHERE id = ANY($1) FOR KEY SHARE`, userIDs)
	if err != nil {
		return FinishMatchOutput{}, fmt.Errorf("lock surviving users: %w", err)
	}
	surviving := make(map[uuid.UUID]bool, len(userIDs))
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return FinishMatchOutput{}, fmt.Errorf("scan surviving user id: %w", err)
		}
		surviving[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return FinishMatchOutput{}, fmt.Errorf("iterate surviving users: %w", err)
	}

	if len(surviving) == 0 {
		_ = tx.Rollback(ctx)
		return FinishMatchOutput{
			Persisted:       false,
			PersonalStreaks: map[uuid.UUID]int{},
		}, nil
	}

	var playDateTime time.Time
	hasPlayDate := false
	if in.Mode == game.ModeDaily && in.PlayDate != "" {
		parsed, parseErr := time.Parse("2006-01-02", in.PlayDate)
		if parseErr != nil {
			return FinishMatchOutput{}, fmt.Errorf("parse play_date %q: %w", in.PlayDate, parseErr)
		}
		playDateTime = parsed.UTC()
		hasPlayDate = true
	}

	// Lock players in deterministic user_id order to prevent 40P01 deadlocks across concurrent matches.
	orderedPlayers := make([]game.PlayerResult, len(in.Result.Players))
	copy(orderedPlayers, in.Result.Players)
	sort.Slice(orderedPlayers, func(i, j int) bool {
		return orderedPlayers[i].UserID.String() < orderedPlayers[j].UserID.String()
	})

	personalStreaks := make(map[uuid.UUID]int, len(surviving))
	for _, p := range orderedPlayers {
		if !surviving[p.UserID] {
			continue
		}

		playerStats := normalizeJSON(p.Stats)
		if _, err := tx.Exec(ctx, `
			INSERT INTO match_players (match_id, user_id, rank, score, won, stats)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (match_id, user_id) DO NOTHING`,
			in.MatchID, p.UserID, p.Rank, p.Score, p.Won, playerStats); err != nil {
			return FinishMatchOutput{}, fmt.Errorf("insert match_players for %s: %w", p.UserID, err)
		}

		if hasPlayDate {
			if _, err := tx.Exec(ctx, `
				UPDATE daily_completions
				SET score = $1, status = 'finished'
				WHERE user_id = $2 AND game_slug = $3 AND play_date = $4::date AND match_id = $5`,
				p.Score, p.UserID, in.GameSlug, in.PlayDate, in.MatchID); err != nil {
				return FinishMatchOutput{}, fmt.Errorf("update daily_completions for %s: %w", p.UserID, err)
			}
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO user_game_stats (user_id, game_slug)
			VALUES ($1, $2)
			ON CONFLICT (user_id, game_slug) DO NOTHING`,
			p.UserID, in.GameSlug); err != nil {
			return FinishMatchOutput{}, fmt.Errorf("ensure user_game_stats row for %s: %w", p.UserID, err)
		}

		var (
			gamesPlayed     int
			wins            int
			currentStreak   int
			bestStreak      int
			bestScore       int
			dailyStreak     int
			bestDailyStreak int
			lastDailyDate   *time.Time
			existingExtra   json.RawMessage
		)
		if err := tx.QueryRow(ctx, `
			SELECT games_played, wins, current_streak, best_streak, best_score,
			       daily_streak, best_daily_streak, last_daily_date, extra
			FROM user_game_stats
			WHERE user_id = $1 AND game_slug = $2
			FOR UPDATE`,
			p.UserID, in.GameSlug).
			Scan(
				&gamesPlayed,
				&wins,
				&currentStreak,
				&bestStreak,
				&bestScore,
				&dailyStreak,
				&bestDailyStreak,
				&lastDailyDate,
				&existingExtra,
			); err != nil {
			return FinishMatchOutput{}, fmt.Errorf("lock user_game_stats for %s: %w", p.UserID, err)
		}

		gamesPlayed++
		if p.Score > bestScore {
			bestScore = p.Score
		}

		mergedExtra := normalizeJSON(existingExtra)
		if in.MergeExtra != nil {
			nextExtra, mergeErr := in.MergeExtra(mergedExtra, playerStats)
			if mergeErr != nil {
				return FinishMatchOutput{}, fmt.Errorf("merge extra stats for %s: %w", p.UserID, mergeErr)
			}
			mergedExtra = normalizeJSON(nextExtra)
		}

		if in.Result.HasWinCondition {
			if p.Won {
				wins++
				currentStreak++
				if currentStreak > bestStreak {
					bestStreak = currentStreak
				}
			} else {
				currentStreak = 0
			}
		}

		if hasPlayDate {
			var lastDateUTC time.Time
			hasLast := lastDailyDate != nil
			if hasLast {
				lastDateUTC = time.Date(lastDailyDate.Year(), lastDailyDate.Month(), lastDailyDate.Day(), 0, 0, 0, 0, time.UTC)
			}
			if !hasLast || lastDateUTC.Before(playDateTime) {
				if hasLast && lastDateUTC.Equal(playDateTime.AddDate(0, 0, -1)) {
					dailyStreak++
				} else {
					dailyStreak = 1
				}
				if dailyStreak > bestDailyStreak {
					bestDailyStreak = dailyStreak
				}
				dt := playDateTime
				lastDailyDate = &dt
			}
			personalStreaks[p.UserID] = dailyStreak
		} else {
			personalStreaks[p.UserID] = currentStreak
		}

		if _, err := tx.Exec(ctx, `
			UPDATE user_game_stats
			SET games_played = $3,
			    wins = $4,
			    current_streak = $5,
			    best_streak = $6,
			    best_score = $7,
			    daily_streak = $8,
			    best_daily_streak = $9,
			    last_daily_date = $10,
			    extra = $11
			WHERE user_id = $1 AND game_slug = $2`,
			p.UserID,
			in.GameSlug,
			gamesPlayed,
			wins,
			currentStreak,
			bestStreak,
			bestScore,
			dailyStreak,
			bestDailyStreak,
			lastDailyDate,
			mergedExtra,
		); err != nil {
			return FinishMatchOutput{}, fmt.Errorf("update user_game_stats for %s: %w", p.UserID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return FinishMatchOutput{}, fmt.Errorf("commit finish match tx: %w", err)
	}

	return FinishMatchOutput{
		Persisted:       true,
		PersonalStreaks: personalStreaks,
	}, nil
}

func (s *Store) GetUserStats(ctx context.Context, userID uuid.UUID, todayUTC string, limit int) ([]GameStatRow, []RecentMatchRow, error) {
	if s == nil || s.pool == nil {
		return nil, nil, errors.New("stats store not initialized")
	}

	if limit <= 0 {
		limit = defaultRecentMatchesLimit
	} else if limit > maxRecentMatchesLimit {
		limit = maxRecentMatchesLimit
	}

	statRows, err := s.pool.Query(ctx, `
		SELECT ugs.game_slug,
		       ugs.games_played,
		       ugs.wins,
		       ugs.current_streak,
		       ugs.best_streak,
		       ugs.best_score,
		       ugs.daily_streak,
		       ugs.best_daily_streak,
		       ugs.last_daily_date,
		       ugs.extra,
		       dc.status
		FROM user_game_stats ugs
		LEFT JOIN daily_completions dc
		  ON dc.user_id = ugs.user_id
		 AND dc.game_slug = ugs.game_slug
		 AND dc.play_date = $2::date
		WHERE ugs.user_id = $1
		ORDER BY ugs.game_slug ASC`,
		userID, todayUTC)
	if err != nil {
		return nil, nil, fmt.Errorf("query user game stats: %w", err)
	}
	defer statRows.Close()

	statsList := make([]GameStatRow, 0)
	for statRows.Next() {
		var row GameStatRow
		var lastDaily *time.Time
		if err := statRows.Scan(
			&row.GameSlug,
			&row.GamesPlayed,
			&row.Wins,
			&row.CurrentStreak,
			&row.BestStreak,
			&row.BestScore,
			&row.DailyStreak,
			&row.BestDailyStreak,
			&lastDaily,
			&row.Extra,
			&row.DailyStatus,
		); err != nil {
			return nil, nil, fmt.Errorf("scan user game stat row: %w", err)
		}
		if lastDaily != nil {
			formatted := lastDaily.UTC().Format("2006-01-02")
			row.LastDailyDate = &formatted
		}
		row.Extra = normalizeJSON(row.Extra)
		statsList = append(statsList, row)
	}
	if err := statRows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate user game stats: %w", err)
	}

	// Ensure today's daily status is returned even if the player has no user_game_stats row yet.
	dailyOnlyRows, err := s.pool.Query(ctx, `
		SELECT dc.game_slug, dc.status
		FROM daily_completions dc
		WHERE dc.user_id = $1
		  AND dc.play_date = $2::date
		  AND NOT EXISTS (
		      SELECT 1 FROM user_game_stats ugs
		      WHERE ugs.user_id = dc.user_id AND ugs.game_slug = dc.game_slug
		  )
		ORDER BY dc.game_slug ASC`,
		userID, todayUTC)
	if err != nil {
		return nil, nil, fmt.Errorf("query daily-only statuses: %w", err)
	}
	defer dailyOnlyRows.Close()

	for dailyOnlyRows.Next() {
		var slug, status string
		if err := dailyOnlyRows.Scan(&slug, &status); err != nil {
			return nil, nil, fmt.Errorf("scan daily-only status: %w", err)
		}
		st := status
		statsList = append(statsList, GameStatRow{
			GameSlug:    slug,
			Extra:       json.RawMessage(`{}`),
			DailyStatus: &st,
		})
	}
	if err := dailyOnlyRows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate daily-only statuses: %w", err)
	}
	sort.Slice(statsList, func(i, j int) bool {
		return statsList[i].GameSlug < statsList[j].GameSlug
	})

	matchRows, err := s.pool.Query(ctx, `
		SELECT m.id,
		       m.game_slug,
		       m.mode,
		       m.room_code,
		       mp.rank,
		       mp.score,
		       mp.won,
		       mp.stats,
		       m.finished_at
		FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		WHERE mp.user_id = $1 AND m.status = 'finished'
		ORDER BY m.finished_at DESC NULLS LAST, m.started_at DESC
		LIMIT $2`,
		userID, limit)
	if err != nil {
		return nil, nil, fmt.Errorf("query recent matches: %w", err)
	}
	defer matchRows.Close()

	recent := make([]RecentMatchRow, 0)
	for matchRows.Next() {
		var row RecentMatchRow
		if err := matchRows.Scan(
			&row.MatchID,
			&row.GameSlug,
			&row.Mode,
			&row.RoomCode,
			&row.Rank,
			&row.Score,
			&row.Won,
			&row.Stats,
			&row.FinishedAt,
		); err != nil {
			return nil, nil, fmt.Errorf("scan recent match row: %w", err)
		}
		row.Stats = normalizeJSON(row.Stats)
		recent = append(recent, row)
	}
	if err := matchRows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate recent matches: %w", err)
	}

	return statsList, recent, nil
}

func (s *Store) GetLeaderboard(ctx context.Context, gameSlug string) ([]LeaderboardEntry, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("stats store not initialized")
	}

	rows, err := s.pool.Query(ctx, `
		SELECT u.id,
		       u.username,
		       u.display_name,
		       u.avatar_color,
		       ugs.best_score,
		       ugs.wins,
		       ugs.best_streak,
		       ugs.games_played
		FROM user_game_stats ugs
		JOIN users u ON u.id = ugs.user_id
		WHERE ugs.game_slug = $1
		ORDER BY ugs.best_score DESC, ugs.wins DESC, ugs.best_streak DESC, u.username ASC`,
		gameSlug)
	if err != nil {
		return nil, fmt.Errorf("query leaderboard for %s: %w", gameSlug, err)
	}
	defer rows.Close()

	entries := make([]LeaderboardEntry, 0)
	pos := 0
	currentRank := 0
	var prevScore, prevWins, prevStreak int
	for rows.Next() {
		var e LeaderboardEntry
		if err := rows.Scan(
			&e.UserID,
			&e.Username,
			&e.DisplayName,
			&e.AvatarColor,
			&e.BestScore,
			&e.Wins,
			&e.BestStreak,
			&e.GamesPlayed,
		); err != nil {
			return nil, fmt.Errorf("scan leaderboard entry: %w", err)
		}
		pos++
		if pos == 1 || e.BestScore != prevScore || e.Wins != prevWins || e.BestStreak != prevStreak {
			currentRank = pos
			prevScore = e.BestScore
			prevWins = e.Wins
			prevStreak = e.BestStreak
		}
		e.Rank = currentRank
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate leaderboard entries: %w", err)
	}
	return entries, nil
}

func normalizeJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return raw
}

