package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"csmetrics-discord/commands"
	"csmetrics-discord/database"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"
)

var client *bot.Client

func initDiscord() *bot.Client {
	router, commandDefinitions := commands.Register()

	var err error

	client, err = disgo.New(
		os.Getenv("DISCORD_BOT_TOKEN"),
		bot.WithGatewayConfigOpts(
			gateway.WithIntents(
				gateway.IntentGuilds,
			),
		),
		bot.WithEventListenerFunc(onReady),
		bot.WithEventListenerFunc(onGuildJoin),
		bot.WithEventListenerFunc(onGuildReady),
		bot.WithEventListeners(router),
	)

	if err != nil {
		log.Printf("Error creating Discord client: %v", err)
		return nil
	}

	err = handler.SyncCommands(
		client,
		commandDefinitions,
		nil,
	)
	if err != nil {
		log.Printf("Error registering commands: %v", err)
		return nil
	}

	if err := client.OpenGateway(context.Background()); err != nil {
		log.Printf("Error connecting to Discord: %v", err)
		return nil
	}

	return client
}

func onReady(event *events.Ready) {
	log.Printf("Connected to Discord as %s", client.ID())
}

func onGuildJoin(event *events.GuildJoin) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := database.RegisterGuild(ctx, event.GuildID); err != nil {
		log.Printf("Failed to register new guild %s: %v", event.GuildID, err)
		return
	}

	log.Printf("Joined guild: %s", event.GuildID)
}

func onGuildReady(event *events.GuildReady) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := database.RegisterGuild(ctx, event.GuildID); err != nil {
		log.Printf("Failed to sync guild %s: %v", event.GuildID, err)
		return
	}

	log.Printf("Guild ready: %s", event.GuildID)
}

func notifyDiscordLink(
	ctx context.Context,
	discordUserID string,
	guildID string,
) error {
	if client == nil {
		return fmt.Errorf("Discord client is not initialized")
	}

	userID, err := snowflake.Parse(discordUserID)
	if err != nil {
		return fmt.Errorf("invalid Discord user ID: %w", err)
	}

	guildSnowflake, err := snowflake.Parse(guildID)
	if err != nil {
		return fmt.Errorf("invalid guild ID: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	dm, err := client.Rest.CreateDMChannel(userID)
	if err != nil {
		return fmt.Errorf("failed to create DM channel: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	_, err = client.Rest.CreateMessage(
		dm.ID(),
		discord.MessageCreate{
			Content: fmt.Sprintf(
				"**Steam Account Linked Successfully**\n\n"+
					"Your Steam account has been successfully linked to your Discord account.\n\n"+
					"You can now use CS Metrics features in the server where you generated your linking code.\n\n"+
					"Server ID: `%s`",
				guildSnowflake,
			),
		},
	)
	if err != nil {
		return fmt.Errorf("failed to send confirmation DM: %w", err)
	}

	log.Printf(
		"Sent account linking confirmation to Discord user %s",
		discordUserID,
	)

	return nil
}
