package commands

import (
	"context"
	"fmt"
	"strings"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

var configCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "config",
		Description: "View this server's current CSMetrics configuration.",
		Contexts:    []discord.InteractionContextType{discord.InteractionContextTypeGuild},
	},
	Handler: handleConfig,
}

func handleConfig(_ discord.SlashCommandInteractionData, event *handler.CommandEvent) error {
	guildID := event.GuildID()
	if guildID == nil {
		return event.CreateMessage(discord.MessageCreate{Content: "This command can only be used in a server.", Flags: discord.MessageFlagEphemeral})
	}
	ctx := event.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	channelID, err := database.GetMatchRecapChannel(ctx, *guildID)
	if err != nil {
		return configError(event)
	}
	settings, err := database.GetGuildRankSettings(ctx, *guildID)
	if err != nil {
		return configError(event)
	}
	mappings, err := database.GetGuildRankRoles(ctx, *guildID)
	if err != nil {
		return configError(event)
	}
	if settings.PrimaryRankSystem == "" {
		settings.PrimaryRankSystem = "premier"
	}
	recap := "Disabled"
	if channelID != "" {
		recap = "<#" + channelID + ">"
	}
	var b strings.Builder
	b.WriteString("**CSMetrics Server Configuration**\n\n")
	b.WriteString(fmt.Sprintf("**Match recaps:** %s\n", recap))
	b.WriteString(fmt.Sprintf("**Premier rank roles:** %s\n", enabledLabel(settings.PremierRolesEnabled)))
	b.WriteString(fmt.Sprintf("**FACEIT rank roles:** %s\n", enabledLabel(settings.FaceitRolesEnabled)))
	b.WriteString(fmt.Sprintf("**Primary rank system:** %s\n", settings.PrimaryRankSystem))
	if len(mappings) > 0 {
		b.WriteString("\n**Configured rank roles**")
		for _, mapping := range mappings {
			b.WriteString(fmt.Sprintf("\n%s **%d to %d:** <@&%s>", mapping.RankType, mapping.MinValue, mapping.MaxValue, mapping.RoleID))
		}
	}
	b.WriteString("\n\nUse `/setup` to change rank-role settings or the match recap channel.")
	return event.CreateMessage(discord.MessageCreate{Content: b.String(), Flags: discord.MessageFlagEphemeral})
}

func configError(event *handler.CommandEvent) error {
	return event.CreateMessage(discord.MessageCreate{Content: "Failed to retrieve the server configuration.", Flags: discord.MessageFlagEphemeral})
}
