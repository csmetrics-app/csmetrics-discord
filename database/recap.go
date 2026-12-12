package database

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type RecapDelivery struct {
	GuildID   string
	ChannelID string
	MatchUUID string
}

func InitializeRecapState(ctx context.Context) error {
	_, err := Pool.Exec(ctx, `
		INSERT INTO match_recap_state (id, initialized)
		VALUES (1, false)
		ON CONFLICT (id) DO NOTHING
	`)
	if err != nil {
		return fmt.Errorf("initialize recap state: %w", err)
	}

	var initialized bool
	err = Pool.QueryRow(ctx, `
		SELECT initialized
		FROM match_recap_state
		WHERE id = 1
	`).Scan(&initialized)
	if err != nil {
		return fmt.Errorf("read recap state: %w", err)
	}

	if initialized {
		return nil
	}

	// Read historical matches from the website database.
	rows, err := WebsitePool.Query(ctx, `
		SELECT DISTINCT uuid
		FROM (
			SELECT uuid
			FROM match_info
			WHERE uuid IS NOT NULL AND uuid <> ''

			UNION

			SELECT matchuuid AS uuid
			FROM match_players
			WHERE matchuuid IS NOT NULL AND matchuuid <> ''
		) existing
	`)
	if err != nil {
		return fmt.Errorf("query existing website matches: %w", err)
	}

	var matchUUIDs []string

	for rows.Next() {
		var uuid string
		if err := rows.Scan(&uuid); err != nil {
			rows.Close()
			return fmt.Errorf("scan existing match UUID: %w", err)
		}

		matchUUIDs = append(matchUUIDs, uuid)
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate existing website matches: %w", err)
	}
	rows.Close()

	// Seed the bot database, marking historical matches as processed.
	tx, err := Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin recap initialization: %w", err)
	}
	defer tx.Rollback(ctx)

	// Lock the state row and recheck in case another worker initialized it.
	err = tx.QueryRow(ctx, `
		SELECT initialized
		FROM match_recap_state
		WHERE id = 1
		FOR UPDATE
	`).Scan(&initialized)
	if err != nil {
		return fmt.Errorf("lock recap state: %w", err)
	}

	if initialized {
		return tx.Commit(ctx)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO match_recap_matches (
			match_uuid,
			processed_at
		)
		SELECT uuid, NOW()
		FROM unnest($1::text[]) AS uuid
		ON CONFLICT (match_uuid) DO NOTHING
	`, matchUUIDs)
	if err != nil {
		return fmt.Errorf("seed existing matches: %w", err)
	}

	_, err = tx.Exec(ctx, `
		UPDATE match_recap_state
		SET initialized = true,
		    updated_at = NOW()
		WHERE id = 1
	`)
	if err != nil {
		return fmt.Errorf("mark recap state initialized: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit recap initialization: %w", err)
	}

	return nil
}

func DiscoverMatches(ctx context.Context) error {
	// Discover matches from the website database.
	rows, err := WebsitePool.Query(ctx, `
		SELECT DISTINCT uuid
		FROM match_info
		WHERE uuid IS NOT NULL
		  AND uuid <> ''
	`)
	if err != nil {
		return fmt.Errorf("query website matches: %w", err)
	}

	var matchUUIDs []string

	for rows.Next() {
		var uuid string
		if err := rows.Scan(&uuid); err != nil {
			rows.Close()
			return fmt.Errorf("scan discovered match: %w", err)
		}

		matchUUIDs = append(matchUUIDs, uuid)
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate website matches: %w", err)
	}
	rows.Close()

	if len(matchUUIDs) == 0 {
		return nil
	}

	// Store newly discovered matches in the bot database.
	_, err = Pool.Exec(ctx, `
		INSERT INTO match_recap_matches (match_uuid)
		SELECT uuid
		FROM unnest($1::text[]) AS uuid
		ON CONFLICT (match_uuid) DO NOTHING
	`, matchUUIDs)
	if err != nil {
		return fmt.Errorf("store discovered matches: %w", err)
	}

	return nil
}

func GetPendingMatches(ctx context.Context, limit int) ([]string, error) {
	rows, err := Pool.Query(ctx, `
		SELECT match_uuid
		FROM match_recap_matches
		WHERE processed_at IS NULL
		ORDER BY discovered_at
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending matches: %w", err)
	}
	defer rows.Close()

	var matches []string

	for rows.Next() {
		var matchUUID string
		if err := rows.Scan(&matchUUID); err != nil {
			return nil, fmt.Errorf("scan pending match: %w", err)
		}

		matches = append(matches, matchUUID)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending matches: %w", err)
	}

	return matches, nil
}

func GetMatchGuilds(
	ctx context.Context,
	players []MatchPlayer,
) ([]MatchGuild, error) {
	if len(players) == 0 {
		return nil, nil
	}

	steamIDs := make([]int64, 0, len(players))
	playerBySteamID := make(map[string]MatchPlayer, len(players))

	for _, player := range players {
		steamID, err := strconv.ParseInt(player.SteamID, 10, 64)
		if err != nil {
			continue
		}

		steamIDs = append(steamIDs, steamID)
		playerBySteamID[player.SteamID] = player
	}

	if len(steamIDs) == 0 {
		return nil, nil
	}

	rows, err := Pool.Query(ctx, `
		SELECT
			g.guild_id,
			g.match_recap_channel_id,
			gsa.steam_id::text
		FROM guilds g
		JOIN guild_steam_accounts gsa
			ON gsa.guild_id = g.guild_id
		WHERE g.match_recap_channel_id IS NOT NULL
		  AND g.match_recap_channel_id <> ''
		  AND gsa.steam_id = ANY($1::bigint[])
		ORDER BY g.guild_id
	`, steamIDs)
	if err != nil {
		return nil, fmt.Errorf("query match guilds: %w", err)
	}
	defer rows.Close()

	guildIndex := make(map[string]int)
	var guilds []MatchGuild

	for rows.Next() {
		var guildID string
		var channelID string
		var steamID string

		if err := rows.Scan(&guildID, &channelID, &steamID); err != nil {
			return nil, fmt.Errorf("scan match guild: %w", err)
		}

		index, exists := guildIndex[guildID]
		if !exists {
			index = len(guilds)
			guildIndex[guildID] = index

			guilds = append(guilds, MatchGuild{
				GuildID:   guildID,
				ChannelID: channelID,
			})
		}

		if player, exists := playerBySteamID[steamID]; exists {
			guilds[index].Players = append(
				guilds[index].Players,
				player,
			)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate match guilds: %w", err)
	}

	return guilds, nil
}

func CreateRecapDelivery(
	ctx context.Context,
	guildID string,
	matchUUID string,
	channelID string,
) (bool, error) {
	var inserted bool

	err := Pool.QueryRow(ctx, `
		INSERT INTO match_recap_deliveries (
			guild_id,
			match_uuid,
			channel_id,
			status
		)
		VALUES ($1, $2, $3, 'pending')
		ON CONFLICT (guild_id, match_uuid)
		DO UPDATE SET
			channel_id = EXCLUDED.channel_id,
			status = 'pending',
			last_error = NULL,
			updated_at = NOW()
		WHERE match_recap_deliveries.status <> 'sent'
		RETURNING true
	`, guildID, matchUUID, channelID).Scan(&inserted)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// A recap was already sent for this guild and match.
			return false, nil
		}

		return false, fmt.Errorf("create recap delivery: %w", err)
	}

	return inserted, nil
}

func MarkRecapSent(
	ctx context.Context,
	guildID string,
	matchUUID string,
) error {
	_, err := Pool.Exec(ctx, `
		UPDATE match_recap_deliveries
		SET status = 'sent',
		    attempts = attempts + 1,
		    last_error = NULL,
		    sent_at = NOW(),
		    updated_at = NOW()
		WHERE guild_id = $1
		  AND match_uuid = $2
	`, guildID, matchUUID)

	if err != nil {
		return fmt.Errorf("mark recap sent: %w", err)
	}

	return nil
}

func MarkRecapFailed(
	ctx context.Context,
	guildID string,
	matchUUID string,
	sendErr error,
) error {
	_, err := Pool.Exec(ctx, `
		UPDATE match_recap_deliveries
		SET status = 'failed',
		    attempts = attempts + 1,
		    last_error = $3,
		    updated_at = NOW()
		WHERE guild_id = $1
		  AND match_uuid = $2
	`, guildID, matchUUID, sendErr.Error())

	if err != nil {
		return fmt.Errorf("mark recap failed: %w", err)
	}

	return nil
}

func MarkMatchProcessed(ctx context.Context, matchUUID string) error {
	_, err := Pool.Exec(ctx, `
		UPDATE match_recap_matches
		SET processed_at = NOW(),
		    last_error = NULL
		WHERE match_uuid = $1
	`, matchUUID)

	if err != nil {
		return fmt.Errorf("mark match processed: %w", err)
	}

	return nil
}

func MarkMatchFailed(
	ctx context.Context,
	matchUUID string,
	processErr error,
) error {
	_, err := Pool.Exec(ctx, `
		UPDATE match_recap_matches
		SET last_error = $2
		WHERE match_uuid = $1
	`, matchUUID, processErr.Error())

	if err != nil {
		return fmt.Errorf("mark match failed: %w", err)
	}

	return nil
}

func CreatePlayerRecapDelivery(
	ctx context.Context,
	guildID string,
	matchUUID string,
	steamID string,
	channelID string,
) (bool, error) {
	var inserted bool

	err := Pool.QueryRow(ctx, `
		INSERT INTO match_recap_player_deliveries (
			guild_id,
			match_uuid,
			steam_id,
			channel_id,
			status
		)
		VALUES ($1, $2, $3, $4, 'pending')
		ON CONFLICT (guild_id, match_uuid, steam_id)
		DO UPDATE SET
			channel_id = EXCLUDED.channel_id,
			status = 'pending',
			last_error = NULL,
			updated_at = NOW()
		WHERE match_recap_player_deliveries.status <> 'sent'
		RETURNING true
	`, guildID, matchUUID, steamID, channelID).Scan(&inserted)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}

		return false, fmt.Errorf("create player recap delivery: %w", err)
	}

	return inserted, nil
}

func MarkPlayerRecapSent(
	ctx context.Context,
	guildID string,
	matchUUID string,
	steamID string,
) error {
	_, err := Pool.Exec(ctx, `
		UPDATE match_recap_player_deliveries
		SET status = 'sent',
		    attempts = attempts + 1,
		    last_error = NULL,
		    sent_at = NOW(),
		    updated_at = NOW()
		WHERE guild_id = $1
		  AND match_uuid = $2
		  AND steam_id = $3
	`, guildID, matchUUID, steamID)

	if err != nil {
		return fmt.Errorf("mark player recap sent: %w", err)
	}

	return nil
}

func MarkPlayerRecapFailed(
	ctx context.Context,
	guildID string,
	matchUUID string,
	steamID string,
	sendErr error,
) error {
	_, err := Pool.Exec(ctx, `
		UPDATE match_recap_player_deliveries
		SET status = 'failed',
		    attempts = attempts + 1,
		    last_error = $4,
		    updated_at = NOW()
		WHERE guild_id = $1
		  AND match_uuid = $2
		  AND steam_id = $3
	`, guildID, matchUUID, steamID, sendErr.Error())

	if err != nil {
		return fmt.Errorf("mark player recap failed: %w", err)
	}

	return nil
}

func ResetMatchRecapForGuild(
	ctx context.Context,
	guildID string,
	matchUUID string,
) error {
	var exists bool

	err := WebsitePool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM match_info
			WHERE uuid = $1
		)
	`, matchUUID).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check website match: %w", err)
	}
	if !exists {
		return fmt.Errorf("match %s does not exist", matchUUID)
	}

	tx, err := Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin recap reset: %w", err)
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO match_recap_matches (
			match_uuid,
			processed_at,
			last_error
		)
		VALUES ($1, NULL, NULL)
		ON CONFLICT (match_uuid)
		DO UPDATE SET
			processed_at = NULL,
			last_error = NULL
	`, matchUUID)
	if err != nil {
		return fmt.Errorf("reset match processing state: %w", err)
	}

	_, err = tx.Exec(ctx, `
		DELETE FROM match_recap_deliveries
		WHERE guild_id = $1
		  AND match_uuid = $2
	`, guildID, matchUUID)
	if err != nil {
		return fmt.Errorf("delete old recap deliveries: %w", err)
	}

	_, err = tx.Exec(ctx, `
		DELETE FROM match_recap_player_deliveries
		WHERE guild_id = $1
		  AND match_uuid = $2
	`, guildID, matchUUID)
	if err != nil {
		return fmt.Errorf("delete player recap deliveries: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit recap reset: %w", err)
	}

	return nil
}
