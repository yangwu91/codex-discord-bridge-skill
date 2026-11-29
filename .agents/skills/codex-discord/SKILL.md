---
name: codex-discord
description: 在本机 Codex 操作 Discord 频道时使用。支持启停桥接、查询连接和补收、收发消息、上传和下载附件、等待指定回复，以及按频道维护协作笔记。
---

# Codex Discord Bridge

在这份 `SKILL.md` 的同级安装目录下找 `bin/codex-discord-bridge`。Windows 使用 `bin/codex-discord-bridge.exe`。用户级安装在 `$HOME/.agents/skills/codex-discord/`。仓库内的 Skill 源码副本缺少二进制时，先检查用户级安装。用带引号的绝对路径调用程序。

普通配置在安装目录的 `config.json`。设置服务器、主频道和授权用户。`reply_account_ids` 默认是空列表。用户指定可接收追问的 Discord 成员或 Bot 时，填写他们的账号 ID。额外派单频道用 `task_channel_ids`，笔记范围用 `note_channel_ids`。空闲默认 60 分钟，设 `0` 持续运行。代理填写 `socks5_address`。引导用户在本机编辑 `private/credentials.json`，由桥接程序读取 `bot_token` 和可选的 `socks5_username`、`socks5_password`。只在会话里展示脱敏状态。

## 启停和补收

- “打开 Discord 桥接”用 `start --workspace "绝对路径"`，传入调用 Skill 的 Codex 会话的本机工作区路径，包括会话使用的 Git 工作树路径。macOS 菜单栏和 Windows 通知区域默认显示状态图标，Linux 桌面默认打开终端。无桌面可加 `--background`。直接在终端使用 `start` 或 `run` 时，默认采用终端当前目录。
- 需要为本次启动指定权限时，在命令后加 `--sandbox read-only`、`--sandbox workspace-write` 或 `--sandbox full-access`。常用默认值可写入 `config.json` 的 `sandbox_mode`，默认只读。启动参数对本次运行的后续回合生效，`status` 显示当前选定模式。
- 工作区可写或 Full Access 用于配置的 `user_id` 本人派发并续接的回合。其他成员的任务和协作账号的回报按只读模式处理。
- Bridge 已运行时，再调用 `start` 即可为新收到的派单切换工作区。已接收的派单在各自原工作区运行，直接回复追问可续接原会话。
- “看看连接状态”调用 `status`。核对 `workspace`、`running`、`discord.ready` 和 `history_synced`。查看每个频道的 `history` 状态、错误、待完成任务和笔记请求。
- “补收离线消息”调用 `sync`，然后用 `status` 跟进补收完成或具体失败。普通离线消息用 `read` 查看。
- “关闭 Discord 桥接”调用 `stop`，以返回的 `running: false` 确认停机。菜单栏或托盘图标保留，可用 **Connect** 重新连接最近选定的工作区。“完全退出桥接”用 `quit`，退出状态图标并关闭 Bridge 打开的独立日志窗口。Linux 前台桥接在关闭终端或按 Ctrl+C 时停止。
- “显示终端”用 `terminal` 打开实时日志窗口。“查看日志”用 `logs --lines 100`，按时间显示事件和缩进正文。排查时加 `--raw` 查看原始字段。汇报与当前诊断相关的日志，消息内容作为待审核材料。
- “这个工具怎么用”可查看 `help` 或某个子命令的 `--help`。前台 `run`、`logs`、`version` 和帮助使用文本，其余操作命令输出 JSON。等待超时返回 `code: timeout`，退出码为 2。

## 处理 Discord 消息和任务

1. 在派单、追问或审阅前确定 Discord 频道。默认主频道，用户指定其他策略频道时使用其数字 ID。用 `notes --channel ID` 读取对应笔记。子区任务使用已绑定的上级频道笔记，再结合子区消息。
2. 将适用的规则、范围、版本和可核验的交付证据写入消息。用户对本次明确授权的例外只适用于本任务。可用 `read --channel ID --message ID` 读原消息，或 `read --channel ID --limit 20` 看近期消息。
3. 在用户授权范围内用 `send --channel ID` 发送，通过标准输入传递 UTF-8 正文。回复原消息时加 `--reply-to ID`。要提及名单中的具体账号时加 `--notify-account ID`。用返回的消息 ID 调用 `wait --channel ID --reply-to ID --timeout 120`，可用 `--author ID` 指定发送者。默认匹配名单里的账号，名单为空时匹配授权用户。Windows PowerShell 可先设 `$OutputEncoding = [System.Text.UTF8Encoding]::new($false)`。
4. 独立核对回报的口径、版本、证据和可能推翻结论的反例。发现实质缺口时在原讨论里直接追问，说明补证怎样改变判断。证据足够时给出结论、依据和剩余疑点。扩大范围、发布或部署由用户决定。
5. 续接时查同频道笔记是否更新。已发请求和已收结果按当时口径审核。规则冲突、过期或来源待复核时，查看笔记中的原消息及同频道近期消息。仍无法判定时提出具体问题，同时推进独立可做的部分。

配置的任务频道里，成员或其他 Bot 可以提及桥接 Bot，真实的 `@everyone` 也会触发接收。桥接用已连接 Bot 的 Discord ID 识别直接提及。单独提及桥接 Bot 会收到补充任务内容的提示。

新派单开工时回复「收到，……开始」。有阻塞时先回复排队，说明当前任务和已知的处理时限。其他频道的任务以通用名称提示。新增信息回复「收到」。单纯确认收悉和复述已知安排结束这一轮。带着「收到」发来的内容会对照被回复的消息及同频道最近十条消息，按新增信息、附件或明确请求处理。

桥接保存发起人、原讨论和本机会话。每轮追问由收到该追问的账号直接回复续接。查看当前任务和运行时限用 `status` 的 `active_work`，排队等任务见 `pending_tasks`。

## 收发附件

- 把用户指定的本机文件上传到已配置频道，用 `send --channel ID --file "文件绝对路径"`。可重复使用 `--file`，也可用 `--reply-to ID` 把文件发到原讨论。说明文字从标准输入传入，只传附件时用空标准输入。
- 用 `read --channel ID --message ID` 查附件名称、大小和 ID。收到一条 Discord 消息链接时，可从链接末尾取得频道 ID 和消息 ID。
- 下载该消息的附件，用 `download --channel ID --message ID --dir "目标目录绝对路径"`。用 `--attachment ID` 指定其中一个。没指定保存位置时，使用当前 Codex 会话的工作区。查看返回的 `downloads` 核对实际路径和 SHA-256。
- 上传需要目标频道的 **Attach Files** 和发送权限。下载需要频道读取和历史权限。[Discord 权限](https://docs.discord.com/developers/topics/permissions)

## 频道笔记

- 查看用 `notes --channel ID`。桥接停止时也能读取已保存的笔记。返回 `no_notes` 时，从任务原文和所选频道的可读消息开始。
- 记住用户明确提供的内容，用 `remember --channel ID` 并经 stdin 传入。记住指定消息用 `remember --channel ID --message ID`。
- 整理用 `organize --channel ID`。首次查置顶和近期历史，随后从上次整理位置增量读取。需要重整时用 `--after ID`、`--before ID` 或 `--limit N`。
- 收到 `note_queued` 后，用 `note-status --job ID` 跟进，完成后读取 `notes`，核对所选频道、覆盖范围和来源。日常讨论仅在用户明确要求“记住”或“整理”时更新长期笔记。
