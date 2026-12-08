import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { apply, answerText, emptyTranscript } from "./transcript";

vi.mock("mygo-runtime", () => ({ call: vi.fn(), isMyGo: () => false, on: vi.fn() }));
vi.mock("./remote/hosts", () => ({
  fetchEncryptedWorkspaceBlobURL: vi.fn(), getActiveRemoteConnection: () => null,
  isRemoteActive: () => false, subscribeRemotePush: vi.fn(),
}));
import { subscribe } from "./api";

class FakeSource {
  static instances: FakeSource[] = [];
  closed = false;
  onmessage!: (event: { data: string }) => void;
  onerror!: () => void;
  onopen!: () => void;
  constructor() { FakeSource.instances.push(this); }
  close() { this.closed = true; }
}
const frame = JSON.stringify({ kind: "events", conversationId: "chat", epoch: "host", revision: 1, events: [{ type: "message_delta", text: "answer" }] });

beforeEach(() => {
  vi.useFakeTimers();
  FakeSource.instances = [];
  vi.stubGlobal("EventSource", FakeSource);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("SSE subscription lifetime", () => {
  it("cancels a pending retry on unsubscribe and cannot duplicate deltas", () => {
    const tr = emptyTranscript();
    apply(tr, [{ type: "user_message", id: "u1", blocks: [] }]);
    const listener = vi.fn((p) => apply(tr, p.events));
    const reconnect = vi.fn();
    const stop = subscribe(listener, reconnect);
    const old = FakeSource.instances[0];
    old.onopen();
    old.onerror();
    stop();
    const stopNew = subscribe(listener, reconnect);
    vi.advanceTimersByTime(10_000);
    expect(FakeSource.instances).toHaveLength(2);
    expect(FakeSource.instances.filter((s) => !s.closed)).toHaveLength(1);
    old.onmessage({ data: frame });
    old.onopen();
    old.onerror();
    FakeSource.instances[1].onmessage({ data: frame });
    expect(answerText(tr.turns[0])).toBe("answer");
    expect(listener).toHaveBeenCalledTimes(1);
    expect(reconnect).not.toHaveBeenCalled();
    stopNew();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("schedules only one retry and ignores all handlers from replaced sources", () => {
    const listener = vi.fn();
    const reconnect = vi.fn();
    const stop = subscribe(listener, reconnect);
    const first = FakeSource.instances[0];
    first.onopen();
    first.onerror();
    first.onerror();
    expect(vi.getTimerCount()).toBe(1);
    vi.advanceTimersByTime(500);
    const second = FakeSource.instances[1];
    first.onerror();
    first.onopen();
    first.onmessage({ data: frame });
    expect(second.closed).toBe(false);
    expect(listener).not.toHaveBeenCalled();
    expect(reconnect).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
    second.onopen();
    expect(reconnect).toHaveBeenCalledTimes(1);
    second.onmessage({ data: "not-json" });
    second.onmessage({ data: frame });
    expect(listener).toHaveBeenCalledTimes(1);
    second.onerror();
    vi.advanceTimersByTime(499);
    expect(FakeSource.instances).toHaveLength(2);
    vi.advanceTimersByTime(1);
    expect(FakeSource.instances).toHaveLength(3);
    stop();
    FakeSource.instances[2].onmessage({ data: frame });
    expect(listener).toHaveBeenCalledTimes(1);
  });
});
