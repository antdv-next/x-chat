# Changelog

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
