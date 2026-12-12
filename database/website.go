package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type Match struct {
	UUID      string
	MatchID   string
	Source    string
	Map       string
	Mode      string
	MatchDate time.Time
	CTScore   int
	TScore    int
	Duration  int64
	Players   []MatchPlayer
}

type MatchPlayer struct {
	SteamID       string
	SteamName     string
	Team          int
	Kills         int
	Deaths        int
	Assists       int
	HeadshotKills int
	Damage        int
	RoundsPlayed  int
	RoundsWon     int
	KASTRounds    int
	MVPs          int
	Score         int

	RankNew int
	EloNew  int

	AverageTimeToShot   *float64
	AverageTimeToDamage *float64
	AverageTimeToKill   *float64
	MedianCrosshair     *float64
}

type MatchGuild struct {
	GuildID   string
	ChannelID string
	Players   []MatchPlayer
}

func GetRecentMatches(ctx context.Context, limit int) ([]Match, error) {
	rows, err := WebsitePool.Query(ctx, `
		SELECT
			uuid,
			matchid,
			source,
			COALESCE(map, ''),
			COALESCE(mode, ''),
			matchdate,
			COALESCE(ctscore, 0),
			COALESCE(tscore, 0),
			COALESCE(duration, 0)
		FROM match_info
		WHERE uuid IS NOT NULL
		ORDER BY matchdate DESC NULLS LAST
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("query recent matches: %w", err)
	}
	defer rows.Close()

	var matches []Match

	for rows.Next() {
		var match Match

		err := rows.Scan(
			&match.UUID,
			&match.MatchID,
			&match.Source,
			&match.Map,
			&match.Mode,
			&match.MatchDate,
			&match.CTScore,
			&match.TScore,
			&match.Duration,
		)
		if err != nil {
			return nil, fmt.Errorf("scan match: %w", err)
		}

		matches = append(matches, match)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate matches: %w", err)
	}

	return matches, nil
}

func GetMatchPlayers(ctx context.Context, matchUUID string) ([]MatchPlayer, error) {
	rows, err := WebsitePool.Query(ctx, `
		SELECT
			mp.steamid,
			mp.steamname,
			COALESCE(mp.team, 0),
			mp.kills,
			mp.deaths,
			mp.assists,
			mp.headshotkills,
			mp.damage,
			mp.roundsplayed,
			mp.roundswon,
			mp.kastrounds,
			mp.mvps,
			mp.score,
			COALESCE(pr.ranknew, 0),
			COALESCE(pr.elonew, 0),
			mp.averagetimetoshot::double precision,
			mp.averagetimetodamage::double precision,
			mp.averagetimetokill::double precision,
			mp.mediancrosshair::double precision
		FROM match_players mp
		JOIN match_info mi
			ON mi.uuid = mp.matchuuid
		LEFT JOIN player_ranks pr
			ON pr.steamid = mp.steamid
			AND pr.matchuuid = mp.matchuuid
			AND pr.ranktype = CASE
				WHEN LOWER(mi.source) = 'faceit' THEN 'faceit'
				WHEN LOWER(mi.source) = 'valve'
					AND LOWER(mi.mode) = 'premier' THEN 'premier'
				WHEN LOWER(mi.source) = 'valve'
					AND LOWER(mi.mode) = 'competitive' THEN 'competitive'
				WHEN LOWER(mi.source) = 'valve'
					AND LOWER(mi.mode) IN ('wingman', 'scrimcomp2v2') THEN 'wingman'
				ELSE ''
			END
			AND (
				LOWER(mi.source) <> 'valve'
				OR LOWER(mi.mode) <> 'competitive'
				OR COALESCE(pr.map, '') = COALESCE(mi.map, '')
			)
		WHERE mp.matchuuid = $1
		ORDER BY mp.team, mp.score DESC
	`, matchUUID)
	if err != nil {
		return nil, fmt.Errorf("query match players: %w", err)
	}
	defer rows.Close()

	var players []MatchPlayer

	for rows.Next() {
		var player MatchPlayer

		var averageTimeToShot pgtype.Float8
		var averageTimeToDamage pgtype.Float8
		var averageTimeToKill pgtype.Float8
		var medianCrosshair pgtype.Float8

		err := rows.Scan(
			&player.SteamID,
			&player.SteamName,
			&player.Team,
			&player.Kills,
			&player.Deaths,
			&player.Assists,
			&player.HeadshotKills,
			&player.Damage,
			&player.RoundsPlayed,
			&player.RoundsWon,
			&player.KASTRounds,
			&player.MVPs,
			&player.Score,
			&player.RankNew,
			&player.EloNew,
			&averageTimeToShot,
			&averageTimeToDamage,
			&averageTimeToKill,
			&medianCrosshair,
		)
		if err != nil {
			return nil, fmt.Errorf("scan match player: %w", err)
		}

		if averageTimeToShot.Valid {
			player.AverageTimeToShot = float64Ptr(averageTimeToShot.Float64)
		}
		if averageTimeToDamage.Valid {
			player.AverageTimeToDamage = float64Ptr(averageTimeToDamage.Float64)
		}
		if averageTimeToKill.Valid {
			player.AverageTimeToKill = float64Ptr(averageTimeToKill.Float64)
		}
		if medianCrosshair.Valid {
			player.MedianCrosshair = float64Ptr(medianCrosshair.Float64)
		}

		players = append(players, player)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate match players: %w", err)
	}

	return players, nil
}

func float64Ptr(value float64) *float64 {
	return &value
}
