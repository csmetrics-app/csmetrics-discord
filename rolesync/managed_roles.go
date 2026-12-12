package rolesync

import (
	"context"
	"fmt"
	"log"
	"sort"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
)

type defaultRankRole struct {
	min, max int
	name     string
	color    int
}

var premierDefaults = []defaultRankRole{
	{0, 4999, "Premier <5,000", 0xB9C8D8},
	{5000, 9999, "Premier 5,000 - 9,999", 0x89BCE7},
	{10000, 14999, "Premier 10,000 - 14,999", 0x687DEA},
	{15000, 19999, "Premier 15,000 - 19,999", 0xBE6BFE},
	{20000, 24999, "Premier 20,000 - 24,999", 0xE314F1},
	{25000, 29999, "Premier 25,000 - 29,999", 0xEC4A49},
	{30000, 100000, "Premier 30,000+", 0xFFD800},
}

var faceitDefaults = []defaultRankRole{
	{1, 1, "FACEIT Level 1", 0xEEEEEE},
	{2, 2, "FACEIT Level 2", 0x1CE400},
	{3, 3, "FACEIT Level 3", 0x1CE400},
	{4, 4, "FACEIT Level 4", 0xFFC800},
	{5, 5, "FACEIT Level 5", 0xFFC800},
	{6, 6, "FACEIT Level 6", 0xFFC800},
	{7, 7, "FACEIT Level 7", 0xFFC800},
	{8, 8, "FACEIT Level 8", 0xFF6309},
	{9, 9, "FACEIT Level 9", 0xFF6309},
	{10, 10, "FACEIT Level 10", 0xFE1F00},
}

// EnsureGuildRoles creates default rank mappings and missing Discord roles for
// enabled systems. Existing roles are never renamed or recolored.
func EnsureGuildRoles(client *bot.Client, guildID snowflake.ID, premierEnabled, faceitEnabled bool, primary string) error {
	ctx := context.Background()
	if !premierEnabled && !faceitEnabled {
		return nil
	}

	mappings, err := database.GetGuildRankRoles(ctx, guildID)
	if err != nil {
		return err
	}

	if premierEnabled {
		for _, def := range premierDefaults {
			if hasExactMapping(mappings, "premier", def.min, def.max) {
				continue
			}
			// A temporary numeric placeholder is replaced immediately after
			// Discord creates the corresponding role.
			if err := database.UpsertGuildRankRole(ctx, guildID, "premier", def.min, def.max, "0"); err != nil {
				return fmt.Errorf("seed Premier role range %d-%d: %w", def.min, def.max, err)
			}
		}
	}
	if faceitEnabled {
		for _, def := range faceitDefaults {
			if hasExactMapping(mappings, "faceit", def.min, def.max) {
				continue
			}
			if err := database.UpsertGuildRankRole(ctx, guildID, "faceit", def.min, def.max, "0"); err != nil {
				return fmt.Errorf("seed FACEIT role range %d: %w", def.min, err)
			}
		}
	}

	mappings, err = database.GetGuildRankRoles(ctx, guildID)
	if err != nil {
		return err
	}
	roles, err := client.Rest.GetRoles(guildID)
	if err != nil {
		return fmt.Errorf("get guild roles: %w", err)
	}
	existing := make(map[string]discord.Role, len(roles))
	for _, role := range roles {
		existing[role.ID.String()] = role
	}

	managed := make([]managedPosition, 0, len(mappings))
	for _, mapping := range mappings {
		if (mapping.RankType == "premier" && !premierEnabled) ||
			(mapping.RankType == "faceit" && !faceitEnabled) {
			continue
		}

		if role, ok := existing[mapping.RoleID]; ok {
			managed = append(managed, managedPosition{roleID: role.ID, rankType: mapping.RankType, min: mapping.MinValue, position: role.Position})
			continue
		}

		def := defaultForMapping(mapping)
		created, err := client.Rest.CreateRole(guildID, discord.RoleCreate{
			Name:  def.name,
			Color: def.color,
			Hoist: false,
		})
		if err != nil {
			return fmt.Errorf("create %s role for range %d-%d: %w", mapping.RankType, mapping.MinValue, mapping.MaxValue, explainPermissionError(err))
		}
		if err := database.UpsertGuildRankRole(ctx, guildID, mapping.RankType, mapping.MinValue, mapping.MaxValue, created.ID.String()); err != nil {
			return fmt.Errorf("save created role %s: %w", created.ID, err)
		}
		managed = append(managed, managedPosition{roleID: created.ID, rankType: mapping.RankType, min: mapping.MinValue, position: created.Position})
		log.Printf("Created missing %s rank role %q (%s) in guild %s", mapping.RankType, created.Name, created.ID, guildID)
	}

	if primary != "faceit" {
		primary = "premier"
	}
	if err := reorderManagedRoles(client, guildID, managed, primary); err != nil {
		return err
	}
	return nil
}

func hasExactMapping(mappings []database.GuildRankRole, system string, min, max int) bool {
	for _, mapping := range mappings {
		if mapping.RankType == system && mapping.MinValue == min && mapping.MaxValue == max {
			return true
		}
	}
	return false
}

func defaultForMapping(mapping database.GuildRankRole) defaultRankRole {
	defaults := premierDefaults
	if mapping.RankType == "faceit" {
		defaults = faceitDefaults
	}
	for _, def := range defaults {
		if def.min == mapping.MinValue && def.max == mapping.MaxValue {
			return def
		}
	}
	if mapping.RankType == "faceit" {
		return defaultRankRole{mapping.MinValue, mapping.MaxValue, fmt.Sprintf("FACEIT Level %d", mapping.MinValue), 0x5865F2}
	}
	if mapping.MaxValue >= 100000 {
		return defaultRankRole{mapping.MinValue, mapping.MaxValue, fmt.Sprintf("Premier %d+", mapping.MinValue), 0xF1C40F}
	}
	return defaultRankRole{
		mapping.MinValue,
		mapping.MaxValue,
		fmt.Sprintf("Premier %s - %s", comma(mapping.MinValue), comma(mapping.MaxValue)),
		0x5865F2,
	}
}

func comma(n int) string {
	s := fmt.Sprintf("%d", n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

type managedPosition struct {
	roleID   snowflake.ID
	rankType string
	min      int
	position int
}

func explainPermissionError(err error) error {
	return fmt.Errorf("%w. The bot needs Manage Roles on its Discord-managed integration role. Set this in the Discord Developer Portal under Installation → Default Install Settings → Guild Install → Permissions, then reinstall/update the bot authorization. Move the bot's managed role above all CSMetrics rank roles", err)
}

func reorderManagedRoles(client *bot.Client, guildID snowflake.ID, managed []managedPosition, primary string) error {
	if len(managed) == 0 {
		return nil
	}
	allRoles, err := client.Rest.GetRoles(guildID)
	if err != nil {
		return fmt.Errorf("refresh guild role hierarchy: %w", err)
	}
	botMember, err := client.Rest.GetMember(guildID, client.ID())
	if err != nil {
		return fmt.Errorf("inspect the bot's Discord-managed role: %w", err)
	}
	roleByID := make(map[snowflake.ID]discord.Role, len(allRoles))
	for _, role := range allRoles {
		roleByID[role.ID] = role
	}
	botRolePosition := 0
	for _, id := range botMember.RoleIDs {
		if role, ok := roleByID[id]; ok && role.Position > botRolePosition {
			botRolePosition = role.Position
		}
	}
	if botRolePosition == 0 {
		return fmt.Errorf("Discord did not assign a managed role to the bot in this server. Reauthorize the bot using an install URL that grants Manage Roles")
	}
	if botRolePosition <= len(managed) {
		return fmt.Errorf("the bot's highest role does not have enough room below it for %d rank roles. Move the bot's Discord-managed role higher in Server Settings → Roles", len(managed))
	}

	sort.Slice(managed, func(i, j int) bool {
		iPrimary := managed[i].rankType == primary
		jPrimary := managed[j].rankType == primary
		if iPrimary != jPrimary {
			return iPrimary
		}
		if managed[i].rankType != managed[j].rankType {
			return managed[i].rankType < managed[j].rankType
		}
		return managed[i].min > managed[j].min
	})

	updates := make([]discord.RolePositionUpdate, 0, len(managed))
	for i, role := range managed {
		position := botRolePosition - 1 - i
		p := position
		updates = append(updates, discord.RolePositionUpdate{ID: role.roleID, Position: &p})
	}
	if _, err := client.Rest.UpdateRolePositions(guildID, updates); err != nil {
		return fmt.Errorf("order rank roles beneath the bot's Discord-managed role: %w. Move the bot's managed role above all rank roles and grant it Manage Roles", err)
	}
	return nil
}
