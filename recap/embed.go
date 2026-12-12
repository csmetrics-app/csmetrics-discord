package recap

import (
	"fmt"
	"strings"

	"csmetrics-discord/database"

	"github.com/disgoorg/disgo/discord"
)

const (
	colorMatchWin  = 0x4caf50
	colorMatchLoss = 0xf44336
	colorMatchDraw = 0x808080
)

func buildMatchEmbed(
	match database.Match,
	player database.MatchPlayer,
) discord.Embed {
	playerScore, opponentScore, color := getPlayerMatchResult(match, player)

	var description strings.Builder

	fmt.Fprintf(
		&description,
		"**Rank:** %s\n",
		formatPlayerRank(match, player),
	)

	fmt.Fprintf(
		&description,
		"**Kills:** %d **Deaths:** %d **Assists:** %d",
		player.Kills,
		player.Deaths,
		player.Assists,
	)

	if player.RoundsPlayed > 0 {
		kast := float64(player.KASTRounds) /
			float64(player.RoundsPlayed) * 100

		fmt.Fprintf(&description, "\n**KAST:** %.1f%%", kast)
	}

	if player.MedianCrosshair != nil {
		fmt.Fprintf(
			&description,
			"\n**Crosshair Placement:** %.1f°",
			*player.MedianCrosshair,
		)
	}

	if player.AverageTimeToDamage != nil {
		fmt.Fprintf(
			&description,
			"\n**Time To Damage:** %.0fms",
			*player.AverageTimeToDamage,
		)
	}

	authorName := fmt.Sprintf(
		"[%d - %d]  %s  ->  %s",
		playerScore,
		opponentScore,
		match.Map,
		discordSafeName(player.SteamName),
	)

	embed := discord.Embed{
		Title:       "View on CSMetrics",
		URL:         fmt.Sprintf("https://csmetrics.app/match/%s", match.UUID),
		Description: description.String(),
		Color:       color,
		Author: &discord.EmbedAuthor{
			Name: authorName,
		},
		Footer: &discord.EmbedFooter{
			Text:    match.UUID,
			IconURL: "https://csmetrics.app/assets/favicons/csmetrics-v3.png",
		},
	}

	if !match.MatchDate.IsZero() {
		timestamp := match.MatchDate
		embed.Timestamp = &timestamp
	}

	return embed
}

func getPlayerMatchResult(
	match database.Match,
	player database.MatchPlayer,
) (int, int, int) {
	switch player.Team {
	case 2: // Stored team 2 corresponds to Counter-Terrorist in match_players.
		if match.CTScore > match.TScore {
			return match.CTScore, match.TScore, colorMatchWin
		}
		if match.CTScore < match.TScore {
			return match.CTScore, match.TScore, colorMatchLoss
		}
		return match.CTScore, match.TScore, colorMatchDraw

	case 3: // Stored team 3 corresponds to Terrorist in match_players.
		if match.TScore > match.CTScore {
			return match.TScore, match.CTScore, colorMatchWin
		}
		if match.TScore < match.CTScore {
			return match.TScore, match.CTScore, colorMatchLoss
		}
		return match.TScore, match.CTScore, colorMatchDraw

	default:
		return match.CTScore, match.TScore, colorMatchDraw
	}
}

func formatPlayerRank(
	match database.Match,
	player database.MatchPlayer,
) string {
	source := strings.ToLower(match.Source)
	mode := strings.ToLower(match.Mode)

	if source == "faceit" {
		if player.EloNew > 0 {
			return fmt.Sprintf("FACEIT %d ELO", player.EloNew)
		}
		if player.RankNew > 0 {
			return fmt.Sprintf("FACEIT %d", player.RankNew)
		}
		return "Unranked"
	}

	if mode == "premier" {
		if player.EloNew > 0 {
			return fmt.Sprintf("Premier %d", player.EloNew)
		}
		if player.RankNew >= 1000 {
			return fmt.Sprintf("Premier %d", player.RankNew)
		}
		return "Unranked"
	}

	ranks := map[int]string{
		0:  "Unranked",
		1:  "Silver I",
		2:  "Silver II",
		3:  "Silver III",
		4:  "Silver IV",
		5:  "Silver Elite",
		6:  "Silver Elite Master",
		7:  "Gold Nova I",
		8:  "Gold Nova II",
		9:  "Gold Nova III",
		10: "Gold Nova Master",
		11: "Master Guardian I",
		12: "Master Guardian II",
		13: "Master Guardian Elite",
		14: "Distinguished Master Guardian",
		15: "Legendary Eagle",
		16: "Legendary Eagle Master",
		17: "Supreme Master First Class",
		18: "The Global Elite",
	}

	if rank, exists := ranks[player.RankNew]; exists {
		return rank
	}

	if player.RankNew >= 1000 {
		return fmt.Sprintf("%d", player.RankNew)
	}

	return "Unranked"
}

func discordSafeName(name string) string {
	name = strings.ReplaceAll(name, "@", "@\u200b")
	name = strings.ReplaceAll(name, "`", "'")
	name = strings.TrimSpace(name)

	if name == "" {
		return "Unknown player"
	}

	return name
}
