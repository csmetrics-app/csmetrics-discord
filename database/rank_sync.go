package database

import (
	"context"
	"fmt"
)

type RankSyncTarget struct {
	GuildID             string
	DiscordUserID       string
	SteamID             string
	PremierRolesEnabled bool
	FaceitRolesEnabled  bool
}

// GetRankSyncTargets returns linked Discord members in guilds with at least
// one rank-role system enabled. Only each member's selected primary Steam
// account is used for synchronization.
func GetRankSyncTargets(ctx context.Context) ([]RankSyncTarget, error) {
	rows, err := Pool.Query(ctx, `
		SELECT
			gm.guild_id,
			gm.discord_user_id,
			gm.primary_steam_id::text,
			g.premier_roles_enabled,
			g.faceit_roles_enabled
		FROM guild_members gm
		JOIN guilds g ON g.guild_id = gm.guild_id
		WHERE gm.primary_steam_id IS NOT NULL
		  AND (g.premier_roles_enabled OR g.faceit_roles_enabled)
		ORDER BY gm.guild_id, gm.discord_user_id
	`)
	if err != nil {
		return nil, fmt.Errorf("query rank sync targets: %w", err)
	}
	defer rows.Close()

	var targets []RankSyncTarget
	for rows.Next() {
		var target RankSyncTarget
		if err := rows.Scan(
			&target.GuildID,
			&target.DiscordUserID,
			&target.SteamID,
			&target.PremierRolesEnabled,
			&target.FaceitRolesEnabled,
		); err != nil {
			return nil, fmt.Errorf("scan rank sync target: %w", err)
		}
		targets = append(targets, target)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rank sync targets: %w", err)
	}
	return targets, nil
}

// GetLatestPlayerRanks returns the latest recorded Premier rating and FACEIT
// level for the supplied Steam IDs.
func GetLatestPlayerRanks(ctx context.Context, steamIDs []string) (map[string]map[string]int, error) {
	ranks := make(map[string]map[string]int)
	if len(steamIDs) == 0 {
		return ranks, nil
	}

	rows, err := WebsitePool.Query(ctx, `
		SELECT DISTINCT ON (steamid, ranktype)
			steamid,
			ranktype,
			ranknew
		FROM player_ranks
		WHERE steamid = ANY($1::text[])
		  AND ranktype IN ('premier', 'faceit')
		  AND achievedat IS NOT NULL
		  AND achievedat <> ''
		  AND ranknew IS NOT NULL
		ORDER BY
			steamid,
			ranktype,
			regexp_replace(
				achievedat,
				' ([+-][0-9]{2})([0-9]{2}) [A-Z]{2,5}$',
				' \1:\2'
			)::timestamptz DESC,
			recordedat DESC NULLS LAST
	`, steamIDs)
	if err != nil {
		return nil, fmt.Errorf("query latest player ranks: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var steamID, rankType string
		var rank int
		if err := rows.Scan(&steamID, &rankType, &rank); err != nil {
			return nil, fmt.Errorf("scan latest player rank: %w", err)
		}
		if ranks[steamID] == nil {
			ranks[steamID] = make(map[string]int)
		}
		ranks[steamID][rankType] = rank
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate latest player ranks: %w", err)
	}
	return ranks, nil
}

type RankRoleGuild struct {
	GuildID           string
	PremierEnabled    bool
	FaceitEnabled     bool
	PrimaryRankSystem string
}

// GetRankRoleGuilds returns every guild that has at least one rank system enabled.
// This is separate from linked-member targets so deleted roles are recreated even
// when a server has not linked any members yet.
func GetRankRoleGuilds(ctx context.Context) ([]RankRoleGuild, error) {
	rows, err := Pool.Query(ctx, `
		SELECT guild_id, premier_roles_enabled, faceit_roles_enabled,
		       COALESCE(primary_rank_system, 'premier')
		FROM guilds
		WHERE premier_roles_enabled OR faceit_roles_enabled
		ORDER BY guild_id
	`)
	if err != nil {
		return nil, fmt.Errorf("query rank-role guilds: %w", err)
	}
	defer rows.Close()

	var guilds []RankRoleGuild
	for rows.Next() {
		var guild RankRoleGuild
		if err := rows.Scan(&guild.GuildID, &guild.PremierEnabled, &guild.FaceitEnabled, &guild.PrimaryRankSystem); err != nil {
			return nil, fmt.Errorf("scan rank-role guild: %w", err)
		}
		guilds = append(guilds, guild)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rank-role guilds: %w", err)
	}
	return guilds, nil
}
