export type Mode = "chat" | "bot" | "space";
export type Status = "need" | "run" | "err" | "unseen" | "done";

export interface Session {
  id: string;
  title: string;
  agent: string;
  status: Status;
  time: string;
  preview?: string;
  pinned?: boolean;
  wt?: string;
  project?: string;
  bot?: string;
  space?: string;
}

export interface Folder {
  id: string;
  name: string;
  sub?: string;
  avatar?: string;
  color?: string;
  stack?: [string, string][];
  live?: "need" | "run" | null;
  sessions: Session[];
  archived?: string[];
}

export interface Dimension {
  key: string;
  label: string;
  field?: "project" | "bot" | "space" | "agent" | "status";
  options: [string, string][];
}

export interface Section {
  key: string;
  title: string;
  sub?: string;
  kind: "folders" | "flat";
  add?: string;
  items?: Folder[];
  sessions?: Session[];
}

export interface Column {
  mode: Mode;
  title: string;
  primary: { label: string; icon: string; kbd?: string };
  dims: Dimension[];
  sections: Section[];
}

const S = (id: string, title: string, o: Partial<Session> = {}): Session => ({
  id,
  title,
  agent: "Claude Code",
  status: "done",
  time: "1d",
  ...o,
});

const STATUS_OPTIONS: [string, string][] = [
  ["need", "待确认"],
  ["run", "运行中"],
  ["err", "失败"],
  ["unseen", "已完成未读"],
];

export const COLUMNS: Column[] = [
  {
    mode: "chat",
    title: "对话",
    primary: { label: "新对话", icon: "lucide:square-pen", kbd: "⌘N" },
    dims: [
      { key: "project", label: "项目", field: "project", options: [["x-chat", "x-chat"], ["acp-hub", "acp-hub"], ["notes", "notes"]] },
      { key: "agent", label: "Agent", field: "agent", options: [["Claude Code", "Claude Code"], ["Codex", "Codex"], ["Pi", "Pi"]] },
      { key: "status", label: "状态", field: "status", options: STATUS_OPTIONS },
    ],
    sections: [
      {
        key: "projects",
        title: "项目",
        kind: "folders",
        add: "添加项目",
        items: [
          {
            id: "x-chat",
            name: "x-chat",
            sub: "~/dev/oss/x-chat",
            sessions: [
              S("c1", "重构侧栏会话列表", { status: "run", wt: "feat/sidebar", time: "2m", pinned: true }),
              S("c2", "ACP 权限弹层交互", { status: "need", time: "18m" }),
              S("c3", "tool_call_update 折叠错了", { agent: "Codex", status: "err", time: "1h" }),
              S("c4", "v0.0.15 发布清单", { status: "unseen", time: "3h" }),
              S("c5", "主题 token 梳理", { agent: "Pi", time: "昨天" }),
              S("c6", "远端配对 E2EE 握手", { time: "2d" }),
              S("c7", "工作区 diff 面板", { agent: "Codex", wt: "wt:diff", time: "3d" }),
            ],
          },
          {
            id: "acp-hub",
            name: "acp-hub",
            sub: "~/dev/oss/acp-hub",
            sessions: [
              S("c8", "adapter-claude 流式补全", { agent: "Codex", status: "run", time: "9m" }),
              S("c9", "session/update 事件顺序", { status: "need", time: "2h" }),
              S("c10", "NDJSON 分片边界", { time: "4d" }),
            ],
          },
          {
            id: "notes",
            name: "notes",
            sub: "~/dev/notes",
            sessions: [
              S("c11", "周报模板", { agent: "Pi", time: "5d" }),
              S("c12", "读书摘录整理", { time: "上周" }),
            ],
          },
        ],
      },
      {
        key: "recent",
        title: "最近",
        sub: "未关联项目",
        kind: "flat",
        sessions: [
          S("c13", "聊聊 v2 的导航结构", { status: "unseen", time: "5m" }),
          S("c14", "把 README 翻译成英文", { agent: "Codex", time: "昨天" }),
          S("c15", "周末计划", { agent: "Pi", time: "3d" }),
        ],
      },
    ],
  },
  {
    mode: "bot",
    title: "Bot",
    primary: { label: "新建 Bot", icon: "lucide:bot" },
    dims: [
      { key: "bot", label: "Bot", field: "bot", options: [["小助手", "小助手"], ["Code Reviewer", "Code Reviewer"], ["运维值班", "运维值班"]] },
      { key: "agent", label: "Agent", field: "agent", options: [["Claude Code", "Claude Code"], ["Codex", "Codex"]] },
      { key: "status", label: "状态", field: "status", options: STATUS_OPTIONS },
    ],
    sections: [
      {
        key: "bots",
        title: "我的 Bot",
        kind: "folders",
        add: "新建 Bot",
        items: [
          {
            id: "b1",
            name: "小助手",
            sub: "日常问答与写作",
            avatar: "小",
            color: "#6366f1",
            live: "run",
            sessions: [
              S("b1a", "把这份合同改成要点", { bot: "小助手", status: "run", time: "1m" }),
              S("b1b", "周报润色", { bot: "小助手", status: "unseen", time: "40m" }),
              S("b1c", "会议纪要模板", { bot: "小助手", time: "昨天" }),
              S("b1d", "邮件回复语气", { bot: "小助手", time: "2d" }),
              S("b1e", "旅行清单", { bot: "小助手", time: "6d" }),
            ],
          },
          {
            id: "b2",
            name: "Code Reviewer",
            sub: "PR 审查与回归风险",
            avatar: "CR",
            color: "#0ea5e9",
            live: "need",
            sessions: [
              S("b2a", "审查 #482 权限改动", { bot: "Code Reviewer", status: "need", time: "12m" }),
              S("b2b", "审查 #479 迁移脚本", { bot: "Code Reviewer", status: "err", time: "5h" }),
              S("b2c", "回归风险清单", { bot: "Code Reviewer", time: "3d" }),
            ],
          },
          { id: "b3", name: "运维值班", sub: "告警排查", avatar: "运", color: "#f59e0b", live: null, sessions: [] },
        ],
      },
      {
        key: "recent",
        title: "最近",
        sub: "跨 Bot",
        kind: "flat",
        sessions: [
          S("b1a", "把这份合同改成要点", { bot: "小助手", status: "run", time: "1m" }),
          S("b2a", "审查 #482 权限改动", { bot: "Code Reviewer", status: "need", time: "12m" }),
          S("b1b", "周报润色", { bot: "小助手", status: "unseen", time: "40m" }),
        ],
      },
    ],
  },
  {
    mode: "space",
    title: "协作空间",
    primary: { label: "新建协作空间", icon: "lucide:orbit" },
    dims: [
      { key: "space", label: "空间", field: "space", options: [["官网改版", "官网改版"], ["数据看板", "数据看板"], ["写周报", "写周报"]] },
      { key: "status", label: "状态", field: "status", options: STATUS_OPTIONS },
    ],
    sections: [
      {
        key: "spaces",
        title: "协作空间",
        kind: "folders",
        add: "新建协作空间",
        items: [
          {
            id: "s1",
            name: "官网改版",
            sub: "~/dev/site",
            stack: [
              ["L", "#111827"],
              ["设", "#ec4899"],
              ["前", "#6366f1"],
            ],
            live: "run",
            sessions: [
              S("s1a", "首页首屏重排", { space: "官网改版", status: "run", time: "3m", preview: "Leader：把首屏拆成三段，交给设计…" }),
              S("s1b", "定价页文案", { space: "官网改版", status: "need", time: "25m", preview: "等待你确认是否改用新价格表" }),
              S("s1c", "SEO 迁移清单", { space: "官网改版", time: "昨天", preview: "已产出 12 条 301 规则" }),
              S("s1d", "字体与配色对齐", { space: "官网改版", time: "3d", preview: "统一到 tokens.css" }),
              S("s1e", "旧版截图归档", { space: "官网改版", time: "5d", preview: "已存入 assets/legacy" }),
            ],
            archived: ["改版前的调研", "竞品对比"],
          },
          {
            id: "s2",
            name: "数据看板",
            sub: "~/dev/dash",
            stack: [
              ["L", "#111827"],
              ["数", "#10b981"],
            ],
            live: "need",
            sessions: [
              S("s2a", "留存口径对齐", { space: "数据看板", status: "need", time: "1h", preview: "两个 Bot 对口径有分歧，需要你定" }),
              S("s2b", "指标字典", { space: "数据看板", time: "2d", preview: "已写入 MEMORY.md" }),
            ],
            archived: ["埋点盘点"],
          },
          {
            id: "s3",
            name: "写周报",
            sub: "未绑定目录",
            stack: [
              ["L", "#111827"],
              ["写", "#f59e0b"],
            ],
            live: null,
            sessions: [],
          },
        ],
      },
      {
        key: "recent",
        title: "最近",
        sub: "跨空间",
        kind: "flat",
        sessions: [
          S("s1a", "首页首屏重排", { space: "官网改版", status: "run", time: "3m" }),
          S("s1b", "定价页文案", { space: "官网改版", status: "need", time: "25m" }),
          S("s2a", "留存口径对齐", { space: "数据看板", status: "need", time: "1h" }),
        ],
      },
    ],
  },
];

// Folder membership is the source of truth for the grouping dimension.
for (const col of COLUMNS) {
  for (const sec of col.sections) {
    for (const folder of sec.items ?? []) {
      for (const sess of folder.sessions) {
        for (const dim of col.dims) {
          if (dim.field && !sess[dim.field]) (sess as unknown as Record<string, unknown>)[dim.field] = folder.name;
        }
      }
    }
  }
}

export const MODES: { mode: Mode; icon: string; label: string }[] = [
  { mode: "chat", icon: "lucide:messages-circle", label: "普通对话" },
  { mode: "bot", icon: "lucide:bot", label: "AI Bot" },
  { mode: "space", icon: "lucide:atom", label: "协作空间" },
];

export const NOTIFS = [
  { kind: "need", icon: "lucide:circle-alert", title: "等待确认：执行 rm -rf dist", sub: "x-chat · 重构侧栏会话列表 · 2m" },
  { kind: "need", icon: "lucide:circle-alert", title: "等待确认：改用新价格表", sub: "协作空间 · 官网改版 · 25m" },
  { kind: "ok", icon: "lucide:check", title: "已完成：v0.0.15 发布清单", sub: "x-chat · 3h" },
  { kind: "err", icon: "lucide:x", title: "失败：tool_call_update 折叠错了", sub: "x-chat · 1h" },
] as const;

export const STATUS_LABEL: Record<Status, string> = {
  need: "待确认",
  run: "运行中",
  err: "失败",
  unseen: "已完成",
  done: "",
};
