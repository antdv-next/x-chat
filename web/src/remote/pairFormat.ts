/** Matches internal/host/remote.go `remoteApproveTimeout` (2 minutes). */
export const PAIR_APPROVE_TIMEOUT_MS = 2 * 60 * 1000;

export function pairRemainingMs(createdAt: number, nowMs: number): number {
  if (!createdAt || !Number.isFinite(createdAt)) return PAIR_APPROVE_TIMEOUT_MS;
  return Math.max(0, createdAt + PAIR_APPROVE_TIMEOUT_MS - nowMs);
}

export function pairRemainingRatio(createdAt: number, nowMs: number): number {
  return Math.min(1, Math.max(0, pairRemainingMs(createdAt, nowMs) / PAIR_APPROVE_TIMEOUT_MS));
}

export function formatPairRemaining(createdAt: number, nowMs: number): string {
  const sec = Math.ceil(pairRemainingMs(createdAt, nowMs) / 1000);
  if (sec <= 0) return "即将超时";
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function formatPairSource(remoteAddr?: string): string {
  const raw = (remoteAddr ?? "").trim();
  if (!raw) return "";
  if (raw.startsWith("relay:")) return "经由 Relay 中转";
  // Strip ephemeral TCP port from IPv6 ([::1]:54321) or IPv4 (192.168.1.2:54321).
  if (raw.startsWith("[")) {
    const close = raw.indexOf("]");
    const host = close > 1 ? raw.slice(1, close) : raw;
    return host ? `来源 ${host}` : "";
  }
  const colon = raw.lastIndexOf(":");
  const host = colon > 0 ? raw.slice(0, colon) : raw;
  return host ? `来源 ${host}` : "";
}
