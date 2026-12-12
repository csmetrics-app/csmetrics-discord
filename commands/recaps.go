package commands

import (
	"context"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/omit"
)

var recapCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "recap",
		Description: "Set the channel used for match recap messages.",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionChannel{
				Name:         "channel",
				Description:  "Text channel for match recaps",
				Required:     true,
				ChannelTypes: []discord.ChannelType{discord.ChannelTypeGuildText},
			},
		},
		DefaultMemberPermissions: omit.NewPtr(discord.PermissionManageGuild),
		Contexts:                 []discord.InteractionContextType{discord.InteractionContextTypeGuild},
	},
	Handler: handleRecaps,
}

func handleRecaps(data discord.SlashCommandInteractionData, event *handler.CommandEvent) error {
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
			Content: "You need the Manage Server permission to configure match recaps.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	channel := data.Channel("channel")
	if channel.Type != discord.ChannelTypeGuildText {
		return event.CreateMessage(discord.MessageCreate{
			Content: "Please select a standard text channel.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	required := discord.PermissionViewChannel | discord.PermissionSendMessages
	if !channel.AppPermissions.Has(required) {
		return event.CreateMessage(discord.MessageCreate{
			Content: "I need permission to view and send messages in that channel.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	ctx := event.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := database.SetMatchRecapChannel(ctx, *guildID, channel.ID); err != nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "Failed to save the recap channel. Please try again.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	return event.CreateMessage(discord.MessageCreate{
		Content: "Match recap channel configured: " + discord.ChannelMention(channel.ID),
		Flags:   discord.MessageFlagEphemeral,
	})
}
