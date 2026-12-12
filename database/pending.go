package database

import (
	"context"
	"fmt"
	"time"

	"github.com/disgoorg/snowflake/v2"
)

func CreatePendingLink(
	ctx context.Context,
	code string,
	discordUserID snowflake.ID,
	guildID snowflake.ID,
	expiresAt time.Time,
) error {
	// Remove expired codes.
	_, err := Pool.Exec(ctx, `
		DELETE FROM pending_links
		WHERE expires_at <= NOW()
	`)
	if err != nil {
		return fmt.Errorf("failed to remove expired link codes: %w", err)
	}

	// Create or replace this user's pending code for this server.
	_, err = Pool.Exec(ctx, `
		INSERT INTO pending_links (
			code,
			discord_user_id,
			guild_id,
			expires_at
		)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (guild_id, discord_user_id)
		DO UPDATE SET
			code = EXCLUDED.code,
			expires_at = EXCLUDED.expires_at,
			created_at = NOW()
	`, code, discordUserID.String(), guildID.String(), expiresAt)

	if err != nil {
		return fmt.Errorf("failed to create pending link: %w", err)
	}

	return nil
}
