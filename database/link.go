package database

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidLinkCode   = errors.New("invalid or expired linking code")
	ErrSteamAccountOwned = errors.New("Steam account is linked to another Discord user")
)

var ErrNoGlobalSteamLink = errors.New("no Steam account is linked to this Discord user")

// LinkExistingSteamAccountToGuild enables a user's already-verified global
// Steam account in the current Discord server. The Discord interaction proves
// the caller's Discord identity; steam_accounts proves the existing ownership.
func LinkExistingSteamAccountToGuild(
	ctx context.Context,
	discordUserID string,
	guildID string,
) (steamID string, alreadyLinked bool, err error) {
	tx, err := Pool.Begin(ctx)
	if err != nil {
		return "", false, fmt.Errorf("begin existing account link: %w", err)
	}
	defer tx.Rollback(ctx)

	var steamIDInt int64
	err = tx.QueryRow(ctx, `
        SELECT steam_id
        FROM steam_accounts
        WHERE discord_user_id = $1
        ORDER BY created_at DESC
        LIMIT 1
        FOR SHARE
    `, discordUserID).Scan(&steamIDInt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, ErrNoGlobalSteamLink
	}
	if err != nil {
		return "", false, fmt.Errorf("find globally linked Steam account: %w", err)
	}

	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM guild_steam_accounts
			WHERE guild_id = $1 AND steam_id = $2
		)
	`, guildID, steamIDInt).Scan(&alreadyLinked); err != nil {
		return "", false, fmt.Errorf("check existing guild account link: %w", err)
	}

	_, err = tx.Exec(ctx, `
        INSERT INTO guild_steam_accounts (guild_id, discord_user_id, steam_id)
        VALUES ($1, $2, $3)
        ON CONFLICT (guild_id, steam_id)
        DO UPDATE SET discord_user_id = EXCLUDED.discord_user_id
    `, guildID, discordUserID, steamIDInt)
	if err != nil {
		return "", false, fmt.Errorf("enable Steam account in guild: %w", err)
	}

	// Keep the member's selected account aligned with the server association.
	_, err = tx.Exec(ctx, `
        INSERT INTO guild_members (guild_id, discord_user_id, primary_steam_id)
        VALUES ($1, $2, $3)
        ON CONFLICT (guild_id, discord_user_id)
        DO UPDATE SET primary_steam_id = EXCLUDED.primary_steam_id
    `, guildID, discordUserID, steamIDInt)
	if err != nil {
		return "", false, fmt.Errorf("set primary Steam account for guild: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", false, fmt.Errorf("commit existing account link: %w", err)
	}

	return strconv.FormatInt(steamIDInt, 10), alreadyLinked, nil
}

// DisableSteamAccountInGuild removes the user's server-specific opt-in while
// preserving their global Steam-to-Discord link and other server associations.
func DisableSteamAccountInGuild(
	ctx context.Context,
	discordUserID string,
	guildID string,
) (bool, error) {
	tx, err := Pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin guild unlink: %w", err)
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
        DELETE FROM guild_steam_accounts
        WHERE guild_id = $1 AND discord_user_id = $2
    `, guildID, discordUserID)
	if err != nil {
		return false, fmt.Errorf("disable Steam account in guild: %w", err)
	}

	_, err = tx.Exec(ctx, `
        UPDATE guild_members
        SET primary_steam_id = NULL
        WHERE guild_id = $1 AND discord_user_id = $2
    `, guildID, discordUserID)
	if err != nil {
		return false, fmt.Errorf("clear guild primary Steam account: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit guild unlink: %w", err)
	}

	return tag.RowsAffected() > 0, nil
}

func RedeemPendingLink(
	ctx context.Context,
	codeHash string,
	steamID string,
) (string, string, error) {
	steamIDInt, err := strconv.ParseInt(steamID, 10, 64)
	if err != nil || len(steamID) != 17 {
		return "", "", fmt.Errorf("invalid Steam ID")
	}

	tx, err := Pool.Begin(ctx)
	if err != nil {
		return "", "", fmt.Errorf("failed to begin linking transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var discordUserID string
	var guildID string

	err = tx.QueryRow(ctx, `
		SELECT discord_user_id, guild_id
		FROM pending_links
		WHERE code = $1
		  AND expires_at > NOW()
		FOR UPDATE
	`, codeHash).Scan(&discordUserID, &guildID)

	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrInvalidLinkCode
	}
	if err != nil {
		return "", "", fmt.Errorf("failed to retrieve pending link: %w", err)
	}

	var existingDiscordUserID string

	err = tx.QueryRow(ctx, `
		SELECT discord_user_id
		FROM steam_accounts
		WHERE steam_id = $1
	`, steamIDInt).Scan(&existingDiscordUserID)

	if err == nil && existingDiscordUserID != discordUserID {
		return "", "", ErrSteamAccountOwned
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", "", fmt.Errorf("failed to check Steam account ownership: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO steam_accounts (steam_id, discord_user_id)
		VALUES ($1, $2)
		ON CONFLICT (steam_id) DO NOTHING
	`, steamIDInt, discordUserID)

	if err != nil {
		return "", "", fmt.Errorf("failed to register Steam account: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO guild_steam_accounts (
			guild_id,
			discord_user_id,
			steam_id
		)
		VALUES ($1, $2, $3)
		ON CONFLICT (guild_id, steam_id)
		DO UPDATE SET discord_user_id = EXCLUDED.discord_user_id
	`, guildID, discordUserID, steamIDInt)

	if err != nil {
		return "", "", fmt.Errorf("failed to associate Steam account with guild: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO guild_members (
			guild_id,
			discord_user_id,
			primary_steam_id
		)
		VALUES ($1, $2, $3)
		ON CONFLICT (guild_id, discord_user_id)
		DO UPDATE SET primary_steam_id = EXCLUDED.primary_steam_id
	`, guildID, discordUserID, steamIDInt)

	if err != nil {
		return "", "", fmt.Errorf("failed to register guild member: %w", err)
	}

	_, err = tx.Exec(ctx, `
		DELETE FROM pending_links
		WHERE code = $1
	`, codeHash)

	if err != nil {
		return "", "", fmt.Errorf("failed to consume linking code: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", fmt.Errorf("failed to commit linking transaction: %w", err)
	}

	return discordUserID, guildID, nil
}
