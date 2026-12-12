package commands

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

var linkCodeEncoding = base32.NewEncoding(
	"ABCDEFGHJKLMNPQRSTUVWXYZ23456789",
).WithPadding(base32.NoPadding)

var linkCommand = Command{
	Definition: discord.SlashCommandCreate{
		Name:        "link",
		Description: "Generate a code to link your Steam account.",
		Contexts: []discord.InteractionContextType{
			discord.InteractionContextTypeGuild,
		},
	},
	Handler: handleLink,
}

func handleLink(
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

	// If this Discord user already completed global Steam verification, reuse
	// that verified link and only opt them into the current server.
	steamID, alreadyLinked, err := database.LinkExistingSteamAccountToGuild(
		ctx,
		event.User().ID.String(),
		guildID.String(),
	)
	if err == nil {
		message := fmt.Sprintf(
			"Your Steam account `%s` is now linked in this server. You do not need to verify it again on the CSMetrics website.",
			steamID,
		)
		if alreadyLinked {
			message = fmt.Sprintf(
				"Your Steam account `%s` is already linked in this server.",
				steamID,
			)
		}
		return event.CreateMessage(discord.MessageCreate{
			Content: message,
			Flags:   discord.MessageFlagEphemeral,
		})
	}
	if !errors.Is(err, database.ErrNoGlobalSteamLink) {
		return event.CreateMessage(discord.MessageCreate{
			Content: "Failed to check your existing Steam link. Please try again.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	code, err := generateLinkCode()
	if err != nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "Failed to generate a linking code. Please try again.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	expiresAt := time.Now().Add(10 * time.Minute)

	codeHash := sha256.Sum256([]byte(code))
	storedCode := hex.EncodeToString(codeHash[:])

	if err := database.CreatePendingLink(
		ctx,
		storedCode,
		event.User().ID,
		*guildID,
		expiresAt,
	); err != nil {
		return event.CreateMessage(discord.MessageCreate{
			Content: "Failed to create your linking code. Please try again.",
			Flags:   discord.MessageFlagEphemeral,
		})
	}

	return event.CreateMessage(discord.MessageCreate{
		Content: fmt.Sprintf(
			"**Link Your Steam Account**\n\n"+
				"Your linking code is:\n"+
				"```%s```\n"+
				"1. Visit https://csmetrics.app/settings\n"+
				"2. Find the Discord Account section.\n"+
				"3. Enter the code above and submit.\n\n"+
				"This code expires in 10 minutes and can only be used once.\n"+
				"Keep this code private.",
			code,
		),
		Flags: discord.MessageFlagEphemeral,
	})
}

func generateLinkCode() (string, error) {
	randomBytes := make([]byte, 10)

	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}

	encoded := linkCodeEncoding.EncodeToString(randomBytes)

	groups := []string{
		encoded[0:4],
		encoded[4:8],
		encoded[8:12],
		encoded[12:16],
	}

	return "CSM-" + strings.Join(groups, "-"), nil
}
