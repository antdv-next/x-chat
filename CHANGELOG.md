# Changelog

## 0.0.3

### English

- Agent install & upgrade: installation and upgrade commands now stream live output (including carriage-return progress updates and the exact command being run) into a copyable log panel with elapsed time, an indeterminate progress bar, a 30-minute timeout, and a cancel button that cleanly terminates the full process tree on both Unix and Windows.
- Mid-conversation provider switching: regular chats can now switch to another ACP agent and model mid-conversation without losing continuity; the next message automatically carries a compact `<handoff-context>` summary of prior turns (collapsible in the UI), each turn retains the avatar and name of the agent that answered it, and failed turns can be retried directly after switching.

### 简体中文

- Agent 安装与更新：安装和更新统一接入实时流式日志（兼容 `\r` 进度刷新，首行显示实际执行命令，支持复制日志）、流动进度条与已用时计时、30 分钟超时保护，以及随时取消下载/更新并清理完整进程树（兼容 Unix 与 Windows，避免闪黑窗或进程残留）。
- 对话中切换供应商与模型：普通对话已放开中途切换其他 ACP Agent 与模型，不再局限于初始供应商；切换后下一条消息会自动携带近期对话与工具调用摘要（`<handoff-context>`，界面可折叠查看），历史回合保留当时回复的 Agent 图标与名称，失败回合也可切换供应商后直接重试。

## 0.0.2

### English

- Antigravity: the Google Antigravity CLI (`agy acp`) joins the agent list, with its own icon and colour, and is detected and upgraded through mise or Homebrew like the other agents.
- App updates: desktop builds check the GitHub releases once a day and offer to install a newer version; "Check for Updates…" in the app menu and the button in Settings → Preferences check on demand.
- Models: credit multipliers written without an `x` are parsed, and models that share a name are told apart by their provider.

### 简体中文

- Antigravity：Google Antigravity CLI（`agy acp`）加入 Agent 列表，带独立图标与配色，并可像其他 Agent 一样通过 mise 或 Homebrew 检测与升级。
- 应用更新：桌面版每天自动检查 GitHub Releases，发现新版本可直接安装；应用菜单的「Check for Updates…」与设置 → 偏好中的「检查更新」可手动触发。
- 模型：支持不带 `x` 的倍率写法，同名模型按供应商区分。

## 0.0.1

### English

- First release: every coding agent on your machine (Claude Code, Codex, OpenCode, Pi, Oh My Pi, and custom ACP agents) in one workbench.
- Conversations: plans, thinking, tool calls, diffs, and terminal output stream into the transcript; slash commands, image attachments, model and thinking-level switching, and permission modes (ask every time / auto-approve / full access).
- Resume and storage: conversations persist locally and resume through `session/load`; streaming deltas, tool updates, and permission results are compacted before saving.
- Workspace: create, rename, and delete files or folders from the file tree; CodeMirror 6 editor and terminal side by side; create Git worktrees, review changes, squash or merge, and clean up.
- Desktop and browser: the installers embed the frontend and the Node sidecar; `x-chat serve` opens the same UI in a browser on your LAN.

### 简体中文

- 首个版本：把所有本机编码 agent（Claude Code、Codex、OpenCode、Pi、Oh My Pi 与自定义 ACP agent）收进同一个工作台。
- 会话：计划、思考、工具调用、差异与终端输出实时流入对话；支持斜杠命令、图片附件、模型与思考等级切换，以及权限模式（每次询问 / 自动批准 / 完全访问）。
- 恢复与存储：对话本地持久化，支持 `session/load` 续接；流式增量、工具更新与权限结果落盘前压缩。
- 工作区：文件树右键新建 / 重命名 / 删除，CodeMirror 6 编辑器与终端并排；Git Worktree 的创建、查看变更、Squash / Merge 与清理。
- 桌面与浏览器：安装包内嵌前端与 Node sidecar；`x-chat serve` 用同一套 UI 在局域网浏览器中打开。
