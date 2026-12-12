package commands

import (
	"context"
	"strings"
	"time"

	"csmetrics-discord/database"
	"csmetrics-discord/recap"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/omit"
)

var resendCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "resend",
		Description: "Resend a match recap to this server.",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{
				Name:        "match_uuid",
				Description: "The UUID of the match to resend.",
				Required:    true,
			},
		},
		DefaultMemberPermissions: omit.NewPtr(discord.PermissionAdministrator),
		Contexts: []discord.InteractionContextType{
			discord.InteractionContextTypeGuild,
		},
	},
	Handler: handleRecapResend,
}

func handleRecapResend(
	data discord.SlashCommandInteractionData,
	event *handler.CommandEvent,
) error {
	guildID := event.GuildID()
	if guildID == nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "This command can only be used in a server.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	member := event.Member()
	if member == nil || !member.Permissions.Has(discord.PermissionAdministrator) {
		return event.CreateMessage(discord.MessageCreate{
			Content: "You need Administrator permission to use this command.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	matchUUID := strings.TrimSpace(data.String("match_uuid"))
	if matchUUID == "" {
		return event.CreateMessage(discord.MessageCreate{
			Content: "You must provide a match UUID.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	ctx := event.Ctx
	if ctx == nil {
		ctx = context.Background()
	}

	resetCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if err := database.ResetMatchRecapForGuild(
		resetCtx,
		guildID.String(),
		matchUUID,
	); err != nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "Failed to reset match recap: " + err.Error(),
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	if !recap.RequestMatchProcessing(matchUUID) {
		return event.CreateMessage(discord.MessageCreate{
			Content: "The recap was reset, but the worker queue is full. It will be picked up during the next scheduled poll.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	return event.CreateMessage(discord.MessageCreate{
		Content: "Match recap reset and queued for immediate resend:\n`" + matchUUID + "`",
		Flags:   discord.MessageFlagEphemeral,
	})
}
