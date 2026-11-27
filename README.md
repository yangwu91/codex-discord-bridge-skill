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
Bot name: Codex
Avatar PNG: [OPTIONAL_LOCAL_FILE_PATH]

1. Read the guide and identify this computer's platform. Download the matching installation package from the latest GitHub Release, verify it against SHA256SUMS, and run its installer. Keep any existing configuration, credentials, and state.
2. Use my already signed-in browser. Confirm the exact server and channel in Discord, then open the Discord Developer Portal and create the app and bot. Set the bot's name and use the avatar file I provided, or use the project icon. Hand the page over if Discord asks me to sign in again, accept terms, complete verification, or select a file manually. Resume in the signed-in tab after I return control.
3. Enable Message Content Intent. Use Guild Install with the bot scope to add the bot to my specified server. Ask before any security-sensitive authorization and verify that Discord accepted the installation. In the target channel's Permissions settings, add the bot as a member if the channel is private. Under Advanced Permissions, select the bot's own entry, allow View Channel, Read Message History, and Send Messages as needed, then save and verify the settings.
4. Follow the guide's configuration step using the verified Discord IDs and an existing local workspace. Let me enter the bot token directly in the local credentials file. Keep the token out of the chat and command output. If credentials or a required ID are missing, finish installing the skill and tell me what is needed to connect.
5. Once configured, start the bridge and check status and channel access. Report the installed skill path, bot name, server, and channel. Tell me how to use $codex-discord in a new Codex chat.
```

## 1. Create a Discord bot

1. Open the [Discord Developer Portal](https://discord.com/developers/applications) and choose **New Application**. Give it a name you can recognize in Discord, such as **Codex Bridge**.
2. Open **Bot**. Under **Token**, select **Reset Token** to generate and copy the bot token. Keep it for the local credentials file in step 4.
3. Under **Privileged Gateway Intents**, enable **Message Content Intent** so the bridge can read channel message text.

[Discord's bot setup guide](https://docs.discord.com/developers/quick-start/getting-started)

## 2. Add the bot to your server

1. In the application's **Installation** settings, enable **Guild Install** and select **Discord Provided Link**.
2. Under **Default Install Settings → Guild Install**, add the `bot` scope. Select **View Channel**, **Read Message History**, and **Send Messages**. Add **Send Messages in Threads** if you want to use threads.
3. Open the installation link, choose **Add to server**, and authorize the bot on a server you can manage. Check the target channel's permissions too, especially for private channels.

## 3. Install the Codex skill

Download and extract the package for your platform. [GitHub Releases](https://github.com/yangwu91/codex-discord-bridge-skill/releases/latest)

| Platform | Look for this in the package name | Run from the extracted folder |
| --- | --- | --- |
| Mac Intel | `darwin-amd64` and `.tar.gz` | `bash ./install.sh` |
| Windows x64 | `windows-amd64` and `.zip` | `powershell -NoProfile -File .\install.ps1` |
| Linux x64 | `linux-amd64` and `.tar.gz` | `bash ./install.sh` |

The installer puts the skill and the prebuilt bridge in `$HOME/.agents/skills/codex-discord/`. To update, stop the bridge and run the installer from the new package. Your configuration, credentials, and channel state are kept. [Codex skill locations](https://learn.chatgpt.com/docs/build-skills#where-codex-loads-local-skills)

## 4. Configure the connection

In Discord's user settings, enable **Developer Mode**. Use **Copy Server ID**, **Copy Channel ID**, and **Copy User ID** in the right-click menus. Copy the server and target text channel IDs, your own user ID for dispatching tasks, and the ID of a separate server member for follow-up replies. That member can be a person or another bot. This release requires all four IDs. [How to copy Discord IDs](https://support.discord.com/hc/en-us/articles/206346498-Where-can-I-find-my-User-Server-Message-ID)

Edit `config.json` in the installed skill directory. Replace each placeholder. Choose an existing absolute path for `workspace`, such as `/Users/you/projects/my-project` or `C:/Work/my-project`.

```json
{
  "guild_id": "SERVER_ID",
  "channel_id": "CHANNEL_ID",
  "user_id": "YOUR_USER_ID",
  "muse_id": "REPLY_ACCOUNT_ID",
  "workspace": "/absolute/path/to/your/project"
}
```

Create `private/credentials.json` inside the skill directory and paste the bot token there on your machine.

```json
{
  "bot_token": "YOUR_BOT_TOKEN"
}
```

Run `codex login` on the bridge machine for tasks started from Discord and for channel note updates. Set `codex_cli` in `config.json` to the executable's absolute path if the bridge cannot find it. On Windows, point it to the native `codex.exe`. [Codex non-interactive mode](https://developers.openai.com/codex/noninteractive)

## 5. Start the bridge and use it

In a new Codex chat, select `$codex-discord` and try these requests.

- “Start the Discord bridge and show the connection status.”
- “Read the latest 10 messages in my configured Discord channel.”
- “Post ‘Hello from Codex’ in my configured Discord channel.”
- “Show the notes for this Discord channel.”
- “Stop the Discord bridge.”

You can also start a task from Discord. In the configured channel, use the authorized account to select your bot from the `@` mention picker and send a request such as “Review the details in this message and give me a short summary.” The bridge runs a local Codex session in the configured workspace and posts its response in the same Discord discussion. Use Discord's **Reply** action to answer a follow-up request.

A desktop start normally opens a dedicated terminal window. Close it, press Ctrl+C, or ask the skill to stop. For a headless session, call the bridge executable with `start --background`. The bridge normally stops after 60 minutes of inactivity. Set `idle_timeout_minutes` to `0` to keep it running until you stop it.

## Command line and troubleshooting

From the installed skill directory, run `./bin/codex-discord-bridge status` on macOS or Linux, or `.\bin\codex-discord-bridge.exe status` in PowerShell.

| What you want to do | Command or setting |
| --- | --- |
| Check the bot connection | Run `status`. Look for `discord.ready` set to `true`. |
| Read or post a message | Run `read --limit 10` or pass the text to `send` on standard input. |
| Recover messages after a disconnect | Run `sync`, then check `history_synced` and the individual channel results in `status`. |
| Check why a connection failed | Read `state/bridge.log` and check the token, Message Content Intent, and any configured proxy. |
| Check why channel history is unavailable | Confirm that the bot can view the channel and read its message history. |
| Use additional channels | Set `task_channel_ids` for Discord tasks and `note_channel_ids` for channel notes. |

Run `help` or a subcommand with `--help` for flags and examples. If you use an AI assistant for setup, give it this guide and your platform. Enter the bot token in the local credentials file yourself, then ask the assistant to verify the connection with `status`.
