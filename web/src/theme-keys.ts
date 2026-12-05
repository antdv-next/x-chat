import type { ComputedRef, InjectionKey } from "vue";

/** Whether the page is dark, for components rendered by markdown. */
export const markdownDarkKey: InjectionKey<ComputedRef<boolean>> = Symbol("markdown-dark");

export type SpaceDispatchRunState = "pending" | "running" | "done" | "failed";

export interface SpaceMentionInfo {
  kind: "you" | "member";
  name: string;
  botId?: string;
  avatar?: string;
  description?: string;
  /** Dispatched task for this member in the current bot_run, if any. */
  task?: string;
  /** Live execution state of the dispatched run (or member status). */
  state?: SpaceDispatchRunState;
  /** Worker runId to jump to when clicked, if the reply exists in the feed. */
  replyRunId?: string;
}

export interface SpaceMarkdownContext {
  resolveMention: (name: string, runId?: string) => SpaceMentionInfo | null;
  onSelectMention: (info: SpaceMentionInfo) => void;
}

/** Space collaboration metadata & handlers for inline markdown @mentions. */
export const spaceMarkdownKey: InjectionKey<SpaceMarkdownContext> = Symbol("space-markdown");

/** Current bot_run id owning a TextBlock inside SpaceView. */
export const markdownRunIdKey: InjectionKey<ComputedRef<string>> = Symbol("markdown-run-id");
