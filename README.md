# csmetrics-discord
CSMetrics Public Discord Bot

## Invite link

https://discord.com/oauth2/authorize?client_id=1580712602076450876&permissions=268445760&scope=bot%20applications.commands

The invite requests Manage Roles. Keep this permission in the Discord Developer
Portal under Installation → Default Install Settings → Guild Install → Permissions
so new server installations receive it on the bot's Discord-managed role.
## Rank-role synchronization

The bot runs a background rank-role worker at startup. It performs an initial
sync, then repeats every 30 minutes. For each linked Discord member, it reads
their primary Steam account, loads the latest Premier rating and FACEIT level
from the CSMetrics website database, and reconciles roles against the ranges
configured with `/setup`.

Only enabled rank systems and role IDs configured for that guild are managed.
If a current rank is unavailable, that system's existing roles are left
unchanged. The bot needs the Discord **Manage Roles** permission, and its
highest role must be above the rank roles it manages.

## Server setup

Use `/setup` to enable Premier and/or FACEIT rank roles, select the primary
rank system, and configure match recaps in one command. Enabling a rank system
creates its default roles and mappings. Premier is the default primary system,
so Premier roles are ordered above FACEIT roles unless the primary setting is
changed.

Server admins can rename and recolor managed roles. The bot preserves those
changes. If a managed role is deleted, the 30-minute worker recreates it with
its default name and color. Use `/setup` for all configuration changes and
`/config` to view the current settings. `/unlink` is not available yet.

### Rank role hierarchy

The bot does not create or assign a separate management role. Discord creates
the bot's managed integration role when the bot is installed. That role must
have Manage Roles permission and must be positioned above the Premier and
FACEIT rank roles. The bot creates the rank roles and orders them immediately
below its highest assigned role, with the selected primary rank system first.

Set Manage Roles in the Discord Developer Portal under Installation → Default
Install Settings → Guild Install → Permissions. The invite URL above also
requests this permission. For servers where the bot is already installed,
update/re-authorize the installation with the permission, then move the bot's
managed role above the rank roles if needed. After that, `/setup` should create
and arrange the rank roles without requiring a separate CSMetrics role.

Running `/setup` without options opens an interactive setup menu. The existing optional slash-command parameters remain supported for one-command configuration.
