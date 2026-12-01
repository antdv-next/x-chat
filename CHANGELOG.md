# Changelog

## 0.0.1

- 首个版本：把所有本机编码 agent（Claude Code、Codex、OpenCode、Pi、Oh My Pi 与自定义 ACP agent）收进同一个工作台。
- 会话：计划、思考、工具调用、差异与终端输出实时流入对话；支持斜杠命令、图片附件、模型与思考等级切换，以及权限模式（每次询问 / 自动批准 / 完全访问）。
- 恢复与存储：对话本地持久化，支持 `session/load` 续接；流式增量、工具更新与权限结果落盘前压缩。
- 工作区：文件树右键新建 / 重命名 / 删除，CodeMirror 6 编辑器与终端并排；Git Worktree 的创建、查看变更、Squash / Merge 与清理。
- 桌面与浏览器：安装包内嵌前端与 Node sidecar；`x-chat serve` 用同一套 UI 在局域网浏览器中打开。
