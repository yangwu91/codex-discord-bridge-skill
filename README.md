# Codex Discord Bridge

`$codex-discord` 连接本机 Codex 与 Discord 上的 Muse。可以从本机开启桥接、向 Muse 提问并等待回报，也可以在 Discord 提及 @Codex 派单。桥接围绕同一讨论保存任务、回复关系和本机 Codex 会话。频道笔记存放在本机，供后续会话复用。

## 安装与更新

从 GitHub Release 或 Actions 制品下载与本机匹配的安装包并解压。下表以 `v0.1.0` 为例。 [Releases](https://github.com/yangwu91/codex-discord-bridge-skill/releases) · [Actions](https://github.com/yangwu91/codex-discord-bridge-skill/actions)

| 平台 | 安装包 | 在解压目录运行 |
| --- | --- | --- |
| Mac Intel 64 位 | `codex-discord-bridge-darwin-amd64-v0.1.0.tar.gz` | `bash ./install.sh` |
| Windows x64 | `codex-discord-bridge-windows-amd64-v0.1.0.zip` | `powershell -NoProfile -File .\install.ps1` |
| Linux x64 | `codex-discord-bridge-linux-amd64-v0.1.0.tar.gz` | `bash ./install.sh` |

Release 也提供独立可执行文件，例如 `codex-discord-bridge-windows-amd64-v0.1.0.exe`。安装包内的可执行文件沿用同一名称，安装器会将它复制成 Skill 使用的 `bin/codex-discord-bridge` 或 `bin/codex-discord-bridge.exe`。

可按同批 `SHA256SUMS` 核对下载。安装目录为 `$HOME/.agents/skills/codex-discord/`。更新时先停桥接，再运行新包的安装器。安装器初始化缺失的 `config.json`，保留已有配置、`private/` 和 `state/`。新 Codex 会话可说“打开和 Muse 的 Discord 桥接”，也可显式调用 `$codex-discord`。如果 Skill 尚未出现在列表里，可重启 Codex。 [Codex 的技能发现位置](https://learn.chatgpt.com/docs/build-skills#where-codex-loads-local-skills)

## 配置 Discord 和本机工作区

1. 在 Discord Developer Portal 为自己的应用配置 Bot，开启 **Message Content Intent**，把 Bot 加到目标服务器。为目标频道授予 **View Channel**、**Read Message History** 和 **Send Messages**。在子区发消息还需要 **Send Messages in Threads**。私有子区需要让 Bot 可访问。开启 Discord 的开发者模式后复制服务器、频道、用户和 Muse 的数字 ID。 [Discord Gateway Intents](https://docs.discord.com/developers/events/gateway#gateway-intents) · [Discord 权限](https://docs.discord.com/developers/topics/permissions)
2. 编辑安装目录中的 `config.json`。把样例中的四个 `"0"` 换成真实 ID，把 `workspace` 设为绝对项目目录。Windows JSON 路径可以使用正斜杠，如 `C:/Work/my-project`。
3. 在本机安装目录下创建 `private/credentials.json`，使用文本编辑器填写 Bot 令牌。安装器限制 `private/` 的访问，桥接在启动时保护凭据文件。凭据文件的最小格式如下。

   ```json
   {
     "bot_token": "在本机填写 Bot 令牌"
   }
   ```

4. 在本机登录 Codex CLI。默认从 `PATH` 找 `codex`，macOS 也会检查 ChatGPT 桌面应用所附的 CLI。可用 `codex_cli` 配置可执行文件的绝对路径。Windows 请选择原生 `codex.exe`。自动派单在配置的工作区启动只读 Codex 回合，采用本机登录和 CLI 的默认模型。 [Codex 非交互运行与续接](https://developers.openai.com/codex/noninteractive)

| 配置项 | 行为 |
| --- | --- |
| `guild_id`、`channel_id` | 服务器和默认协作频道 |
| `user_id`、`muse_id` | 唯一授权的 Discord 派单账号及 Muse 账号 |
| `task_channel_ids` | 主频道以外可派单的频道。收到已授权的派单时登记对应子区 |
| `note_channel_ids` | 可更新笔记的频道。省略或设为 `null` 时采用主频道。空数组关闭笔记更新 |
| `idle_timeout_minutes` | 默认 60。0 持续运行。有效新消息刷新计时，活动 Codex 回合延后停机 |
| `socks5_address` | 可选的 `host:port`，供 Discord REST 和 Gateway 共用 |

代理需要认证时，在 `private/credentials.json` 补充 `socks5_username` 和 `socks5_password`。只填写地址的主机和端口。代理故障会出现在 `status` 和 `state/bridge.log`，配置的代理继续用于重试。请选择一台机器运行同一个 Bot。

## 用法

本机 Codex 里可以直接说：

- “打开和 Muse 的 Discord 桥接。”
- “看看桥接状态，补收离线消息。”
- “按这个频道的规则问 Muse 回测结果，缺成本口径就让它补充。”
- “记住这条频道规则，整理上次之后的历史。”
- “查看这个频道的笔记，然后关闭桥接。”

桌面启动时桥接程序使用独立窗口。窗口关闭、Ctrl+C 或 `stop` 都会停止。无桌面时使用 `start --background`，也可在自己的终端运行 `run`。连接状态和各频道补收状态分别呈现，先确认连接，再根据任务等待补收完成。首次运行以本次启动为基线，之前的消息历史仍可读取。之后重连会补收主频道、配置频道和已登记子区。有未完成的任务时，使用原机器续接已有 Codex 会话。

### Discord 派单

配置中的用户可在派单频道真实提及 @Codex，例如“@Codex 请核对这批回测是否计入交易成本”。Codex 向 Muse 说明范围和证据要求。Muse 用 Discord 的“回复”功能回应具体要求。需要更多证据时 Codex 在原讨论追问，需要缩小或扩大范围时交由用户决定。任务在等待 Muse 时可随桥接停机，重启会补收已关联的回复。

### 频道笔记

在已启用笔记的频道，可说“请 @Codex 记住：采用日线收盘价”，或“@Codex 整理本频道的规则和目标”。引用已有消息时，直接回复同频道消息并写“@Codex 记住”。明确的“整理”请求支持最近 N 条、最近 N 天、UTC 日期区间和同频道的消息链接。

首次整理会查看最多 50 条置顶和 50 条近期消息。再整理时从此前进度增量读取。指定区间可另行重整，每次最多 500 条。笔记保存在 `state/channels/<服务器ID>/<频道ID>/CONTEXT.md`。重要条目附原消息链接，已知编辑或删除会标为待复核。自动派单和本机会话都可以使用所属频道的笔记。子区采用上级频道笔记，并按当前任务的授权和口径处理。

### 命令示例

macOS 或 Linux 可在终端用以下命令。Windows 对应程序是用户级安装目录内的 `bin\codex-discord-bridge.exe`。

```bash
bridge="$HOME/.agents/skills/codex-discord/bin/codex-discord-bridge"
"$bridge" start
"$bridge" status
"$bridge" sync
"$bridge" read --limit 10
printf '%s' '请给出样本窗口和交易成本假设。' | "$bridge" send --notify-muse
"$bridge" wait --reply-to <returned_message_id> --timeout 120
"$bridge" organize
"$bridge" note-status --job <returned_job_id>
"$bridge" notes
"$bridge" stop
```

将示例的尖括号占位项替换为上一条命令返回的值。通过 stdin 传递 UTF-8 文本。Windows PowerShell 5.1 使用管道时运行 `$OutputEncoding = [System.Text.UTF8Encoding]::new($false)`。用 `--channel ID` 指定已授权频道，用 `--help` 查看各子命令参数。命令响应为 JSON。等待超时返回退出码 2。

## 排障

| 现象 | 核对 |
| --- | --- |
| 已运行但 Discord 未连接 | 查看 `status` 中的连接错误和 `state/bridge.log`，检查代理、Bot 令牌和 Message Content Intent |
| 连接正常但补收未完成 | 查看 `status` 中对应频道的错误，核对频道和子区的查看及历史读取权限后运行 `sync` |
| 任务等待 Muse | 确认 Muse 用 Discord 回复功能关联当前请求，检查频道和回复账号 |
| Codex 回合需要处理 | 核对 `workspace`、`codex_cli`、本机登录及可用额度。修复后运行 `sync` 或重启桥接继续 |
| macOS 启动回落到后台 | 查看 `start` 的提示。可在系统设置中允许自动化控制 Terminal，或在终端运行 `run` |
| Windows 更新提示文件被占用 | 运行 `stop` 并确认已停机，然后重新运行安装器 |
| 笔记请求需要处理 | 查看 `note-status` 的失败原因。源消息不可读取时保留原笔记和进度 |

## 构建和发布

GitHub Actions 采用 `go.mod` 固定的 Go 版本。CI 在 Linux 跑一次 `go test ./...`，并以 `CGO_ENABLED=0` 交叉构建三个 x64 平台。手动运行 **Build and verify** 可下载制品。推送 `v0.1.0` 一类的版本标签会发布三个安装包、三个独立可执行文件及 `SHA256SUMS`。 [GitHub Actions 构建 Go](https://docs.github.com/en/actions/tutorials/build-and-test-code/go)

如果本机已有 Go，可用 `bash scripts/package.sh dist v0.1.0` 生成同格式的发布文件。省略版本时使用当前提交对应的标签，未打标签时使用 `v0.0.0-dev`。自动用例使用模拟 Discord 事件、SOCKS5 和 Codex 回合。实机验收可用真实 Bot，在三个平台已登录的新 Codex 会话中验证启停、联系 Muse、补收和频道笔记。
