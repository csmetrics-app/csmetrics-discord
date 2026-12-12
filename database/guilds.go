package database

import (
	"context"
	"fmt"

	"github.com/disgoorg/snowflake/v2"
)

func RegisterGuild(ctx context.Context, guildID snowflake.ID) error {
	_, err := Pool.Exec(ctx, `
		INSERT INTO guilds (guild_id)
		VALUES ($1)
		ON CONFLICT (guild_id) DO NOTHING
	`, guildID.String())

	if err != nil {
		return fmt.Errorf("failed to register guild %s: %w", guildID, err)
	}

	return nil
}

func SetMatchRecapChannel(
	ctx context.Context,
	guildID snowflake.ID,
	channelID snowflake.ID,
) error {
	_, err := Pool.Exec(ctx, `
		INSERT INTO guilds (guild_id, match_recap_channel_id)
		VALUES ($1, $2)
		ON CONFLICT (guild_id)
		DO UPDATE SET
			match_recap_channel_id = EXCLUDED.match_recap_channel_id,
			updated_at = NOW()
	`, guildID.String(), channelID.String())

	if err != nil {
		return fmt.Errorf("failed to set match recap channel for guild %s: %w", guildID, err)
	}

	return nil
}

func GetMatchRecapChannel(
	ctx context.Context,
	guildID snowflake.ID,
) (string, error) {
	var channelID string

	err := Pool.QueryRow(ctx, `
		SELECT COALESCE(match_recap_channel_id, '')
		FROM guilds
		WHERE guild_id = $1
	`, guildID.String()).Scan(&channelID)

	if err != nil {
		return "", fmt.Errorf("failed to get match recap channel for guild %s: %w", guildID, err)
	}

	return channelID, nil
}

// ClearMatchRecapChannel disables match recaps for a guild.
func ClearMatchRecapChannel(ctx context.Context, guildID snowflake.ID) error {
	_, err := Pool.Exec(ctx, `
		INSERT INTO guilds (guild_id, match_recap_channel_id)
		VALUES ($1, NULL)
		ON CONFLICT (guild_id)
		DO UPDATE SET match_recap_channel_id = NULL, updated_at = NOW()
	`, guildID.String())
	if err != nil {
		return fmt.Errorf("clear match recap channel for guild %s: %w", guildID, err)
	}
	return nil
}
