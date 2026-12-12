package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

var helpCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "help",
		Description: "View available bot commands.",
		Contexts: []discord.InteractionContextType{
			discord.InteractionContextTypeGuild,
		},
	},
	Handler: handleHelp,
}

func handleHelp(
	_ discord.SlashCommandInteractionData,
	event *handler.CommandEvent,
) error {
	return event.CreateMessage(discord.MessageCreate{
		Content: "**CSMetrics Bot Commands**\n\n" +
			"**General Commands**\n" +
			"`/help` - Display this help message.\n" +
			"`/stats` - View player statistics. *(Coming soon)*\n\n" +
			"**Server Configuration**\n" +
			"`/setup` - Configure rank roles and match recaps. *(Requires Manage Server)*\n" +
			"`/config` - View the current server configuration.\n\n" +
			"**Account Linking**\n" +
			"`/link` - Link your globally verified Steam account to this server, or start verification.\n" +
			"`/unlink` - Disable your Steam link in this server. *(Coming soon)*",
	})
}
