package commands

import (
	"context"
	"strings"

	"csmetrics-discord/database"
	"csmetrics-discord/rolesync"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/omit"
)

var setupCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "setup",
		Description: "Configure CSMetrics rank roles and match recaps for this server.",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionBool{Name: "premier", Description: "Enable or disable Premier rank roles"},
			discord.ApplicationCommandOptionBool{Name: "faceit", Description: "Enable or disable FACEIT rank roles"},
			discord.ApplicationCommandOptionString{
				Name: "primary", Description: "Primary rank system",
				Choices: []discord.ApplicationCommandOptionChoiceString{
					{Name: "Premier", Value: "premier"},
					{Name: "FACEIT", Value: "faceit"},
				},
			},
			discord.ApplicationCommandOptionBool{Name: "recaps", Description: "Enable or disable match recap messages"},
			discord.ApplicationCommandOptionChannel{
				Name: "channel", Description: "Text channel for match recaps",
				ChannelTypes: []discord.ChannelType{discord.ChannelTypeGuildText},
			},
		},
		DefaultMemberPermissions: omit.NewPtr(discord.PermissionManageGuild),
		Contexts:                 []discord.InteractionContextType{discord.InteractionContextTypeGuild},
	},
	Handler: handleSetup,
}

func handleSetup(data discord.SlashCommandInteractionData, event *handler.CommandEvent) error {
	guildID := event.GuildID()
	if guildID == nil {
		return event.CreateMessage(discord.MessageCreate{Content: "This command can only be used in a server.", Flags: discord.MessageFlagEphemeral})
	}
	member := event.Member()
	if member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return event.CreateMessage(discord.MessageCreate{Content: "You need the Manage Server permission to configure this server.", Flags: discord.MessageFlagEphemeral})
	}

	// Role creation can require many Discord API requests. Acknowledge the
	// interaction before doing any configuration work to avoid Discord's
	// three-second interaction deadline.
	if err := event.DeferCreateMessage(true); err != nil {
		return err
	}

	ctx := event.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := database.RegisterGuild(ctx, *guildID); err != nil {
		return setupError(event, "Failed to initialize this server's configuration.")
	}

	premier, hasPremier := data.OptBool("premier")
	faceit, hasFaceit := data.OptBool("faceit")
	recaps, hasRecaps := data.OptBool("recaps")
	primary, hasPrimary := data.OptString("primary")
	channel, hasChannel := data.OptChannel("channel")

	// With no options, /setup acts as the configuration overview.
	if !hasPremier && !hasFaceit && !hasRecaps && !hasPrimary && !hasChannel {
		return showSetupMenu(event, ctx, *guildID)
	}

	if hasChannel {
		if channel.Type != discord.ChannelTypeGuildText {
			return setupError(event, "Select a standard text channel for match recaps.")
		}
		required := discord.PermissionViewChannel | discord.PermissionSendMessages
		if !channel.AppPermissions.Has(required) {
			return setupError(event, "I need permission to view and send messages in that channel.")
		}
	}
	if hasRecaps && recaps && !hasChannel {
		current, err := database.GetMatchRecapChannel(ctx, *guildID)
		if err != nil {
			return setupError(event, "Failed to read the current recap channel.")
		}
		if current == "" {
			return setupError(event, "Select a `channel` when enabling match recaps.")
		}
	}

	if hasPrimary {
		primary = strings.ToLower(strings.TrimSpace(primary))
		if primary != "premier" && primary != "faceit" {
			return setupError(event, "Primary must be `premier` or `faceit`.")
		}
		if err := database.SetGuildPrimaryRankSystem(ctx, *guildID, primary); err != nil {
			return setupError(event, "Failed to save the primary rank system.")
		}
	}

	if hasPremier {
		if err := database.SetGuildRankSystemEnabled(ctx, *guildID, "premier", premier); err != nil {
			return setupError(event, "Failed to update Premier rank roles.")
		}
	}
	if hasFaceit {
		if err := database.SetGuildRankSystemEnabled(ctx, *guildID, "faceit", faceit); err != nil {
			return setupError(event, "Failed to update FACEIT rank roles.")
		}
	}

	if hasChannel {
		if err := database.SetMatchRecapChannel(ctx, *guildID, channel.ID); err != nil {
			return setupError(event, "Failed to save the match recap channel.")
		}
	}
	if hasRecaps && !recaps {
		if err := database.ClearMatchRecapChannel(ctx, *guildID); err != nil {
			return setupError(event, "Failed to disable match recaps.")
		}
	}

	settings, err := database.GetGuildRankSettings(ctx, *guildID)
	if err != nil {
		return setupError(event, "Failed to load the updated rank-role settings.")
	}
	if settings.PrimaryRankSystem == "" {
		settings.PrimaryRankSystem = "premier"
		if err := database.SetGuildPrimaryRankSystem(ctx, *guildID, "premier"); err != nil {
			return setupError(event, "Failed to set Premier as the default primary rank system.")
		}
	}

	if settings.PremierRolesEnabled || settings.FaceitRolesEnabled {
		if err := rolesync.EnsureGuildRoles(event.Client(), *guildID, settings.PremierRolesEnabled, settings.FaceitRolesEnabled, settings.PrimaryRankSystem); err != nil {
			return setupError(event, "Settings were saved, but rank-role setup could not finish.\n\n"+err.Error()+"\n\nThe bot's Discord-managed role needs Manage Roles and must be positioned above the CSMetrics rank roles. Configure its default permissions in the Discord Developer Portal under Installation → Default Install Settings → Guild Install.")
		}
	}
	return showSetupMenu(event, ctx, *guildID)
}

func setupError(event *handler.CommandEvent, message string) error {
	_, err := event.UpdateInteractionResponse(discord.MessageUpdate{Content: &message})
	return err
}

func enabledLabel(enabled bool) string {
	if enabled {
		return "Enabled"
	}
	return "Disabled"
}
