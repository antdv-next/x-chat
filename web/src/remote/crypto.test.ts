import { describe, expect, it } from "vitest";
import { classifyEndpointKind, endpointProbeInfoURL, normalizeEndpointWSURL } from "./crypto";

describe("remote endpoint helpers", () => {
  it("normalizes bare LAN / Tailscale IPv4 & local hosts to ws:// and domains to wss://", () => {
    expect(normalizeEndpointWSURL("192.168.1.50:4319")).toBe("ws://192.168.1.50:4319/api/remote/ws");
    expect(normalizeEndpointWSURL("100.64.0.12:4319")).toBe("ws://100.64.0.12:4319/api/remote/ws");
    expect(normalizeEndpointWSURL("localhost:4319")).toBe("ws://localhost:4319/api/remote/ws");
    expect(normalizeEndpointWSURL("my-mac.local:4319")).toBe("ws://my-mac.local:4319/api/remote/ws");
    expect(normalizeEndpointWSURL("my-mac.tail123.ts.net")).toBe("wss://my-mac.tail123.ts.net/api/remote/ws");
    expect(normalizeEndpointWSURL("https://abc.trycloudflare.com")).toBe("wss://abc.trycloudflare.com/api/remote/ws");
    expect(normalizeEndpointWSURL("wss://relay.example.com/relay/client/dev1?token=ok")).toBe(
      "wss://relay.example.com/relay/client/dev1?token=ok",
    );
  });

  it("classifies endpoint kinds accurately", () => {
    expect(classifyEndpointKind("ws://192.168.1.50:4319/api/remote/ws")).toBe("lan");
    expect(classifyEndpointKind("ws://100.64.0.12:4319/api/remote/ws")).toBe("tailscale");
    expect(classifyEndpointKind("wss://box.tail123.ts.net/api/remote/ws")).toBe("tailscale");
    expect(classifyEndpointKind("wss://demo.trycloudflare.com/api/remote/ws")).toBe("cloudflared");
    expect(classifyEndpointKind("wss://relay.example.com/relay/client/dev1")).toBe("relay");
    expect(classifyEndpointKind("wss://dev.example.com/api/remote/ws")).toBe("custom");
  });

  it("maps direct and relay WS endpoints to HTTP(S) probe URLs", () => {
    expect(endpointProbeInfoURL("ws://192.168.1.50:4319/api/remote/ws")).toEqual({
      kind: "direct",
      url: "http://192.168.1.50:4319/api/remote/info",
    });
    expect(endpointProbeInfoURL("wss://box.tail123.ts.net/api/remote/ws")).toEqual({
      kind: "direct",
      url: "https://box.tail123.ts.net/api/remote/info",
    });
    expect(endpointProbeInfoURL("wss://relay.example.com/relay/client/dev1?token=abc")).toEqual({
      kind: "relay",
      url: "https://relay.example.com/health",
    });
  });
});
