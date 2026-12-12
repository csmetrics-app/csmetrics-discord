package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

var statsCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "stats",
		Description: "View player statistics.",
	},
	Handler: handleStats,
}

func handleStats(
	_ discord.SlashCommandInteractionData,
	event *handler.CommandEvent,
) error {
	return event.CreateMessage(discord.MessageCreate{
		Content: "Stats command is not implemented yet.",
	})
}
