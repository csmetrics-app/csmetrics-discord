package recap

import (
	"context"
	"fmt"
	"log"
	"time"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/bot"
)

const (
	matchRecapPollInterval = 5 * time.Minute
	matchRecapBatchSize    = 50
)

var manualMatchQueue = make(chan string, 100)

func RequestMatchProcessing(matchUUID string) bool {
	select {
	case manualMatchQueue <- matchUUID:
		return true
	default:
		return false
	}
}

func StartWorker(client *bot.Client) {
	ctx := context.Background()

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err := database.InitializeRecapState(initCtx)
	cancel()

	if err != nil {
		log.Printf("Failed to initialize match recap state: %v", err)
		return
	}

	log.Println("Match recap worker started")

	processMatchRecaps(ctx, client)

	ticker := time.NewTicker(matchRecapPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case matchUUID := <-manualMatchQueue:
			processQueuedMatch(ctx, client, matchUUID)

		case <-ticker.C:
			processMatchRecaps(ctx, client)
		}
	}
}

func processMatchRecaps(ctx context.Context, client *bot.Client) {
	pollCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	if err := database.DiscoverMatches(pollCtx); err != nil {
		log.Printf("Failed to discover matches: %v", err)
		return
	}

	matchUUIDs, err := database.GetPendingMatches(
		pollCtx,
		matchRecapBatchSize,
	)
	if err != nil {
		log.Printf("Failed to get pending matches: %v", err)
		return
	}

	for _, matchUUID := range matchUUIDs {
		if err := processMatchRecap(pollCtx, client, matchUUID); err != nil {
			log.Printf("Failed to process match %s: %v", matchUUID, err)

			if markErr := database.MarkMatchFailed(
				pollCtx,
				matchUUID,
				err,
			); markErr != nil {
				log.Printf(
					"Failed to record match processing error for %s: %v",
					matchUUID,
					markErr,
				)
			}
		}
	}
}

func processMatchRecap(
	ctx context.Context,
	client *bot.Client,
	matchUUID string,
) error {
	match, err := getMatchByUUID(ctx, matchUUID)
	if err != nil {
		return err
	}

	players, err := database.GetMatchPlayers(ctx, matchUUID)
	if err != nil {
		return fmt.Errorf("get match players: %w", err)
	}

	if len(players) == 0 {
		return fmt.Errorf("match %s has no player records yet", matchUUID)
	}

	guilds, err := database.GetMatchGuilds(ctx, players)
	if err != nil {
		return fmt.Errorf("get participating guilds: %w", err)
	}

	if len(guilds) == 0 {
		return database.MarkMatchProcessed(ctx, matchUUID)
	}

	var deliveryFailed bool

	for _, guild := range guilds {
		for _, player := range guild.Players {
			created, err := database.CreatePlayerRecapDelivery(
				ctx,
				guild.GuildID,
				matchUUID,
				player.SteamID,
				guild.ChannelID,
			)
			if err != nil {
				log.Printf(
					"Failed to create recap delivery for guild %s, player %s, match %s: %v",
					guild.GuildID,
					player.SteamID,
					matchUUID,
					err,
				)
				deliveryFailed = true
				continue
			}

			if !created {
				continue
			}

			embed := buildMatchEmbed(match, player)

			if err := sendMatchRecap(client, guild.ChannelID, embed); err != nil {
				if markErr := database.MarkPlayerRecapFailed(
					ctx,
					guild.GuildID,
					matchUUID,
					player.SteamID,
					err,
				); markErr != nil {
					log.Printf(
						"Failed to record recap delivery error for guild %s, player %s, match %s: %v",
						guild.GuildID,
						player.SteamID,
						matchUUID,
						markErr,
					)
				}

				log.Printf(
					"Failed to send recap for guild %s, player %s, match %s: %v",
					guild.GuildID,
					player.SteamID,
					matchUUID,
					err,
				)

				deliveryFailed = true
				continue
			}

			if err := database.MarkPlayerRecapSent(
				ctx,
				guild.GuildID,
				matchUUID,
				player.SteamID,
			); err != nil {
				log.Printf(
					"Failed to mark recap sent for guild %s, player %s, match %s: %v",
					guild.GuildID,
					player.SteamID,
					matchUUID,
					err,
				)

				deliveryFailed = true
				continue
			}

			log.Printf(
				"Sent match recap for match %s, player %s, guild %s",
				matchUUID,
				player.SteamID,
				guild.GuildID,
			)
		}
	}

	if deliveryFailed {
		return fmt.Errorf("one or more player recap deliveries failed")
	}

	return database.MarkMatchProcessed(ctx, matchUUID)
}

func getMatchByUUID(
	ctx context.Context,
	matchUUID string,
) (database.Match, error) {
	var match database.Match

	err := database.WebsitePool.QueryRow(ctx, `
		SELECT
			uuid,
			matchid,
			source,
			COALESCE(map, ''),
			COALESCE(mode, ''),
			COALESCE(matchdate, 'epoch'::timestamptz),
			COALESCE(ctscore, 0),
			COALESCE(tscore, 0),
			COALESCE(duration, 0)
		FROM match_info
		WHERE uuid = $1
		ORDER BY matchdate DESC NULLS LAST
		LIMIT 1
	`, matchUUID).Scan(
		&match.UUID,
		&match.MatchID,
		&match.Source,
		&match.Map,
		&match.Mode,
		&match.MatchDate,
		&match.CTScore,
		&match.TScore,
		&match.Duration,
	)

	if err != nil {
		return database.Match{}, fmt.Errorf("get match metadata: %w", err)
	}

	return match, nil
}

func processQueuedMatch(
	ctx context.Context,
	client *bot.Client,
	matchUUID string,
) {
	processCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	if err := processMatchRecap(processCtx, client, matchUUID); err != nil {
		log.Printf(
			"Failed to manually process match recap %s: %v",
			matchUUID,
			err,
		)

		if markErr := database.MarkMatchFailed(
			processCtx,
			matchUUID,
			err,
		); markErr != nil {
			log.Printf(
				"Failed to record manual recap error for %s: %v",
				matchUUID,
				markErr,
			)
		}

		return
	}

	log.Printf("Successfully processed manually queued match recap %s", matchUUID)
}
