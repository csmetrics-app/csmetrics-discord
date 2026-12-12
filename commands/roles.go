package commands

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"csmetrics-discord/database"
	"csmetrics-discord/rolesync"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/omit"
)

var rolesCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "roles",
		Description: "Configure Premier and FACEIT rank roles.",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{Name: "action", Description: "enable, disable, primary, add, remove, or list", Required: true},
			discord.ApplicationCommandOptionString{Name: "system", Description: "premier or faceit"},
			discord.ApplicationCommandOptionString{Name: "min", Description: "Minimum Premier rating or FACEIT level"},
			discord.ApplicationCommandOptionString{Name: "max", Description: "Maximum Premier rating or FACEIT level"},
			discord.ApplicationCommandOptionString{Name: "role", Description: "Discord role ID or role mention"},
		},
		DefaultMemberPermissions: omit.NewPtr(discord.PermissionManageGuild),
		Contexts:                 []discord.InteractionContextType{discord.InteractionContextTypeGuild},
	},
	Handler: handleRoles,
}

func handleRoles(data discord.SlashCommandInteractionData, event *handler.CommandEvent) error {
	guildID := event.GuildID()
	if guildID == nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "This command can only be used in a server.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}
	member := event.Member()
	if member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return event.CreateMessage(discord.MessageCreate{
			Content: "You need the Manage Server permission to configure rank roles.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	ctx := event.Ctx
	if ctx == nil {
		ctx = context.Background()
	}

	action := strings.ToLower(strings.TrimSpace(data.String("action")))
	system := strings.ToLower(strings.TrimSpace(data.String("system")))
	switch action {
	case "enable", "disable":
		if system != "premier" && system != "faceit" {
			return roleUsage(event, "For enable or disable, set system to `premier` or `faceit`.")
		}
		enabled := action == "enable"
		if err := database.SetGuildRankSystemEnabled(ctx, *guildID, system, enabled); err != nil {
			return roleError(event, "Failed to update rank-role settings.")
		}
		settings, err := database.GetGuildRankSettings(ctx, *guildID)
		if err != nil {
			return roleError(event, "Settings were saved, but I couldn't reload them.")
		}
		if settings.PrimaryRankSystem == "" {
			settings.PrimaryRankSystem = "premier"
			_ = database.SetGuildPrimaryRankSystem(ctx, *guildID, "premier")
		}
		if enabled {
			if err := rolesync.EnsureGuildRoles(event.Client(), *guildID, settings.PremierRolesEnabled, settings.FaceitRolesEnabled, settings.PrimaryRankSystem); err != nil {
				return roleError(event, "Settings were saved, but rank-role setup failed: "+err.Error()+"\n\nCheck Server Settings → Roles. The bot needs Manage Roles, and its Discord-managed role must be above the CSMetrics role.")
			}
		}
		return roleReply(event, fmt.Sprintf("%s rank roles %s.", strings.ToUpper(system[:1])+system[1:], action+"d"))

	case "primary":
		if system != "premier" && system != "faceit" {
			return roleUsage(event, "For primary, set system to `premier` or `faceit`.")
		}
		if err := database.SetGuildPrimaryRankSystem(ctx, *guildID, system); err != nil {
			return roleError(event, "Failed to set the primary rank system.")
		}
		settings, err := database.GetGuildRankSettings(ctx, *guildID)
		if err == nil {
			if err := rolesync.EnsureGuildRoles(event.Client(), *guildID, settings.PremierRolesEnabled, settings.FaceitRolesEnabled, system); err != nil {
				return roleError(event, "Primary system was saved, but rank-role ordering failed: "+err.Error()+"\n\nCheck Server Settings → Roles. The bot needs Manage Roles, and its Discord-managed role must be above the CSMetrics role.")
			}
		}
		return roleReply(event, "Primary rank system set to **"+strings.ToUpper(system[:1])+system[1:]+"**.")

	case "add":
		if system != "premier" && system != "faceit" {
			return roleUsage(event, "For add, set system to `premier` or `faceit`.")
		}
		minValue, err := strconv.Atoi(strings.TrimSpace(data.String("min")))
		if err != nil {
			return roleUsage(event, "Provide a numeric `min` value.")
		}
		maxValue, err := strconv.Atoi(strings.TrimSpace(data.String("max")))
		if err != nil {
			return roleUsage(event, "Provide a numeric `max` value.")
		}
		roleID, ok := parseRoleID(data.String("role"))
		if !ok {
			return roleUsage(event, "Provide `role` as the numeric Discord role ID.")
		}
		if system == "faceit" && (minValue < 1 || maxValue > 10) {
			return roleUsage(event, "FACEIT level ranges must be between 1 and 10.")
		}
		if minValue < 0 || maxValue < minValue {
			return roleUsage(event, "The range must have a non-negative minimum and maximum greater than or equal to the minimum.")
		}
		if err := database.UpsertGuildRankRole(ctx, *guildID, system, minValue, maxValue, roleID); err != nil {
			return roleError(event, "Failed to save the rank-role range. Check that the range does not overlap an existing mapping.")
		}
		return roleReply(event, fmt.Sprintf("Saved %s range **%d to %d** as <@&%s>.", system, minValue, maxValue, roleID))

	case "remove":
		if system != "premier" && system != "faceit" {
			return roleUsage(event, "For remove, set system to `premier` or `faceit`.")
		}
		minValue, err := strconv.Atoi(strings.TrimSpace(data.String("min")))
		if err != nil {
			return roleUsage(event, "Provide the exact range's `min` value.")
		}
		maxValue, err := strconv.Atoi(strings.TrimSpace(data.String("max")))
		if err != nil {
			return roleUsage(event, "Provide the exact range's `max` value.")
		}
		if err := database.DeleteGuildRankRole(ctx, *guildID, system, minValue, maxValue); err != nil {
			return roleError(event, "Failed to remove the rank-role range.")
		}
		return roleReply(event, fmt.Sprintf("Removed %s range **%d to %d**.", system, minValue, maxValue))

	case "list":
		mappings, err := database.GetGuildRankRoles(ctx, *guildID)
		if err != nil {
			return roleError(event, "Failed to retrieve rank-role mappings.")
		}
		if len(mappings) == 0 {
			return roleReply(event, "No rank-role ranges are configured yet. Use `/roles action:add` to add one.")
		}
		var b strings.Builder
		b.WriteString("**Configured Rank Roles**\n")
		for _, mapping := range mappings {
			b.WriteString(fmt.Sprintf("\n%s **%d to %d**: <@&%s>", mapping.RankType, mapping.MinValue, mapping.MaxValue, mapping.RoleID))
		}
		return roleReply(event, b.String())

	default:
		return roleUsage(event, "Valid actions: `enable`, `disable`, `primary`, `add`, `remove`, `list`.")
	}
}

func parseRoleID(value string) (string, bool) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "<@&")
	value = strings.TrimSuffix(value, ">")
	if value == "" {
		return "", false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return value, true
}

func roleReply(event *handler.CommandEvent, content string) error {
	return event.CreateMessage(discord.MessageCreate{Content: content, Flags: discord.MessageFlagEphemeral})
}

func roleUsage(event *handler.CommandEvent, content string) error {
	return roleReply(event, content+"\n\nExamples:\n"+
		"`/roles action:enable system:premier`\n"+
		"`/roles action:add system:premier min:10000 max:14999 role:123456789012345678`\n"+
		"`/roles action:add system:faceit min:1 max:3 role:123456789012345678`\n"+
		"`/roles action:primary system:faceit`\n"+
		"`/roles action:list`")
}

func roleError(event *handler.CommandEvent, content string) error {
	return roleReply(event, content)
}
