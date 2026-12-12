package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

var pingCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "ping",
		Description: "Check whether the bot is responding.",
	},
	Handler: handlePing,
}

func handlePing(
	_ discord.SlashCommandInteractionData,
	event *handler.CommandEvent,
) error {
	return event.CreateMessage(discord.MessageCreate{
		Content: "Pong!",
	})
}
