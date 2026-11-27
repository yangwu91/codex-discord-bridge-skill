<p align="center"><img src="assets/icons/app.png" width="112" alt="Codex Discord Bridge 图标"></p>

# Codex Discord Bridge

[English](README.md) · **简体中文**

`$codex-discord` 是一个本机 Codex 技能，可读取、发送和处理 Discord 频道消息。你可以在 Codex 对话里操作，也可以在授权的 Discord 频道提及 Bot，让 Codex 在你的电脑上处理任务。

## 交给 Codex 安装

把下面的服务器和频道占位替换成自己的，再复制到本机 Codex 对话。请在实际运行桥接的电脑上执行安装。

```text
请在这台电脑安装并配置 Codex Discord Bridge Skill。
指南与发行包：https://github.com/yangwu91/codex-discord-bridge-skill

Discord 服务器：[你的服务器名称]
Discord 频道：[你的频道名称或链接]
Bot 名称：Codex
头像 PNG：[可选的本机文件路径]

1. 阅读项目指南，识别这台电脑的平台。下载最新 GitHub Release 中匹配的安装包，按 SHA256SUMS 核对后运行安装器。保留已有配置、凭据和状态。
2. 使用我已登录的本地浏览器。先在 Discord 核对指定的服务器和频道，再打开开发者后台创建应用和 Bot。设置 Bot 名称，使用我提供的头像，或者使用项目图标。遇到 Discord 要求重新登录、接受条款、真人验证或手动选择文件时，请把页面交给我。等我归还控制后，在已登录的标签页继续。
3. 开启 Message Content Intent。使用 Guild Install 和 bot scope 把 Bot 加入我指定的服务器。需要授予敏感访问时先向我确认，并核对 Discord 的安装结果。在目标频道的「权限」页，如果是私密频道，先把 Bot 添加为成员。在「高级权限」选中 Bot 自己的条目，按需允许查看频道、读取消息历史和发送消息，保存后核对。
4. 按指南填写配置，用核对过的 Discord ID 和已存在的本机工作区。Bot 令牌由我直接填进本机凭据文件，避免出现在聊天和命令输出里。如果凭据或必填 ID 缺失，先完成 Skill 安装，再告诉我连接还需要什么。
5. 配置齐全后启动桥接，检查运行状态和频道访问。告诉我 Skill 安装路径、Bot 名称、服务器和频道，以及在新对话中如何调用 $codex-discord。
```

## 1. 创建 Discord Bot

1. 打开 [Discord 开发者后台](https://discord.com/developers/applications)，点击 **New Application**。起一个在 Discord 里容易认出的名字，例如 **Codex Bridge**。
2. 打开 **Bot** 页面。在 **Token** 下点击 **Reset Token**，生成并复制 Bot 令牌，第四步会把它保存到本机凭据文件。
3. 在 **Privileged Gateway Intents** 中开启 **Message Content Intent**，让桥接能读取频道的消息正文。

[Discord 官方 Bot 创建指南](https://docs.discord.com/developers/quick-start/getting-started)

## 2. 把 Bot 加入服务器

1. 在应用的 **Installation** 设置中启用 **Guild Install**，并选择 **Discord Provided Link**。
2. 在 **Default Install Settings → Guild Install** 添加 `bot`，授予 **View Channel**、**Read Message History** 和 **Send Messages**。使用子区时再加上 **Send Messages in Threads**。
3. 打开安装链接，选 **Add to server**，将 Bot 加入你有权管理的服务器。目标频道也要允许 Bot 访问，尤其是私有频道。

## 3. 安装 Codex Skill

下载与你的电脑匹配的安装包并解压。[GitHub Releases](https://github.com/yangwu91/codex-discord-bridge-skill/releases/latest)

| 平台 | 安装包文件名特征 | 在解压目录执行 |
| --- | --- | --- |
| Mac Intel | `darwin-amd64` 和 `.tar.gz` | `bash ./install.sh` |
| Windows x64 | `windows-amd64` 和 `.zip` | `powershell -NoProfile -File .\install.ps1` |
| Linux x64 | `linux-amd64` 和 `.tar.gz` | `bash ./install.sh` |

安装器会把 Skill 和预编译程序装到 `$HOME/.agents/skills/codex-discord/`。更新时先停桥接，再跑新版安装器，配置、凭据和频道状态会保留。[Codex 技能安装位置](https://learn.chatgpt.com/docs/build-skills#where-codex-loads-local-skills)

## 4. 配置连接

在 Discord 用户设置中开启**开发者模式**。通过右键菜单的**复制服务器 ID**、**复制频道 ID** 和**复制用户 ID** 获取数字 ID。需要填写服务器、目标文字频道、你自己的用户 ID，以及接收追问并回复的账号 ID。回复账号可以选同一服务器内的另一个用户或 Bot。当前版本启动需要这四项 ID。[Discord 官方 ID 复制说明](https://support.discord.com/hc/en-us/articles/206346498-Where-can-I-find-my-User-Server-Message-ID)

编辑 Skill 安装目录里的 `config.json`，替换所有占位值。`workspace` 填写已存在的本机项目绝对路径，例如 `/Users/you/projects/my-project` 或 `C:/Work/my-project`。

```json
{
  "guild_id": "服务器的数字ID",
  "channel_id": "频道的数字ID",
  "user_id": "你的Discord用户ID",
  "muse_id": "回复账号的数字ID",
  "workspace": "/absolute/path/to/your/project"
}
```

在 Skill 目录里创建 `private/credentials.json`，在本机编辑器里把 Bot 令牌填进去。

```json
{
  "bot_token": "你的Bot令牌"
}
```

要从 Discord 发起任务或更新频道笔记，先在运行桥接的电脑上执行 `codex login`。如果桥接找不到 CLI，在 `config.json` 的 `codex_cli` 填入程序的绝对路径。Windows 请指向原生 `codex.exe`。[Codex 非交互运行](https://developers.openai.com/codex/noninteractive)

## 5. 启动并使用

打开一个新 Codex 对话，选择 `$codex-discord`，然后可以这样说。

- “启动 Discord 桥接，告诉我连接状态。”
- “读取我配置的 Discord 频道最近 10 条消息。”
- “在我配置的 Discord 频道发送‘你好，我是 Codex’。”
- “查看这个 Discord 频道的笔记。”
- “停止 Discord 桥接。”

也可以从 Discord 发任务。用配置里授权的账号，在指定频道输入 `@` 并从列表中选中 Bot，然后发出请求，例如“请核对这条消息里的内容并给出简短总结”。桥接会在配置的本机工作区运行 Codex，并把结果发回原讨论。收到追问后可用 Discord 的**回复**功能继续。

桌面启动通常会打开独立终端窗口。关闭窗口、按 Ctrl+C 或通过 Skill 都可以停机。无图形环境可直接调用桥接程序并加上 `start --background`。默认空闲 60 分钟自动停机。要持续运行到手动停止，把 `idle_timeout_minutes` 设为 `0`。

## 命令行与排障

在 Skill 安装目录里，macOS 和 Linux 可运行 `./bin/codex-discord-bridge status`，Windows 可在 PowerShell 运行 `.\bin\codex-discord-bridge.exe status`。

| 想做什么 | 命令或设置 |
| --- | --- |
| 检查 Bot 是否连通 | 运行 `status`，查看 `discord.ready` 是否为 `true`。 |
| 读取或发送消息 | 用 `read --limit 10` 读取。发送时从标准输入把正文传给 `send`。 |
| 补收断线期间的消息 | 运行 `sync`，再用 `status` 查看 `history_synced` 和各频道的结果。 |
| 检查连接失败的原因 | 查看 `state/bridge.log`，核对令牌、Message Content Intent 和代理设置。 |
| 检查历史消息为何无法读取 | 确认 Bot 可以查看频道并读取消息历史。 |
| 加入更多频道 | 用 `task_channel_ids` 设置 Discord 派单频道，用 `note_channel_ids` 设置笔记频道。 |

用 `help` 或子命令的 `--help` 查看参数和用法。如果让 AI 协助安装，把这份指南和你的系统平台发给它。Bot 令牌由你在本机填入凭据文件，之后请 AI 运行 `status` 核对连接。
