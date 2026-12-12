package commands

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

type Command struct {
	Definition discord.SlashCommandCreate
	Handler    handler.SlashCommandHandler
}

var Registry = []Command{
	helpCommand,
	statsCommand,
	setupCommand,
	configCommand,
	linkCommand,
	resendCommand,
}

func Register() (*handler.Mux, []discord.ApplicationCommandCreate) {
	router := handler.New()
	definitions := make([]discord.ApplicationCommandCreate, 0, len(Registry))

	for _, command := range Registry {
		definitions = append(definitions, command.Definition)
		router.SlashCommand("/"+command.Definition.Name, command.Handler)
	}
	registerSetupComponents(router)

	return router, definitions
}
