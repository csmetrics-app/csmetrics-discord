package recap

import (
	"fmt"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
)

func sendMatchRecap(
	client *bot.Client,
	channelID string,
	embed discord.Embed,
) error {
	if client == nil {
		return fmt.Errorf("Discord client is not initialized")
	}

	channel, err := snowflake.Parse(channelID)
	if err != nil {
		return fmt.Errorf("invalid recap channel ID %q: %w", channelID, err)
	}

	_, err = client.Rest.CreateMessage(
		channel,
		discord.MessageCreate{
			Embeds: []discord.Embed{embed},
		},
	)
	if err != nil {
		return fmt.Errorf("send match recap to channel %s: %w", channelID, err)
	}

	return nil
}
