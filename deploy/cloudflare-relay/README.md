# x-chat Blind Relay (Cloudflare Workers)

A minimal zero-knowledge WebSocket blind relay for `x-chat` remote control.
All RPC, push, and file payloads remain end-to-end encrypted (`X25519 + AES-256-GCM`) between your desktop and browser/phone — the Worker only pipes opaque frames.

## Deploy to Your Own Cloudflare Account

```bash
cd deploy/cloudflare-relay
npx wrangler deploy
# Optional: protect your relay with a shared access token
npx wrangler secret put RELAY_TOKEN
```

Then paste your `wss://<worker-name>.<subdomain>.workers.dev` URL (and optional token) into **x-chat → 设置 → 远程控制 → 自部署 Relay**.

## Self-Host on a VPS Instead

You can also run the built-in Go subcommand on any server:

```bash
x-chat relay -addr 0.0.0.0:4312 -token "<your-secret>"
```
