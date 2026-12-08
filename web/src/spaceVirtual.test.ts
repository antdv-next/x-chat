import { describe, expect, it } from "vitest";
import { clampVirtualScrollTop, spaceIndexForItems, virtualRows } from "./spaceVirtual";
import type { SpaceIndexItem } from "./types";

const item = (id: string, seqStart: number): SpaceIndexItem => ({
  itemId: id, kind: "notice", seqStart, seqEnd: seqStart, t: seqStart, updatedAt: seqStart,
  shard: { path: "", size: 0, encoding: "", schemaVersion: 2, sealed: true },
});

describe("measured space virtualization", () => {
  it("uses measured heights and keeps only the viewport plus overscan mounted", () => {
    const ids = ["a", "b", "c", "d", "e"];
    const heights = [100, 400, 80, 250, 90];
    const result = virtualRows(ids, heights, 420, 300, 50);
    expect(result.total).toBe(920);
    expect(result.rows.map((row) => row.item)).toEqual(["b", "c", "d"]);
    expect(result.rows.map((row) => row.top)).toEqual([100, 500, 580]);
    expect(result.top).toBe(100);
    expect(result.bottom).toBe(90);
  });

  it("handles empty transcripts and a viewport past the final row", () => {
    expect(virtualRows([], [], 0, 500)).toEqual({ rows: [], top: 0, bottom: 0, total: 0 });
    const result = virtualRows(["a", "b"], [50, 80], 1000, 300);
    expect(result.rows).toEqual([]);
    expect(result.total).toBe(130);
  });

  it("sorts index entries by authoritative sequence before assigning windows", () => {
    expect(spaceIndexForItems([item("new", 30), item("old", 10), item("live", 20)])).toEqual(["old", "live", "new"]);
  });

  it("clamps stale scrollTop after heights shrink so switching sessions never blanks out", () => {
    const ids = Array.from({ length: 12 }, (_, i) => `m-${i}`);
    const shrunkHeights = ids.map(() => 80); // total = 960
    const staleScrollTop = 2400; // from previous 220px estimates before DOM patch
    const clamped = clampVirtualScrollTop(960, 600, staleScrollTop);
    expect(clamped).toBe(360);
    const result = virtualRows(ids, shrunkHeights, clamped, 600, 300);
    expect(result.rows.length).toBeGreaterThan(0);
    expect(result.rows[result.rows.length - 1].item).toBe("m-11");
  });
});
