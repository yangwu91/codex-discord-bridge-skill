<p align="center"><img src="assets/icons/app.png" width="112" alt="Codex Discord Bridge icon"></p>

# Codex Discord Bridge

**English** · [简体中文](README.zh-CN.md)

`$codex-discord` is a local Codex skill for reading, posting, and processing Discord channel messages. Use it in a Codex chat, or mention your bot in an authorized Discord channel to start a Codex task on your computer.

## Set up with Codex

Replace the server and channel placeholders, then paste this into a local Codex chat. The installer runs on the computer that will host the bridge.

```text
Install and set up the Codex Discord Bridge skill on this computer.
Guide and release downloads: https://github.com/yangwu91/codex-discord-bridge-skill

Discord server: [YOUR_SERVER_NAME]
Discord channel: [YOUR_CHANNEL_NAME_OR_LINK]
Bot name: [YOUR_BOT_NAME]
Avatar PNG: [OPTIONAL_LOCAL_FILE_PATH]

1. Read the guide and identify this computer's platform. Download the matching installation package from the latest GitHub Release, verify it against SHA256SUMS, and run its installer. Keep any existing configuration, credentials, and state.
2. Use my already signed-in browser. Confirm the exact server and channel in Discord, then open the Discord Developer Portal and create the app and bot. Set the bot's name and use the avatar file I provided, or use the project icon. Hand the page over if Discord asks me to sign in again, accept terms, complete verification, or select a file manually. Resume in the signed-in tab after I return control.
3. Enable Message Content Intent. Use Guild Install with the bot scope to add the bot to my specified server. Ask before any security-sensitive authorization and verify that Discord accepted the installation. In the target channel's Permissions settings, add the bot as a member if the channel is private. Under Advanced Permissions, select the bot's own entry, allow View Channel, Read Message History, and Send Messages as needed, then save and verify the settings.
4. Follow the guide's configuration step using the verified Discord IDs. Leave the reply account list empty unless I specify accounts. Let me enter the bot token directly in the local credentials file. Keep the token out of the chat and command output. If credentials or a required ID are missing, finish installing the skill and tell me what is needed to connect.
5. Once configured, start the bridge with this Codex chat's workspace and check status and channel access. Report the installed skill path, bot name, server, and channel. Tell me how to use $codex-discord in a new Codex chat.
```

## 1. Create a Discord bot

1. Open the [Discord Developer Portal](https://discord.com/developers/applications) and choose **New Application**. Give it a name you can recognize in Discord, such as **Codex Bridge**.
2. Open **Bot**. Under **Token**, select **Reset Token** to generate and copy the bot token. Keep it for the local credentials file in step 4.
3. Under **Privileged Gateway Intents**, enable **Message Content Intent** so the bridge can read channel message text.

[Discord's bot setup guide](https://docs.discord.com/developers/quick-start/getting-started)

## 2. Add the bot to your server

1. In the application's **Installation** settings, enable **Guild Install** and select **Discord Provided Link**.
2. Under **Default Install Settings → Guild Install**, add the `bot` scope. Select **View Channel**, **Read Message History**, and **Send Messages**. Add **Attach Files** for uploads and **Send Messages in Threads** for thread replies.
3. Open the installation link, choose **Add to server**, and authorize the bot on a server you can manage. Check the target channel's permissions too, especially for private channels.

## 3. Install the Codex skill

Download and extract the package for your platform. [GitHub Releases](https://github.com/yangwu91/codex-discord-bridge-skill/releases/latest)

| Platform | Look for this in the package name | Run from the extracted folder |
| --- | --- | --- |
| Mac Intel | `darwin-amd64` and `.tar.gz` | `bash ./install.sh` |
| Windows x64 | `windows-amd64` and `.zip` | `powershell -NoProfile -File .\install.ps1` |
| Linux x64 | `linux-amd64` and `.tar.gz` | `bash ./install.sh` |

The installer puts the skill and the prebuilt bridge in `$HOME/.agents/skills/codex-discord/`. To update, select **Quit** or run `quit`, close any remaining log windows, and run the installer from the new package. For older builds, use `stop`. The installer preserves your configuration, credentials, and channel state. [Codex skill locations](https://learn.chatgpt.com/docs/build-skills#where-codex-loads-local-skills)

## 4. Configure the connection

In Discord's user settings, enable **Developer Mode**. Use **Copy Server ID**, **Copy Channel ID**, and **Copy User ID** in the right-click menus. Copy the server ID, the target text channel ID, and your own user ID to authorize channel note updates and writable Codex turns. [How to copy Discord IDs](https://support.discord.com/hc/en-us/articles/206346498-Where-can-I-find-my-User-Server-Message-ID)

Edit `config.json` in the installed skill directory and replace each placeholder. For an older installation package, follow the configuration example bundled with it.

```json
{
  "guild_id": "SERVER_ID",
  "channel_id": "CHANNEL_ID",
  "user_id": "YOUR_USER_ID",
  "reply_account_ids": [],
  "sandbox_mode": "read-only"
}
```

Leave `reply_account_ids` as `[]` or omit it for normal use. Add the IDs of any Discord members or bots you want Codex to consult. Each follow-up is addressed to one account, which can continue that task by replying directly to the follow-up message.

Create `private/credentials.json` inside the skill directory and paste the bot token there on your machine.

```json
{
  "bot_token": "YOUR_BOT_TOKEN"
}
```

Run `codex login` on the bridge machine for tasks started from Discord and for channel note updates. Set `codex_cli` in `config.json` to the executable's absolute path if the bridge cannot find it. On Windows, point it to the native `codex.exe`. [Codex non-interactive mode](https://developers.openai.com/codex/noninteractive)

## 5. Start the bridge and use it

In a Codex chat in the project you want to use, select `$codex-discord` and try these requests.

- “Start the Discord bridge and show the connection status.”
- “Read the latest 10 messages in my configured Discord channel.”
- “Post the verification results as a reply in the original Discord discussion.”
- “Show the notes for this Discord channel.”
- “Stop the Discord bridge.”

In a configured task channel, any member or other bot can mention the connected bridge bot to request a task. Select the bot in Discord's `@` picker. The bridge matches its Discord ID, so the bot can have any name. A mention by itself gets a reply asking for the task details. The bridge runs requests in the workspace selected by the chat that last started it and replies in the same discussion. It directs clarification to the requester. Use Discord's **Reply** action on that message to continue the task. Start the bridge from a chat in another project to switch the workspace for new tasks.

A real `@everyone` mention also reaches the bridge. Start and queue notices name the task, its status, and the expected result. A queue notice also identifies what is blocking the task and the current turn's time limit when known. It uses a generic description for other channels' work. Check `active_work` in `status` for the current task.

When assigning work, mention the assignee, describe the task, and include the method, deliverables, and destination when known. Wait for the assignee's direct reply. The task stays open after a progress-only reply. Acknowledge new information briefly. The bridge compares acknowledgments with the replied-to message and up to 10 recent messages in the same channel. It skips simple confirmations and restatements, and handles new requests. When your own work finishes, reply to the original assignment with the actual results and where to find the deliverables.

On macOS, the bridge adds an icon to the menu bar. On Windows, look in the taskbar notification area or its overflow menu. Open the icon menu to **Connect** in the last selected workspace, **Stop** the connection, **Show Terminal** for live logs, **About** for the build version, or **Check for Updates** to open the latest GitHub release. Choose **Quit** to stop the bridge, remove the icon, and close its dedicated log windows. The icon shows connecting, connected, reconnecting, catching-up, and stopped states.

On a Linux desktop, the bridge opens a terminal with live logs. It tries GNOME Terminal, Konsole, Xfce Terminal, and xterm. Close the bridge terminal or press Ctrl+C to stop. On any platform, use `start --background` for a headless session. The connection normally stops after 60 minutes of inactivity. Set `idle_timeout_minutes` to `0` for an indefinite connection.

The terminal shows a timeline with event summaries, project names and indented message or command text. The local log keeps the structured records with full workspace paths and IDs. Use `logs --raw` to see those fields. Bridge credentials are redacted. Closing a **Show Terminal** window ends that view.

When you use the executable directly, `start` and `run` use the shell's current directory by default. Use `--workspace "path to project"` to select a directory explicitly.

### Choose permissions for Discord tasks

Set `sandbox_mode` in `config.json`. The default is `read-only`. Use `workspace-write` to edit project files or `full-access` to use Codex's `danger-full-access` mode, which removes filesystem sandbox restrictions. [Codex sandbox modes](https://learn.chatgpt.com/docs/sandboxing#configure-defaults)

```bash
./bin/codex-discord-bridge start --sandbox full-access
```

`start` and `run` accept `--sandbox` to select the mode for that run. A change applies to subsequent turns. The configured mode supplies the default for the next launch, including **Connect** from the tray. Check `sandbox_mode` in `status` and the effective access in each turn's log.

Writable modes apply to a task started by the configured `user_id` when that user supplies the current message. Requests from other members and turns triggered by collaborators' replies use read-only mode.

### Send and download attachments

Ask `$codex-discord` to send a specific local file to a configured channel, or to download the attachments from a Discord message link. An existing bot needs **Attach Files** and send permission for uploads. Downloads use **View Channel** and **Read Message History**. [Discord permissions](https://docs.discord.com/developers/topics/permissions)

```bash
./bin/codex-discord-bridge send --file "/absolute/path/report.csv"
./bin/codex-discord-bridge download --channel CHANNEL_ID --message MESSAGE_ID --dir "/absolute/path/downloads"
```

Repeat `--file` to attach several files. Pipe caption text on standard input and use `--reply-to` to post in the original discussion. Discord limits the entire send request to 25 MiB and applies its per-file limit. [Discord message creation](https://docs.discord.com/developers/resources/message#create-message)

`read --message` lists attachment IDs, names, and sizes. Download every attachment in a message or select one with `--attachment ID`. The CLI defaults to the current directory. It gives duplicate names a numeric suffix and reports each saved file's path and SHA-256. It refreshes signed links from the original message at download time. [Discord attachment URLs](https://docs.discord.com/developers/reference#signed-attachment-cdn-urls)

## Command line and troubleshooting

From the installed skill directory, run `./bin/codex-discord-bridge status` on macOS or Linux, or `.\bin\codex-discord-bridge.exe status` in PowerShell.

| What you want to do | Command or setting |
| --- | --- |
| Check the bot connection | Run `status`. Look for `discord.ready` set to `true`. |
| Check where tasks run | Run `status` and check `workspace`. Pending tasks also show their own workspace. |
| View the log | Run `logs --lines 100` for recent entries or `logs --follow` for a live view. Add `--raw` to see the original fields. |
| Read or post a message | Run `read --limit 10` or pass the text to `send` on standard input. |
| Recover messages after a disconnect | Run `sync`, then check `history_synced` and the individual channel results in `status`. |
| Check why a connection failed | Read `state/bridge.log` and check the token, Message Content Intent, and any configured proxy. |
| Check why channel history is unavailable | Confirm that the bot can view the channel and read its message history. |
| Use additional channels | Set `task_channel_ids` for Discord tasks and `note_channel_ids` for channel notes. |

Run `help` or a subcommand with `--help` for flags and examples. If you use an AI assistant for setup, give it this guide and your platform. Enter the bot token in the local credentials file yourself, then ask the assistant to verify the connection with `status`.
