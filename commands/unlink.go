package commands

import (
	"context"
	"time"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

var unlinkCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "unlink",
		Description: "Disable your linked Steam account in this server.",
		Contexts: []discord.InteractionContextType{
			discord.InteractionContextTypeGuild,
		},
	},
	Handler: handleUnlink,
}

func handleUnlink(
	_ discord.SlashCommandInteractionData,
	event *handler.CommandEvent,
) error {
	guildID := event.GuildID()
	if guildID == nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "This command can only be used in a server.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	ctx := event.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	disabled, err := database.DisableSteamAccountInGuild(
		ctx,
		event.User().ID.String(),
		guildID.String(),
	)
	if err != nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "Failed to disable your Steam link in this server. Please try again.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	message := "Your Steam account is no longer linked in this server. Your global CSMetrics link and links in other servers are unchanged."
	if !disabled {
		message = "You do not currently have an active Steam link in this server. Your global CSMetrics link is unchanged."
	}

	return event.CreateMessage(discord.MessageCreate{
		Content: message,
		Flags:   discord.MessageFlagEphemeral,
	})
}
