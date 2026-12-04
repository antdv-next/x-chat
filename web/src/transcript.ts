// Folds a conversation's event stream into turns for display. The same
// reducer runs over the stored transcript and over live pushes, so a
// conversation looks the same while streaming and after a reload.
import type {
  Block,
  HostEvent,
  PermissionOption,
  PlanEntry,
  SpaceDispatchEntry,
  SpaceEvent,
  SpaceMention,
  ToolCall,
} from "./types";

export type Segment =
  | { kind: "thought"; id: string; text: string; startedAt: number; endedAt?: number }
  | { kind: "text"; id: string; text: string }
  | { kind: "tools"; id: string; calls: ToolCall[] }
  | { kind: "plan"; id: string; entries: PlanEntry[] }
  | { kind: "dispatch"; id: string; batchId?: string; dispatches: SpaceDispatchEntry[] }
  | {
      kind: "permission";
      id: string;
      requestId: string;
      toolCall?: ToolCall;
      options: PermissionOption[];
      resolved?: { optionId: string | null; auto?: boolean };
    }
  | { kind: "notice"; id: string; level: "info" | "warn" | "error"; text: string; agentId?: string; agentName?: string };

export interface Turn {
  id: string;
  user: { blocks: Block[]; t: number } | null;
  agentId?: string;
  agentName?: string;
  segments: Segment[];
  startedAt: number;
  end: { stopReason: string; error?: string; durationMs?: number; t: number } | null;
}

export interface Transcript {
  turns: Turn[];
  /** Bumped on every change, for cheap watchers (auto-scroll). */
  version: number;
}

let seq = 0;
const sid = () => `s${++seq}`;

export function emptyTranscript(): Transcript {
  return { turns: [], version: 0 };
}

function currentTurn(tr: Transcript, t: number): Turn {
  let turn = tr.turns[tr.turns.length - 1];
  if (!turn) {
    turn = { id: sid(), user: null, segments: [], startedAt: t, end: null };
    tr.turns.push(turn);
    return turn;
  }
  if (turn.end) {
    // Output that arrives just after its turn ended (a late frame, or a
    // duplicate push) belongs to that turn, not to a new empty one.
    if (t - turn.end.t < 2000) return turn;
    turn = { id: sid(), user: null, segments: [], startedAt: t, end: null };
    tr.turns.push(turn);
  }
  return turn;
}

function closeThought(turn: Turn, t: number) {
  const last = turn.segments[turn.segments.length - 1];
  if (last?.kind === "thought" && !last.endedAt) last.endedAt = t;
}

function findCall(turn: Turn, id: string): { seg: Extract<Segment, { kind: "tools" }>; index: number } | null {
  for (let i = turn.segments.length - 1; i >= 0; i--) {
    const seg = turn.segments[i];
    if (seg.kind !== "tools") continue;
    const index = seg.calls.findIndex((c) => c.toolCallId === id);
    if (index >= 0) return { seg, index };
  }
  return null;
}

export function apply(tr: Transcript, events: HostEvent[]): void {
  for (const e of events) applyOne(tr, e);
  tr.version++;
}

function applyOne(tr: Transcript, e: HostEvent): void {
  const t = e.t ?? Date.now();
  switch (e.type) {
    case "user_message": {
      if (e.id && tr.turns.some((turn) => turn.id === e.id)) return;
      const prev = tr.turns[tr.turns.length - 1];
      if (prev && !prev.end) {
        closeThought(prev, t);
        prev.end = { stopReason: "end_turn", t };
      }
      tr.turns.push({
        id: e.id || sid(),
        user: { blocks: e.blocks, t },
        agentId: e.agentId,
        agentName: e.agentName,
        segments: [],
        startedAt: t,
        end: null,
      });
      return;
    }
    case "thought_delta": {
      const turn = currentTurn(tr, t);
      const last = turn.segments[turn.segments.length - 1];
      if (last?.kind === "thought" && !last.endedAt) last.text += e.text;
      else turn.segments.push({ kind: "thought", id: sid(), text: e.text, startedAt: t });
      return;
    }
    case "message_delta": {
      const turn = currentTurn(tr, t);
      closeThought(turn, t);
      const last = turn.segments[turn.segments.length - 1];
      if (last?.kind === "text") last.text += e.text;
      else turn.segments.push({ kind: "text", id: sid(), text: e.text });
      return;
    }
    case "tool_call":
    case "tool_call_update": {
      const turn = currentTurn(tr, t);
      closeThought(turn, t);
      const found = findCall(turn, e.toolCall.toolCallId);
      if (found) {
        found.seg.calls[found.index] = { ...found.seg.calls[found.index], ...e.toolCall };
        return;
      }
      const last = turn.segments[turn.segments.length - 1];
      if (last?.kind === "tools") last.calls.push({ ...e.toolCall });
      else turn.segments.push({ kind: "tools", id: sid(), calls: [{ ...e.toolCall }] });
      return;
    }
    case "plan": {
      const turn = currentTurn(tr, t);
      const existing = turn.segments.find((s) => s.kind === "plan");
      if (existing && existing.kind === "plan") existing.entries = e.entries;
      else {
        closeThought(turn, t);
        turn.segments.push({ kind: "plan", id: sid(), entries: e.entries });
      }
      return;
    }
    case "permission_request": {
      const turn = currentTurn(tr, t);
      closeThought(turn, t);
      turn.segments.push({
        kind: "permission",
        id: sid(),
        requestId: e.requestId,
        toolCall: e.toolCall,
        options: e.options,
        resolved: e.resolved,
      });
      return;
    }
    case "permission_resolved": {
      for (let i = tr.turns.length - 1; i >= 0; i--) {
        const seg = tr.turns[i].segments.find((s) => s.kind === "permission" && s.requestId === e.requestId);
        if (seg && seg.kind === "permission") {
          seg.resolved = { optionId: e.optionId, auto: e.auto };
          return;
        }
      }
      return;
    }
    case "agent_error": {
      const turn = currentTurn(tr, t);
      turn.segments.push({ kind: "notice", id: sid(), level: "error", text: e.message });
      return;
    }
    case "notice": {
      const turn = tr.turns[tr.turns.length - 1];
      const seg: Extract<Segment, { kind: "notice" }> = {
        kind: "notice",
        id: sid(),
        level: e.level,
        text: e.text,
        agentId: e.agentId,
        agentName: e.agentName,
      };
      if (turn && !turn.end) {
        const lastSeg = turn.segments[turn.segments.length - 1];
        if (lastSeg?.kind === "notice" && lastSeg.text === e.text) return;
        turn.segments.push(seg);
      } else {
        const lastSeg = turn?.segments[turn.segments.length - 1];
        if (lastSeg?.kind === "notice" && lastSeg.text === e.text) return;
        tr.turns.push({
          id: sid(),
          user: null,
          agentId: e.agentId,
          agentName: e.agentName,
          segments: [seg],
          startedAt: t,
          end: { stopReason: "notice", t },
        });
      }
      return;
    }
    case "turn_end": {
      const last = tr.turns[tr.turns.length - 1];
      if (last?.end) return; // a repeated end for a turn already closed
      const turn = currentTurn(tr, t);
      closeThought(turn, t);
      // An unanswered permission request can't be answered any more.
      for (const seg of turn.segments) {
        if (seg.kind === "permission" && !seg.resolved) seg.resolved = { optionId: null };
        if (seg.kind === "tools")
          for (const c of seg.calls)
            if (c.status === "pending" || c.status === "in_progress") c.status = e.stopReason === "end_turn" ? "completed" : "failed";
      }
      turn.end = { stopReason: e.stopReason, error: e.error, durationMs: e.durationMs, t };
      return;
    }
    default:
      return;
  }
}

/** The plain text of a turn's answer, for copying. */
export function answerText(turn: Turn): string {
  return turn.segments
    .filter((s): s is Extract<Segment, { kind: "text" }> => s.kind === "text")
    .map((s) => s.text)
    .join("\n\n")
    .trim();
}

export function userText(blocks: Block[]): string {
  return blocks
    .filter((b): b is Extract<Block, { type: "text" }> => b.type === "text")
    .map((b) => b.text)
    .join("");
}

// ------------------------------------------------------ Space (Group Chat) reducer

export type SpaceItem =
  | {
      kind: "user";
      id: string;
      blocks: Block[];
      mentions?: SpaceMention[];
      t: number;
    }
  | {
      kind: "bot_run";
      id: string; // runId
      botId: string;
      botName: string;
      agentId?: string;
      agentName?: string;
      isLead?: boolean;
      source?: string;
      task?: string;
      dispatchedBy?: string;
      segments: Segment[];
      startedAt: number;
      end: { stopReason: string; error?: string; durationMs?: number; t: number } | null;
    }
  | {
      kind: "notice";
      id: string;
      level: "info" | "warn" | "error";
      text: string;
      t: number;
    };

export interface SpaceTranscript {
  items: SpaceItem[];
  version: number;
}

export function emptySpaceTranscript(): SpaceTranscript {
  return { items: [], version: 0 };
}

function findBotRun(tr: SpaceTranscript, runId?: string, botId?: string): Extract<SpaceItem, { kind: "bot_run" }> | null {
  if (runId) {
    for (let i = tr.items.length - 1; i >= 0; i--) {
      const it = tr.items[i];
      if (it.kind === "bot_run" && it.id === runId) return it;
    }
  }
  if (botId) {
    for (let i = tr.items.length - 1; i >= 0; i--) {
      const it = tr.items[i];
      if (it.kind === "bot_run" && it.botId === botId && !it.end) return it;
    }
  }
  return null;
}

// Stream events can outlive their run: agents like CodeBuddy keep producing
// after the host already closed the run, and those late deltas arrive without
// a runId (or with none matching an open run). Attach them to the bot's most
// recent run — live push and archive replay share this path, so late output
// stays visible in both instead of silently disappearing.
function findBotRunForStream(tr: SpaceTranscript, runId?: string, botId?: string): Extract<SpaceItem, { kind: "bot_run" }> | null {
  const run = findBotRun(tr, runId, botId);
  if (run) return run;
  if (botId) {
    for (let i = tr.items.length - 1; i >= 0; i--) {
      const it = tr.items[i];
      if (it.kind === "bot_run" && it.botId === botId) return it;
    }
  }
  return null;
}

function closeRunThought(run: Extract<SpaceItem, { kind: "bot_run" }>, t: number) {
  const last = run.segments[run.segments.length - 1];
  if (last?.kind === "thought" && !last.endedAt) last.endedAt = t;
}

function findRunCall(run: Extract<SpaceItem, { kind: "bot_run" }>, callId: string) {
  for (let i = run.segments.length - 1; i >= 0; i--) {
    const seg = run.segments[i];
    if (seg.kind !== "tools") continue;
    const index = seg.calls.findIndex((c) => c.toolCallId === callId);
    if (index >= 0) return { seg, index };
  }
  return null;
}

export function applySpace(tr: SpaceTranscript, events: SpaceEvent[]): void {
  for (const e of events) applySpaceOne(tr, e);
  tr.version++;
}

function applySpaceOne(tr: SpaceTranscript, e: SpaceEvent): void {
  const t = e.t ?? Date.now();
  switch (e.type) {
    case "user_message": {
      if (e.id && tr.items.some((it) => it.kind === "user" && it.id === e.id)) return;
      tr.items.push({
        kind: "user",
        id: e.id || sid(),
        blocks: e.blocks,
        mentions: e.mentions,
        t,
      });
      return;
    }
    case "bot_run_start": {
      const existing = findBotRun(tr, e.runId);
      if (existing) return;
      tr.items.push({
        kind: "bot_run",
        id: e.runId || sid(),
        botId: e.botId,
        botName: e.botName || e.botId,
        agentId: e.agentId,
        agentName: e.agentName,
        isLead: e.isLead,
        source: e.source,
        task: e.task,
        dispatchedBy: e.dispatchedBy,
        segments: [],
        startedAt: t,
        end: null,
      });
      return;
    }
    case "thought_delta": {
      const run = findBotRunForStream(tr, e.runId, e.botId);
      if (!run) return;
      const last = run.segments[run.segments.length - 1];
      if (last?.kind === "thought" && !last.endedAt) last.text += e.text;
      else run.segments.push({ kind: "thought", id: sid(), text: e.text, startedAt: t });
      return;
    }
    case "message_delta": {
      const run = findBotRunForStream(tr, e.runId, e.botId);
      if (!run) return;
      closeRunThought(run, t);
      const last = run.segments[run.segments.length - 1];
      if (last?.kind === "text") last.text += e.text;
      else run.segments.push({ kind: "text", id: sid(), text: e.text });
      return;
    }
    case "tool_call":
    case "tool_call_update": {
      const run = findBotRunForStream(tr, e.runId, e.botId);
      if (!run) return;
      closeRunThought(run, t);
      const found = findRunCall(run, e.toolCall.toolCallId);
      if (found) {
        found.seg.calls[found.index] = { ...found.seg.calls[found.index], ...e.toolCall };
        return;
      }
      const last = run.segments[run.segments.length - 1];
      if (last?.kind === "tools") last.calls.push({ ...e.toolCall });
      else run.segments.push({ kind: "tools", id: sid(), calls: [{ ...e.toolCall }] });
      return;
    }
    case "plan": {
      const run = findBotRunForStream(tr, e.runId, e.botId);
      if (!run) return;
      const existing = run.segments.find((s) => s.kind === "plan");
      if (existing && existing.kind === "plan") existing.entries = e.entries;
      else {
        closeRunThought(run, t);
        run.segments.push({ kind: "plan", id: sid(), entries: e.entries });
      }
      return;
    }
    case "space_dispatch": {
      const run = findBotRunForStream(tr, e.runId, e.botId);
      if (!run) return;
      closeRunThought(run, t);
      run.segments.push({
        kind: "dispatch",
        id: sid(),
        batchId: e.batchId,
        dispatches: e.dispatches ?? [],
      });
      return;
    }
    case "permission_request": {
      const run = findBotRunForStream(tr, e.runId, e.botId);
      if (!run) return;
      closeRunThought(run, t);
      run.segments.push({
        kind: "permission",
        id: sid(),
        requestId: e.requestId,
        toolCall: e.toolCall,
        options: e.options,
        resolved: e.resolved,
      });
      return;
    }
    case "permission_resolved": {
      for (let i = tr.items.length - 1; i >= 0; i--) {
        const it = tr.items[i];
        if (it.kind !== "bot_run") continue;
        const seg = it.segments.find((s) => s.kind === "permission" && s.requestId === e.requestId);
        if (seg && seg.kind === "permission") {
          seg.resolved = { optionId: e.optionId, auto: e.auto };
          return;
        }
      }
      return;
    }
    case "agent_error": {
      const run = findBotRun(tr, e.runId, e.botId);
      if (run) {
        run.segments.push({ kind: "notice", id: sid(), level: "error", text: e.message });
      } else {
        tr.items.push({ kind: "notice", id: sid(), level: "error", text: e.message, t });
      }
      return;
    }
    case "notice": {
      const last = tr.items[tr.items.length - 1];
      if (last?.kind === "notice" && last.text === e.text) return;
      tr.items.push({ kind: "notice", id: sid(), level: e.level, text: e.text, t });
      return;
    }
    case "bot_run_end": {
      const run = findBotRun(tr, e.runId, e.botId);
      if (!run || run.end) return;
      closeRunThought(run, t);
      for (const seg of run.segments) {
        if (seg.kind === "permission" && !seg.resolved) seg.resolved = { optionId: null };
        if (seg.kind === "tools") {
          for (const c of seg.calls) {
            if (c.status === "pending" || c.status === "in_progress") {
              c.status = e.stopReason === "end_turn" ? "completed" : "failed";
            }
          }
        }
      }
      run.end = { stopReason: e.stopReason, error: e.error, durationMs: e.durationMs, t };
      return;
    }
  }
}

const DISPATCH_OPEN_TAG = "<dispatch>";
const DISPATCH_CLOSE_TAG = "</dispatch>";

function dispatchTagIndexes(lower: string, tag: string): number[] {
  const out: number[] = [];
  for (let i = lower.indexOf(tag); i !== -1; i = lower.indexOf(tag, i + tag.length)) out.push(i);
  return out;
}

function looksLikeDispatchPayload(raw: string): boolean {
  let s = raw.trim();
  if (s.startsWith("```")) {
    s = s.slice(3).trim();
    if (s.slice(0, 4).toLowerCase() === "json") s = s.slice(4).trim();
  }
  if (s.endsWith("```")) s = s.slice(0, -3).trim();
  return s.startsWith("[") || s.startsWith("{");
}

export function stripSpaceDispatchBlocks(text: string): string {
  const lower = text.toLowerCase();
  const opens = dispatchTagIndexes(lower, DISPATCH_OPEN_TAG);
  if (opens.length === 0) return text.trim();

  let out = "";
  let last = 0;
  for (let i = 0; i < opens.length; i++) {
    const start = opens[i];
    if (start < last) continue;
    const contentStart = start + DISPATCH_OPEN_TAG.length;
    const limit = i + 1 < opens.length ? opens[i + 1] : text.length;
    const close = lower.indexOf(DISPATCH_CLOSE_TAG, contentStart);
    if (close !== -1 && close < limit) {
      out += text.slice(last, start);
      last = close + DISPATCH_CLOSE_TAG.length;
      continue;
    }
    // An opening tag without its own closing tag is only a block when it is the
    // last one and its payload looks like JSON; a prose mention stays visible.
    if (i + 1 < opens.length || !looksLikeDispatchPayload(text.slice(contentStart))) continue;
    out += text.slice(last, start);
    last = text.length;
  }
  return (out + text.slice(last)).trim();
}

export function spaceBotAnswerText(run: Extract<SpaceItem, { kind: "bot_run" }>): string {
  const raw = run.segments
    .filter((s): s is Extract<Segment, { kind: "text" }> => s.kind === "text")
    .map((s) => s.text)
    .join("\n\n");
  return stripSpaceDispatchBlocks(raw);
}
