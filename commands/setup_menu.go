package commands

import (
	"context"
	"fmt"
	"strings"

	"csmetrics-discord/database"
	"csmetrics-discord/rolesync"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/snowflake/v2"
)

type setupMenuState struct {
	premier bool
	faceit  bool
	recaps  bool
	primary string
	channel string
	owner   string
}

func showSetupMenu(event *handler.CommandEvent, ctx context.Context, guildID snowflake.ID) error {
	settings, err := database.GetGuildRankSettings(ctx, guildID)
	if err != nil {
		return setupError(event, "Failed to load this server's configuration.")
	}
	channel, err := database.GetMatchRecapChannel(ctx, guildID)
	if err != nil {
		return setupError(event, "Failed to load the match recap configuration.")
	}
	if settings.PrimaryRankSystem != "faceit" {
		settings.PrimaryRankSystem = "premier"
	}
	state := setupMenuState{
		premier: settings.PremierRolesEnabled,
		faceit:  settings.FaceitRolesEnabled,
		recaps:  channel != "",
		primary: settings.PrimaryRankSystem,
		channel: channel,
		owner:   event.User().ID.String(),
	}
	content, components := setupMenuMessage(state)
	_, err = event.UpdateInteractionResponse(discord.MessageUpdate{Content: &content, Components: &components})
	return err
}

func registerSetupComponents(router *handler.Mux) {
	router.ButtonComponent("/setup/toggle/{which}/{bits}/{primary}/{channel}/{owner}", handleSetupToggle)
	router.ButtonComponent("/setup/apply/{bits}/{primary}/{channel}/{owner}", handleSetupApply)
	router.ButtonComponent("/setup/cancel/{owner}", handleSetupCancel)
	router.SelectMenuComponent("/setup/primary/{bits}/{channel}/{owner}", handleSetupPrimary)
	router.SelectMenuComponent("/setup/channel/{bits}/{primary}/{owner}", handleSetupChannel)
}

func setupMenuMessage(state setupMenuState) (string, []discord.LayoutComponent) {
	channelText := "Not selected"
	if state.channel != "" {
		channelText = "<#" + state.channel + ">"
	}
	content := "**CSMetrics Server Setup**\n\n" +
		fmt.Sprintf("**Premier rank roles:** %s\n", enabledLabel(state.premier)) +
		fmt.Sprintf("**FACEIT rank roles:** %s\n", enabledLabel(state.faceit)) +
		fmt.Sprintf("**Primary rank system:** %s\n", strings.ToUpper(state.primary[:1])+state.primary[1:]) +
		fmt.Sprintf("**Match recaps:** %s\n\n", enabledLabel(state.recaps)) +
		"**Recap channel:** " + channelText + "\n\n" +
		"Use the buttons and dropdowns below, then select **Save settings**."

	bits := setupBits(state)
	toggleRow := discord.NewActionRow(
		discord.NewSecondaryButton(toggleLabel("Premier", state.premier), setupID("/setup/toggle/premier", bits, state.primary, state.channel, state.owner)),
		discord.NewSecondaryButton(toggleLabel("FACEIT", state.faceit), setupID("/setup/toggle/faceit", bits, state.primary, state.channel, state.owner)),
		discord.NewSecondaryButton(toggleLabel("Recaps", state.recaps), setupID("/setup/toggle/recaps", bits, state.primary, state.channel, state.owner)),
	)
	primaryMenu := discord.NewStringSelectMenu(
		"/setup/primary/"+bits+"/"+valueOrZero(state.channel)+"/"+state.owner,
		"Choose the primary rank system",
		discord.NewStringSelectMenuOption("Premier", "premier").WithDefault(state.primary == "premier"),
		discord.NewStringSelectMenuOption("FACEIT", "faceit").WithDefault(state.primary == "faceit"),
	).WithMinValues(1).WithMaxValues(1)
	channelMenu := discord.NewChannelSelectMenu(
		"/setup/channel/"+bits+"/"+state.primary+"/"+state.owner,
		"Choose the match recap channel",
	).WithChannelTypes(discord.ChannelTypeGuildText)
	buttonRow := discord.NewActionRow(
		discord.NewSuccessButton("Save settings", setupID("/setup/apply", bits, state.primary, state.channel, state.owner)),
		discord.NewDangerButton("Cancel", "/setup/cancel/"+state.owner),
	)
	return content, []discord.LayoutComponent{toggleRow, discord.NewActionRow(primaryMenu), discord.NewActionRow(channelMenu), buttonRow}
}

func setupID(prefix, bits, primary, channel, owner string) string {
	return prefix + "/" + bits + "/" + primary + "/" + valueOrZero(channel) + "/" + owner
}

func setupBits(state setupMenuState) string {
	bits := "000"
	if state.premier {
		bits = bits[:0] + "1" + bits[1:]
	}
	if state.faceit {
		bits = bits[:1] + "1" + bits[2:]
	}
	if state.recaps {
		bits = bits[:2] + "1"
	}
	return bits
}

func parseSetupBits(bits string) (bool, bool, bool) {
	return len(bits) == 3 && bits[0] == '1', len(bits) == 3 && bits[1] == '1', len(bits) == 3 && bits[2] == '1'
}

func valueOrZero(value string) string {
	if value == "" {
		return "0"
	}
	return value
}

func toggleLabel(name string, enabled bool) string {
	if enabled {
		return name + ": On"
	}
	return name + ": Off"
}

func stateFromVars(vars map[string]string, owner string) (setupMenuState, error) {
	if vars["owner"] != owner {
		return setupMenuState{}, fmt.Errorf("Only the administrator who opened this setup menu can use it.")
	}
	if len(vars["bits"]) != 3 {
		return setupMenuState{}, fmt.Errorf("Invalid setup state.")
	}
	premier, faceit, recaps := parseSetupBits(vars["bits"])
	primary := vars["primary"]
	if primary != "premier" && primary != "faceit" {
		return setupMenuState{}, fmt.Errorf("Invalid primary rank system.")
	}
	channel := vars["channel"]
	if channel == "0" {
		channel = ""
	}
	return setupMenuState{premier: premier, faceit: faceit, recaps: recaps, primary: primary, channel: channel, owner: owner}, nil
}

func authorizeSetupComponent(event *handler.ComponentEvent, owner string) error {
	if event.GuildID() == nil {
		return fmt.Errorf("This setup menu can only be used in a server.")
	}
	if event.User().ID.String() != owner {
		return fmt.Errorf("Only the administrator who opened this setup menu can use it.")
	}
	member := event.Member()
	if member == nil || !member.Permissions.Has(discord.PermissionManageGuild) {
		return fmt.Errorf("You need the Manage Server permission to change this configuration.")
	}
	return nil
}

func handleSetupToggle(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	if err := authorizeSetupComponent(event, event.Vars["owner"]); err != nil {
		return componentSetupError(event, err.Error())
	}
	state, err := stateFromVars(event.Vars, event.User().ID.String())
	if err != nil {
		return componentSetupError(event, err.Error())
	}
	switch event.Vars["which"] {
	case "premier":
		state.premier = !state.premier
	case "faceit":
		state.faceit = !state.faceit
	case "recaps":
		state.recaps = !state.recaps
	default:
		return componentSetupError(event, "Unknown setup option.")
	}
	return updateSetupMenu(event, state)
}

func handleSetupPrimary(data discord.SelectMenuInteractionData, event *handler.ComponentEvent) error {
	if err := authorizeSetupComponent(event, event.Vars["owner"]); err != nil {
		return componentSetupError(event, err.Error())
	}
	state, err := stateFromVars(map[string]string{"owner": event.Vars["owner"], "bits": event.Vars["bits"], "primary": "premier", "channel": event.Vars["channel"]}, event.User().ID.String())
	if err != nil {
		return componentSetupError(event, err.Error())
	}
	selection, ok := data.(discord.StringSelectMenuInteractionData)
	if !ok || len(selection.Values) != 1 {
		return componentSetupError(event, "Select one primary rank system.")
	}
	state.primary = selection.Values[0]
	if state.primary != "premier" && state.primary != "faceit" {
		return componentSetupError(event, "Invalid primary rank system.")
	}
	return updateSetupMenu(event, state)
}

func handleSetupChannel(data discord.SelectMenuInteractionData, event *handler.ComponentEvent) error {
	if err := authorizeSetupComponent(event, event.Vars["owner"]); err != nil {
		return componentSetupError(event, err.Error())
	}
	state, err := stateFromVars(map[string]string{"owner": event.Vars["owner"], "bits": event.Vars["bits"], "primary": event.Vars["primary"], "channel": "0"}, event.User().ID.String())
	if err != nil {
		return componentSetupError(event, err.Error())
	}
	selection, ok := data.(discord.ChannelSelectMenuInteractionData)
	if !ok || len(selection.Values) != 1 {
		return componentSetupError(event, "Select one text channel.")
	}
	state.channel = selection.Values[0].String()
	return updateSetupMenu(event, state)
}

func handleSetupApply(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	if err := authorizeSetupComponent(event, event.Vars["owner"]); err != nil {
		return componentSetupError(event, err.Error())
	}
	state, err := stateFromVars(event.Vars, event.User().ID.String())
	if err != nil {
		return componentSetupError(event, err.Error())
	}
	if state.recaps && state.channel == "" {
		return componentSetupError(event, "Select a text channel before enabling match recaps.")
	}
	if err := event.DeferUpdateMessage(); err != nil {
		return err
	}
	ctx := event.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	guildID := *event.GuildID()
	if err := database.SetGuildRankSystemEnabled(ctx, guildID, "premier", state.premier); err != nil {
		return updateSetupFailure(event, "Failed to save Premier settings.")
	}
	if err := database.SetGuildRankSystemEnabled(ctx, guildID, "faceit", state.faceit); err != nil {
		return updateSetupFailure(event, "Failed to save FACEIT settings.")
	}
	if err := database.SetGuildPrimaryRankSystem(ctx, guildID, state.primary); err != nil {
		return updateSetupFailure(event, "Failed to save the primary rank system.")
	}
	if state.recaps {
		channelID, parseErr := snowflake.Parse(state.channel)
		if parseErr != nil {
			return updateSetupFailure(event, "The selected recap channel ID is invalid.")
		}
		if err := database.SetMatchRecapChannel(ctx, guildID, channelID); err != nil {
			return updateSetupFailure(event, "Failed to save the recap channel.")
		}
	} else if err := database.ClearMatchRecapChannel(ctx, guildID); err != nil {
		return updateSetupFailure(event, "Failed to disable match recaps.")
	}
	if state.premier || state.faceit {
		if err := rolesync.EnsureGuildRoles(event.Client(), guildID, state.premier, state.faceit, state.primary); err != nil {
			return updateSetupFailure(event, "Settings were saved, but rank-role setup failed:\n"+err.Error()+"\n\nCheck that the bot has Manage Roles and that its Discord-managed role is above the CSMetrics role.")
		}
	}
	content := "**CSMetrics setup saved.**\n\nUse `/config` to view the current configuration."
	_, err = event.UpdateInteractionResponse(discord.MessageUpdate{Content: &content, Components: &[]discord.LayoutComponent{}})
	return err
}

func handleSetupCancel(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	if err := authorizeSetupComponent(event, event.Vars["owner"]); err != nil {
		return componentSetupError(event, err.Error())
	}
	content := "Setup cancelled. No changes were saved."
	return event.UpdateMessage(discord.MessageUpdate{Content: &content, Components: &[]discord.LayoutComponent{}})
}

func updateSetupMenu(event *handler.ComponentEvent, state setupMenuState) error {
	content, components := setupMenuMessage(state)
	return event.UpdateMessage(discord.MessageUpdate{Content: &content, Components: &components})
}

func componentSetupError(event *handler.ComponentEvent, message string) error {
	return event.CreateMessage(discord.MessageCreate{Content: message, Flags: discord.MessageFlagEphemeral})
}

func updateSetupFailure(event *handler.ComponentEvent, message string) error {
	_, err := event.UpdateInteractionResponse(discord.MessageUpdate{Content: &message})
	return err
}
