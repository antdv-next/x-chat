import { describe, expect, it } from "vitest";
import { answerText, apply, emptyTranscript, splitSkillPrefix, userText } from "./transcript";

describe("single-chat transcript reducer", () => {
  it("coalesces streaming thought/message deltas and folds tool updates identically to compacted replays", () => {
    const tr = emptyTranscript();
    apply(tr, [
      { type: "user_message", id: "u1", blocks: [{ type: "text", text: "/review 检查这段代码" }], t: 1000 },
      { type: "thought_delta", text: "先看", t: 1010 },
      { type: "thought_delta", text: "文件", t: 1020 },
      {
        type: "tool_call",
        toolCall: { toolCallId: "tc1", title: "read_file", status: "in_progress" },
        t: 1030,
      },
      {
        type: "tool_call_update",
        toolCall: { toolCallId: "tc1", status: "completed", rawOutput: "ok" },
        t: 1040,
      },
      { type: "message_delta", text: "Hello ", t: 1050 },
      { type: "message_delta", text: "world!", t: 1060 },
      { type: "turn_end", stopReason: "end_turn", durationMs: 60, t: 1060 },
    ]);

    expect(tr.turns).toHaveLength(1);
    const turn = tr.turns[0];
    expect(turn.id).toBe("u1");
    expect(userText(turn.user?.blocks ?? [])).toBe("/review 检查这段代码");
    expect(splitSkillPrefix(userText(turn.user?.blocks ?? []))).toEqual({
      skill: "review",
      rest: "检查这段代码",
    });
    expect(turn.segments).toHaveLength(3);
    expect(turn.segments[0]).toMatchObject({ kind: "thought", text: "先看文件", endedAt: 1030 });
    expect(turn.segments[1]).toMatchObject({
      kind: "tools",
      calls: [{ toolCallId: "tc1", title: "read_file", status: "completed", rawOutput: "ok" }],
    });
    expect(turn.segments[2]).toMatchObject({ kind: "text", text: "Hello world!" });
    expect(answerText(turn)).toBe("Hello world!");
  });

  it("deduplicates user_message by id and resolves pending permissions on permission_resolved and turn_end", () => {
    const tr = emptyTranscript();
    apply(tr, [
      { type: "user_message", id: "dup", blocks: [{ type: "text", text: "run" }], t: 2000 },
      { type: "user_message", id: "dup", blocks: [{ type: "text", text: "run" }], t: 2001 },
      {
        type: "permission_request",
        requestId: "req1",
        options: [{ optionId: "allow", name: "Allow", kind: "allow_once" }],
        t: 2010,
      },
      {
        type: "permission_request",
        requestId: "req2",
        options: [{ optionId: "allow", name: "Allow", kind: "allow_once" }],
        t: 2020,
      },
      { type: "permission_resolved", requestId: "req1", optionId: "allow", t: 2030 },
      { type: "turn_end", stopReason: "cancelled", t: 2040 },
    ]);

    expect(tr.turns).toHaveLength(1);
    const perms = tr.turns[0].segments.filter((s) => s.kind === "permission");
    expect(perms).toHaveLength(2);
    expect(perms[0].resolved).toEqual({ optionId: "allow", auto: undefined });
    expect(perms[1].resolved).toEqual({ optionId: null });
  });

  it("closes a permission request that arrives after its turn already ended", () => {
    const tr = emptyTranscript();
    apply(tr, [
      { type: "user_message", id: "u1", blocks: [{ type: "text", text: "go" }], t: 5000 },
      { type: "turn_end", stopReason: "end_turn", t: 5100 },
    ]);
    // A late straggler frame is folded into the ended turn by currentTurn; it
    // can never be answered, so it must not stay pending.
    apply(tr, [
      {
        type: "permission_request",
        requestId: "late",
        options: [{ optionId: "allow", name: "Allow", kind: "allow_once" }],
        t: 5200,
      },
    ]);

    expect(tr.turns).toHaveLength(1);
    const perm = tr.turns[0].segments.find((s) => s.kind === "permission");
    expect(perm?.resolved).toEqual({ optionId: null });
  });
});
