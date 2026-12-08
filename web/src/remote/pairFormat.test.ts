import { describe, expect, it } from "vitest";
import {
  PAIR_APPROVE_TIMEOUT_MS,
  formatPairRemaining,
  formatPairSource,
  pairRemainingMs,
  pairRemainingRatio,
} from "./pairFormat";

describe("pairFormat", () => {
  it("computes remaining time and ratio cleanly", () => {
    const start = 1_000_000;
    expect(pairRemainingMs(start, start)).toBe(PAIR_APPROVE_TIMEOUT_MS);
    expect(pairRemainingRatio(start, start)).toBe(1);
    expect(formatPairRemaining(start, start)).toBe("2:00");

    expect(pairRemainingMs(start, start + 60_000)).toBe(60_000);
    expect(pairRemainingRatio(start, start + 60_000)).toBe(0.5);
    expect(formatPairRemaining(start, start + 60_000)).toBe("1:00");

    expect(formatPairRemaining(start, start + 115_100)).toBe("0:05");
    expect(pairRemainingMs(start, start + 150_000)).toBe(0);
    expect(pairRemainingRatio(start, start + 150_000)).toBe(0);
    expect(formatPairRemaining(start, start + 150_000)).toBe("即将超时");
  });

  it("formats relay, IPv4, IPv6, and empty remote addresses", () => {
    expect(formatPairSource("relay:abc-123")).toBe("经由 Relay 中转");
    expect(formatPairSource("192.168.1.42:54321")).toBe("来源 192.168.1.42");
    expect(formatPairSource("[::1]:54321")).toBe("来源 ::1");
    expect(formatPairSource("[2001:db8::1]:443")).toBe("来源 2001:db8::1");
    expect(formatPairSource("")).toBe("");
    expect(formatPairSource(undefined)).toBe("");
  });
});
