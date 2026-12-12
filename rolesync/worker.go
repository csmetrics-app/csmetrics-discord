package rolesync

import (
	"context"
	"fmt"
	"log"
	"time"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/snowflake/v2"
)

const syncInterval = 30 * time.Minute

// StartWorker performs one synchronization on startup, then repeats every
// 30 minutes for all linked members in guilds with rank roles enabled.
func StartWorker(client *bot.Client) {
	log.Printf("Rank-role synchronization worker started (interval: %s)", syncInterval)
	syncAll(client)

	ticker := time.NewTicker(syncInterval)
	defer ticker.Stop()

	for range ticker.C {
		syncAll(client)
	}
}

func syncAll(client *bot.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	guilds, err := database.GetRankRoleGuilds(ctx)
	if err != nil {
		log.Printf("Rank-role sync: failed to load configured guilds: %v", err)
		return
	}
	for _, guild := range guilds {
		guildID, parseErr := snowflake.Parse(guild.GuildID)
		if parseErr != nil {
			log.Printf("Rank-role sync: invalid guild ID %q: %v", guild.GuildID, parseErr)
			continue
		}
		if err := EnsureGuildRoles(client, guildID, guild.PremierEnabled, guild.FaceitEnabled, guild.PrimaryRankSystem); err != nil {
			log.Printf("Rank-role sync: failed to ensure roles for guild %s: %v. A server administrator should run /setup and follow the permission instructions", guild.GuildID, err)
		}
	}

	targets, err := database.GetRankSyncTargets(ctx)
	if err != nil {
		log.Printf("Rank-role sync: failed to load linked members: %v", err)
		return
	}
	if len(targets) == 0 {
		log.Printf("Rank-role sync: no linked members in guilds with rank roles enabled")
		return
	}

	steamIDs := make([]string, 0, len(targets))
	seenSteamIDs := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if _, exists := seenSteamIDs[target.SteamID]; exists {
			continue
		}
		seenSteamIDs[target.SteamID] = struct{}{}
		steamIDs = append(steamIDs, target.SteamID)
	}

	ranks, err := database.GetLatestPlayerRanks(ctx, steamIDs)
	if err != nil {
		log.Printf("Rank-role sync: failed to load current ranks: %v", err)
		return
	}

	mappingsByGuild := make(map[string][]database.GuildRankRole)
	mappingErrors := make(map[string]bool)
	for _, target := range targets {
		if _, loaded := mappingsByGuild[target.GuildID]; loaded || mappingErrors[target.GuildID] {
			continue
		}
		guildID, err := snowflake.Parse(target.GuildID)
		if err != nil {
			log.Printf("Rank-role sync: invalid guild ID %q: %v", target.GuildID, err)
			mappingErrors[target.GuildID] = true
			continue
		}
		mappings, err := database.GetGuildRankRoles(ctx, guildID)
		if err != nil {
			log.Printf("Rank-role sync: failed to load role mappings for guild %s: %v", target.GuildID, err)
			mappingErrors[target.GuildID] = true
			continue
		}
		mappingsByGuild[target.GuildID] = mappings
	}

	var processed, failed int
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		if mappingErrors[target.GuildID] {
			failed++
			continue
		}
		if err := syncMember(client, target, mappingsByGuild[target.GuildID], ranks[target.SteamID]); err != nil {
			failed++
			log.Printf(
				"Rank-role sync: failed for guild %s, Discord user %s, Steam account %s: %v",
				target.GuildID, target.DiscordUserID, target.SteamID, err,
			)
			continue
		}
		processed++
	}

	log.Printf("Rank-role sync completed: %d members processed, %d failed", processed, failed)
}

func syncMember(
	client *bot.Client,
	target database.RankSyncTarget,
	mappings []database.GuildRankRole,
	currentRanks map[string]int,
) error {
	guildID, err := snowflake.Parse(target.GuildID)
	if err != nil {
		return err
	}
	userID, err := snowflake.Parse(target.DiscordUserID)
	if err != nil {
		return err
	}

	// A rank is considered known only when the website has a current record.
	// If data is missing, leave that system's existing Discord roles alone.
	systemEnabled := map[string]bool{
		"premier": target.PremierRolesEnabled,
		"faceit":  target.FaceitRolesEnabled,
	}
	systemHasRank := map[string]bool{
		"premier": target.PremierRolesEnabled && hasRank(currentRanks, "premier"),
		"faceit":  target.FaceitRolesEnabled && hasRank(currentRanks, "faceit"),
	}

	managedRoleIDs := make(map[string]struct{})
	desiredRoleIDs := make(map[string]snowflake.ID)
	for _, mapping := range mappings {
		if !systemEnabled[mapping.RankType] {
			continue
		}

		roleID, err := snowflake.Parse(mapping.RoleID)
		if err != nil {
			return fmt.Errorf("invalid configured %s role ID %q: %w", mapping.RankType, mapping.RoleID, err)
		}
		managedRoleIDs[mapping.RoleID] = struct{}{}

		if !systemHasRank[mapping.RankType] {
			continue
		}
		rankValue := currentRanks[mapping.RankType]
		if rankValue >= mapping.MinValue && rankValue <= mapping.MaxValue {
			desiredRoleIDs[mapping.RoleID] = roleID
		}
	}

	// No configured roles or no current rank data for either enabled system.
	if len(managedRoleIDs) == 0 || (!systemHasRank["premier"] && !systemHasRank["faceit"]) {
		return nil
	}

	member, err := client.Rest.GetMember(guildID, userID)
	if err != nil {
		// The linked Discord account may have left the server. Do not treat
		// that as a synchronization failure requiring repeated role changes.
		return fmt.Errorf("fetch Discord member: %w", err)
	}

	currentRoleIDs := make(map[string]struct{}, len(member.RoleIDs))
	for _, roleID := range member.RoleIDs {
		currentRoleIDs[roleID.String()] = struct{}{}
	}

	// Remove outdated managed roles only for systems whose current rank is
	// known. Roles from unrelated systems and unrelated server roles remain.
	for roleID := range managedRoleIDs {
		if _, currentlyAssigned := currentRoleIDs[roleID]; !currentlyAssigned {
			continue
		}
		if _, stillDesired := desiredRoleIDs[roleID]; stillDesired {
			continue
		}

		roleBelongsToKnownSystem := false
		for _, mapping := range mappings {
			if mapping.RoleID == roleID && systemHasRank[mapping.RankType] {
				roleBelongsToKnownSystem = true
				break
			}
		}
		if !roleBelongsToKnownSystem {
			continue
		}

		parsedRoleID, err := snowflake.Parse(roleID)
		if err != nil {
			return fmt.Errorf("parse managed role ID %q: %w", roleID, err)
		}
		if err := client.Rest.RemoveMemberRole(guildID, userID, parsedRoleID); err != nil {
			return fmt.Errorf("remove outdated role %s: %w", roleID, err)
		}
		delete(currentRoleIDs, roleID)
	}

	for roleID, parsedRoleID := range desiredRoleIDs {
		if _, alreadyAssigned := currentRoleIDs[roleID]; alreadyAssigned {
			continue
		}
		if err := client.Rest.AddMemberRole(guildID, userID, parsedRoleID); err != nil {
			return fmt.Errorf("add rank role %s: %w", roleID, err)
		}
		currentRoleIDs[roleID] = struct{}{}
	}

	return nil
}

func hasRank(ranks map[string]int, rankType string) bool {
	if ranks == nil {
		return false
	}
	value, exists := ranks[rankType]
	if !exists {
		return false
	}
	if rankType == "faceit" {
		return value >= 1 && value <= 10
	}
	return value > 0
}
