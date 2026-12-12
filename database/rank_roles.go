package database

import (
	"context"
	"fmt"

	"github.com/disgoorg/snowflake/v2"
)

type GuildRankSettings struct {
	PremierRolesEnabled bool
	FaceitRolesEnabled  bool
	PrimaryRankSystem   string
}

type GuildRankRole struct {
	RankType string
	MinValue int
	MaxValue int
	RoleID   string
}

func GetGuildRankSettings(ctx context.Context, guildID snowflake.ID) (GuildRankSettings, error) {
	var settings GuildRankSettings
	err := Pool.QueryRow(ctx, `
		SELECT premier_roles_enabled, faceit_roles_enabled,
		       COALESCE(primary_rank_system, '')
		FROM guilds
		WHERE guild_id = $1
	`, guildID.String()).Scan(
		&settings.PremierRolesEnabled,
		&settings.FaceitRolesEnabled,
		&settings.PrimaryRankSystem,
	)
	if err != nil {
		return GuildRankSettings{}, fmt.Errorf("get guild rank settings: %w", err)
	}
	return settings, nil
}

func SetGuildRankSystemEnabled(ctx context.Context, guildID snowflake.ID, system string, enabled bool) error {
	column := ""
	switch system {
	case "premier":
		column = "premier_roles_enabled"
	case "faceit":
		column = "faceit_roles_enabled"
	default:
		return fmt.Errorf("unsupported rank system %q", system)
	}

	_, err := Pool.Exec(ctx, `
		INSERT INTO guilds (guild_id)
		VALUES ($1)
		ON CONFLICT (guild_id) DO NOTHING
	`, guildID.String())
	if err != nil {
		return fmt.Errorf("ensure guild exists: %w", err)
	}

	_, err = Pool.Exec(ctx, `
		UPDATE guilds
		SET `+column+` = $2, updated_at = NOW()
		WHERE guild_id = $1
	`, guildID.String(), enabled)
	if err != nil {
		return fmt.Errorf("set %s rank roles enabled: %w", system, err)
	}
	return nil
}

func SetGuildPrimaryRankSystem(ctx context.Context, guildID snowflake.ID, system string) error {
	if system != "premier" && system != "faceit" {
		return fmt.Errorf("unsupported primary rank system %q", system)
	}
	_, err := Pool.Exec(ctx, `
		INSERT INTO guilds (guild_id, primary_rank_system)
		VALUES ($1, $2)
		ON CONFLICT (guild_id)
		DO UPDATE SET primary_rank_system = EXCLUDED.primary_rank_system,
		              updated_at = NOW()
	`, guildID.String(), system)
	if err != nil {
		return fmt.Errorf("set primary rank system: %w", err)
	}
	return nil
}

func UpsertGuildRankRole(ctx context.Context, guildID snowflake.ID, rankType string, minValue, maxValue int, roleID string) error {
	if rankType != "premier" && rankType != "faceit" {
		return fmt.Errorf("unsupported rank type %q", rankType)
	}
	if minValue < 0 || maxValue < minValue {
		return fmt.Errorf("invalid rank range")
	}
	if rankType == "faceit" && (minValue < 1 || maxValue > 10) {
		return fmt.Errorf("FACEIT levels must be between 1 and 10")
	}

	dbRankType := rankType
	if rankType == "faceit" {
		dbRankType = "faceit_level"
	}

	tx, err := Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin rank-role update: %w", err)
	}
	defer tx.Rollback(ctx)

	var overlap bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM guild_rank_roles
			WHERE guild_id = $1
			  AND rank_type = $2
			  AND min_value <= $4
			  AND max_value >= $3
			  AND NOT (min_value = $3 AND max_value = $4)
		)
	`, guildID.String(), dbRankType, minValue, maxValue).Scan(&overlap)
	if err != nil {
		return fmt.Errorf("check overlapping rank ranges: %w", err)
	}
	if overlap {
		return fmt.Errorf("rank range overlaps an existing mapping")
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO guild_rank_roles (guild_id, rank_type, min_value, max_value, role_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (guild_id, rank_type, min_value, max_value)
		DO UPDATE SET role_id = EXCLUDED.role_id
	`, guildID.String(), dbRankType, minValue, maxValue, roleID)
	if err != nil {
		return fmt.Errorf("save rank-role mapping: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit rank-role mapping: %w", err)
	}
	return nil
}

func DeleteGuildRankRole(ctx context.Context, guildID snowflake.ID, rankType string, minValue, maxValue int) error {
	dbRankType := rankType
	if rankType == "faceit" {
		dbRankType = "faceit_level"
	}
	_, err := Pool.Exec(ctx, `
		DELETE FROM guild_rank_roles
		WHERE guild_id = $1 AND rank_type = $2
		  AND min_value = $3 AND max_value = $4
	`, guildID.String(), dbRankType, minValue, maxValue)
	if err != nil {
		return fmt.Errorf("delete rank-role mapping: %w", err)
	}
	return nil
}

func GetGuildRankRoles(ctx context.Context, guildID snowflake.ID) ([]GuildRankRole, error) {
	rows, err := Pool.Query(ctx, `
		SELECT rank_type, min_value, max_value, role_id
		FROM guild_rank_roles
		WHERE guild_id = $1
		ORDER BY rank_type, min_value
	`, guildID.String())
	if err != nil {
		return nil, fmt.Errorf("query rank-role mappings: %w", err)
	}
	defer rows.Close()

	var mappings []GuildRankRole
	for rows.Next() {
		var mapping GuildRankRole
		if err := rows.Scan(&mapping.RankType, &mapping.MinValue, &mapping.MaxValue, &mapping.RoleID); err != nil {
			return nil, fmt.Errorf("scan rank-role mapping: %w", err)
		}
		if mapping.RankType == "faceit_level" {
			mapping.RankType = "faceit"
		}
		mappings = append(mappings, mapping)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rank-role mappings: %w", err)
	}
	return mappings, nil
}
