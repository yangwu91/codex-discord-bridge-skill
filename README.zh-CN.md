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
Bot 名称：[你的 Bot 名称]
头像 PNG：[可选的本机文件路径]

1. 阅读项目指南，识别这台电脑的平台。下载最新 GitHub Release 中匹配的安装包，按 SHA256SUMS 核对后运行安装器。保留已有配置、凭据和状态。
2. 使用我已登录的本地浏览器。先在 Discord 核对指定的服务器和频道，再打开开发者后台创建应用和 Bot。设置 Bot 名称，使用我提供的头像，或者使用项目图标。遇到 Discord 要求重新登录、接受条款、真人验证或手动选择文件时，请把页面交给我。等我归还控制后，在已登录的标签页继续。
3. 开启 Message Content Intent。使用 Guild Install 和 bot scope 把 Bot 加入我指定的服务器。需要授予敏感访问时先向我确认，并核对 Discord 的安装结果。在目标频道的「权限」页，如果是私密频道，先把 Bot 添加为成员。在「高级权限」选中 Bot 自己的条目，按需允许查看频道、读取消息历史和发送消息，保存后核对。
4. 按指南用核对过的 Discord ID 填写配置。回复账号列表默认留空，只有我指定账号时才填写。Bot 令牌由我直接填进本机凭据文件，避免出现在聊天和命令输出里。如果凭据或必填 ID 缺失，先完成 Skill 安装，再告诉我连接还需要什么。
5. 配置齐全后，用当前 Codex 对话的工作区启动桥接，检查运行状态和频道访问。告诉我 Skill 安装路径、Bot 名称、服务器和频道，以及在新对话中如何调用 $codex-discord。
```

## 1. 创建 Discord Bot

1. 打开 [Discord 开发者后台](https://discord.com/developers/applications)，点击 **New Application**。起一个在 Discord 里容易认出的名字，例如 **Codex Bridge**。
2. 打开 **Bot** 页面。在 **Token** 下点击 **Reset Token**，生成并复制 Bot 令牌，第四步会把它保存到本机凭据文件。
3. 在 **Privileged Gateway Intents** 中开启 **Message Content Intent**，让桥接能读取频道的消息正文。

[Discord 官方 Bot 创建指南](https://docs.discord.com/developers/quick-start/getting-started)

## 2. 把 Bot 加入服务器

1. 在应用的 **Installation** 设置中启用 **Guild Install**，并选择 **Discord Provided Link**。
2. 在 **Default Install Settings → Guild Install** 添加 `bot`，授予 **View Channel**、**Read Message History** 和 **Send Messages**。要上传文件，加上 **Attach Files**。使用子区时加上 **Send Messages in Threads**。
3. 打开安装链接，选 **Add to server**，将 Bot 加入你有权管理的服务器。目标频道也要允许 Bot 访问，尤其是私有频道。

## 3. 安装 Codex Skill

下载与你的电脑匹配的安装包并解压。[GitHub Releases](https://github.com/yangwu91/codex-discord-bridge-skill/releases/latest)

| 平台 | 安装包文件名特征 | 在解压目录执行 |
| --- | --- | --- |
| Mac Intel | `darwin-amd64` 和 `.tar.gz` | `bash ./install.sh` |
| Windows x64 | `windows-amd64` 和 `.zip` | `powershell -NoProfile -File .\install.ps1` |
| Linux x64 | `linux-amd64` 和 `.tar.gz` | `bash ./install.sh` |

安装器会把 Skill 和预编译程序装到 `$HOME/.agents/skills/codex-discord/`。更新前从状态图标选择 **Quit** 或运行 `quit`，关闭仍打开的日志窗口，再运行新版安装器。旧版用 `stop` 停机。安装器会保留配置、凭据和频道状态。[Codex 技能安装位置](https://learn.chatgpt.com/docs/build-skills#where-codex-loads-local-skills)

## 4. 配置连接

在 Discord 用户设置中开启**开发者模式**。通过右键菜单的**复制服务器 ID**、**复制频道 ID** 和**复制用户 ID** 获取服务器、目标文字频道和你自己的用户 ID。[Discord 官方 ID 复制说明](https://support.discord.com/hc/en-us/articles/206346498-Where-can-I-find-my-User-Server-Message-ID)

编辑 Skill 安装目录里的 `config.json`，替换所有占位值。如果使用旧版安装包，请参照该版本自带的配置样例。

```json
{
  "guild_id": "服务器的数字ID",
  "channel_id": "频道的数字ID",
  "user_id": "你的Discord用户ID",
  "reply_account_ids": [],
  "sandbox_mode": "read-only"
}
```

`reply_account_ids` 默认是 `[]`，也可以省略。需要 Codex 向指定的 Discord 成员或 Bot 追问时，把这些账号的 ID 加到列表。每次追问发给一个账号，由该账号直接回复这条消息续接任务。配置里的 `user_id` 用于授权频道笔记维护和可写任务回合。

在 Skill 目录里创建 `private/credentials.json`，在本机编辑器里把 Bot 令牌填进去。

```json
{
  "bot_token": "你的Bot令牌"
}
```

要从 Discord 发起任务或更新频道笔记，先在运行桥接的电脑上执行 `codex login`。如果桥接找不到 CLI，在 `config.json` 的 `codex_cli` 填入程序的绝对路径。Windows 请指向原生 `codex.exe`。[Codex 非交互运行](https://developers.openai.com/codex/noninteractive)

## 5. 启动并使用

在要使用的项目中打开 Codex 对话，选择 `$codex-discord`，然后可以这样说。

- “启动 Discord 桥接，告诉我连接状态。”
- “读取我配置的 Discord 频道最近 10 条消息。”
- “在原 Discord 讨论里回复这次核对的结果。”
- “查看这个 Discord 频道的笔记。”
- “停止 Discord 桥接。”

在配置的任务频道内，任意成员或其他 Bot 都可以通过 Discord 的 `@` 列表选中桥接 Bot 发起任务。桥接按已连接 Bot 的 Discord ID 识别提及，Bot 名称可以自由设置。单独提及会收到补充任务内容的提示。桥接在最近一次启动它的 Codex 对话的工作区中执行请求，并在原讨论回复。需要澄清时会向发起人追问，发起人用 Discord 的**回复**功能续接。要切换新派单的工作区，在另一个项目对话中用 Skill 再调用一次启动。

真实的 `@everyone` 也会触发接收。开工和排队通知会说明具体任务、当前状态和预计回报。排队时还会告知阻塞任务和已知的本轮处理时限。跨频道会使用通用提示。用 `status` 的 `active_work` 查看正在执行的任务。

派单要 `@` 指定执行者并写清任务，尽量附上做法、交付内容和存放位置，发出后等待对方直接回复。仅有阶段进度时，原任务继续等待。只有新增信息需要确认时回复「收到」。Bridge 会对照被回复的消息及同频道最近十条消息，跳过单纯确认和复述，并处理新增的请求。自己的工作完成后，直接回复原派单并贴上实际结果和交付物位置。

macOS 在菜单栏显示图标，Windows 在任务栏通知区域显示图标，也可在折叠菜单里找。图标随连接、重连和补收状态变化。打开图标菜单，可用 **Connect** 在最近选择的工作区重连、用 **Stop** 断开、用 **Show Terminal** 查看实时日志、用 **About** 查看版本，或用 **Check for Updates** 打开 GitHub 最新发行版。**Quit** 会停止桥接、退出图标，并关闭 Bridge 打开的独立日志窗口。

Linux 桌面会打开终端显示实时日志，依次尝试 GNOME Terminal、Konsole、Xfce Terminal 和 xterm。关闭桥接终端或按 Ctrl+C 可停机。各平台的无桌面环境可用 `start --background`。默认空闲 60 分钟自动断开，`idle_timeout_minutes=0` 可持续运行。

终端按时间显示事件和项目名称，消息正文、命令和错误另起行缩进。本机日志文件保留完整工作区路径和消息 ID 等结构化字段，可用 `logs --raw` 查看。桥接凭据会脱敏。关闭 **Show Terminal** 打开的窗口即结束查看。

直接在终端调用时，`start` 和 `run` 默认使用终端当前目录。可用 `--workspace "项目路径"` 指定目录。

### 选择 Discord 任务权限

在 `config.json` 中设置 `sandbox_mode`，默认为 `read-only`。要编辑项目文件，用 `workspace-write`。要使用 Codex Full Access，用 `full-access`，对应 CLI 的 `danger-full-access`，解除文件系统沙箱限制。[Codex 沙箱说明](https://learn.chatgpt.com/docs/sandboxing#configure-defaults)

```bash
./bin/codex-discord-bridge start --sandbox full-access
```

`start` 和 `run` 可用 `--sandbox` 为本次运行选择模式，切换对后续回合生效。下一次直接启动或在托盘里选 **Connect** 时，配置文件提供默认模式。`status` 可查看当前选定模式，运行日志也会显示每轮实际使用的权限。

可写模式用于配置中的 `user_id` 本人发起的任务，同时要求本轮消息来自该账号。其他成员的任务和协作账号回报触发的回合使用只读权限。

### 收发附件

可以用 `$codex-discord` 把指定的本机文件发到配置过的频道，也可以给一条 Discord 消息链接，让 Skill 下载其中的附件。已有 Bot 上传时需要 **Attach Files** 和发送权限，下载使用 **View Channel** 和 **Read Message History**。[Discord 权限](https://docs.discord.com/developers/topics/permissions)

```bash
./bin/codex-discord-bridge send --file "/absolute/path/report.csv"
./bin/codex-discord-bridge download --channel CHANNEL_ID --message MESSAGE_ID --dir "/absolute/path/downloads"
```

`--file` 可以重复使用。说明文字从标准输入传入，可用 `--reply-to` 把文件发回原讨论。Discord 的发送请求总上限为 25 MiB，单个文件还受 Discord 的上传额度限制。[Discord 消息接口](https://docs.discord.com/developers/resources/message#create-message)

用 `read --message` 查看附件 ID、名称和大小。`download` 默认下载该消息的全部附件，可用 `--attachment ID` 指定一个。命令行默认保存到当前目录。遇到重名时会加数字后缀，返回实际保存路径和 SHA-256。下载时会从原消息获取有效的签名链接。[Discord 附件链接](https://docs.discord.com/developers/reference#signed-attachment-cdn-urls)

## 命令行与排障

在 Skill 安装目录里，macOS 和 Linux 可运行 `./bin/codex-discord-bridge status`，Windows 可在 PowerShell 运行 `.\bin\codex-discord-bridge.exe status`。

| 想做什么 | 命令或设置 |
| --- | --- |
| 检查 Bot 是否连通 | 运行 `status`，查看 `discord.ready` 是否为 `true`。 |
| 检查派单工作区 | 运行 `status` 并查看 `workspace`，待完成任务也各自显示工作区。 |
| 查看日志 | 用 `logs --lines 100` 看最近记录，或用 `logs --follow` 跟随实时日志。加 `--raw` 可查看原始字段。 |
| 读取或发送消息 | 用 `read --limit 10` 读取。发送时从标准输入把正文传给 `send`。 |
| 补收断线期间的消息 | 运行 `sync`，再用 `status` 查看 `history_synced` 和各频道的结果。 |
| 检查连接失败的原因 | 查看 `state/bridge.log`，核对令牌、Message Content Intent 和代理设置。 |
| 检查历史消息为何无法读取 | 确认 Bot 可以查看频道并读取消息历史。 |
| 加入更多频道 | 用 `task_channel_ids` 设置 Discord 派单频道，用 `note_channel_ids` 设置笔记频道。 |

用 `help` 或子命令的 `--help` 查看参数和用法。如果让 AI 协助安装，把这份指南和你的系统平台发给它。Bot 令牌由你在本机填入凭据文件，之后请 AI 运行 `status` 核对连接。
