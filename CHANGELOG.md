# Changelog

## 0.0.4

### English

- Workspace & code viewing: files now open in a docked split-pane editor inside the right workspace panel by default (configurable between Docked and Floating/detached window in Settings → Preferences), with full-text workspace content search (`⇧⌘F`), a stable panel width across Files / Changes / Terminal tabs, and streamlined explorer & editor toolbars.
- Turn diff snapshots: each turn with file edits renders a compact collapsible changed-files summary card with file-type icons and line stats, opening into a closable multi-tab unified diff pane in the workspace Changes tab.
- Conversation titles & desktop polish: stored conversation titles are no longer hard-truncated with literal ellipses (legacy truncated auto-titles are automatically restored on startup), inline title editing expands cleanly across the top bar, Windows/Linux titlebars use crisp Lucide controls with maximized/restore state sync, and model-switch notices are refined.
- Agent & platform fixes: preserve ACP config switches that took effect before an RPC error, enforce Pi / Oh My Pi full-access mode consistently across chats and spaces, launch native `pi.exe` on Windows instead of the missing `pi.cmd` shim, and allow refreshing/retrying individual agent updates independently.

### 简体中文

- 工作区与文件预览：默认在右侧工作区面板以分栏内嵌方式打开多标签代码编辑器（支持在「设置 → 偏好」切换为浮层/独立窗口），新增工作区全文搜索（`⇧⌘F`），修复切换「文件 / 变更 / 终端」标签时面板宽度跳变问题，并精简了文件树与编辑器工具栏。
- 回合变更快照：包含文件修改的回合底部新增紧凑可折叠的变更文件摘要卡片（含文件类型图标与增删行数统计），点击可直接在工作区「变更」页签中以可关闭的多标签 Diff 视图查看改动快照。
- 对话标题与界面细节：不再在落盘对话标题时硬截断并写入字面量 `…`（启动时自动修复历史被截断的自动标题），顶栏双击重命名时自动放宽输入框宽度；桌面端窗口控制按钮升级为 Lucide 图标并同步最大化/还原状态，同时优化了模型切换分割提示。
- Agent 与跨平台修复：保留 RPC 报错前已实际生效的 ACP 配置切换；在对话与空间中统一遵循 Pi / Oh My Pi 的完全访问模式；修复 Windows 下 `pi-acp` 启动找不到 `pi.cmd` 的问题改为调用原生 `pi.exe`；支持单行独立刷新与重试失败的 Agent 更新。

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
