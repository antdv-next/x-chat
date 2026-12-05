import type { MarkedConfig } from "@antdv-next/x-markdown";

/**
 * marked's GFM autolink only stops at ASCII whitespace and trims ASCII
 * punctuation, so prose like `http://host/path（说明）` links the `（说明`
 * too. Treat CJK/full-width punctuation as a hard boundary for bare URLs.
 */
const CJK_PUNCTUATION = /[\u2014\u2026\u2018\u2019\u201c\u201d\u3001-\u303f\uff01-\uff0f\uff1a-\uff20\uff3b-\uff40\uff5b-\uff65]/;
const BARE_URL = /^((?:https?:\/\/|ftp:\/\/|www\.))[^\s<>]+/i;
const ASCII_TRAILING = /[?!.,:;*_~'"]+$/;

/** Drop sentence punctuation the way marked's own autolink backpedal does. */
function trimUrl(url: string): string {
  for (;;) {
    const next = url.replace(ASCII_TRAILING, "");
    if (
      next.endsWith(")") &&
      next.split(")").length > next.split("(").length
    ) {
      url = next.slice(0, -1);
      continue;
    }
    return next;
  }
}

const cjkBareLinkExtension: NonNullable<MarkedConfig["extensions"]>[number] = {
  name: "cjkBareLink",
  level: "inline",
  start(src) {
    const index = src.search(/https?:\/\/|ftp:\/\/|www\./i);
    return index < 0 ? undefined : index;
  },
  tokenizer(src) {
    const match = BARE_URL.exec(src);
    if (!match) return;

    const boundary = match[0].search(CJK_PUNCTUATION);
    const raw = trimUrl(boundary > 0 ? match[0].slice(0, boundary) : match[0]);
    if (raw === match[1]) return;

    return {
      type: "link",
      raw,
      text: raw,
      href: /^www\./i.test(raw) ? `http://${raw}` : raw,
      tokens: [{ type: "text", raw, text: raw }],
    };
  },
};

export const markdownConfig: MarkedConfig = {
  breaks: true,
  gfm: true,
  extensions: [cjkBareLinkExtension],
};

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function escapeHtml(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

const MENTION_START_RE = /(?:^|[\s，。！？、；：(（【「『\[“‘"'—–·])@/;
const YOU_BOUNDARY_RE = /^(?:$|[\s，。！？、；：)）】」』\].,!?;:'"”’])/;

/**
 * Builds a MarkedConfig that highlights `@你` / `@用户` and known Space member
 * names as `<xc-mention>` custom elements while leaving emails, scoped npm
 * packages, and code spans untouched.
 */
export function createSpaceMarkdownConfig(memberNames: readonly string[]): MarkedConfig {
  const uniqueMembers = [...new Set(memberNames.map((n) => n.trim()).filter(Boolean))];
  const allNames = [...new Set([...uniqueMembers, "你", "用户"])].sort((a, b) => b.length - a.length);
  if (allNames.length === 0) return markdownConfig;

  const alternation = allNames.map(escapeRegExp).join("|");
  const mentionRe = new RegExp(`^@(${alternation})`);

  const spaceMentionExtension: NonNullable<MarkedConfig["extensions"]>[number] = {
    name: "spaceMention",
    level: "inline",
    start(src) {
      const m = MENTION_START_RE.exec(src);
      if (!m) return undefined;
      return m.index + m[0].length - 1;
    },
    tokenizer(src) {
      const m = mentionRe.exec(src);
      if (!m) return;
      const name = m[1];
      const rest = src.slice(m[0].length);

      if (name === "你" || name === "用户") {
        // Avoid highlighting prose like "@你们" or "@你的团队".
        if (!YOU_BOUNDARY_RE.test(rest)) return;
      } else {
        // Reject scoped packages / paths like "@name/pkg" and word-prefix hits for ASCII names.
        if (rest.startsWith("/")) return;
        if (/[A-Za-z0-9_]$/.test(name) && /^[A-Za-z0-9_-]/.test(rest)) return;
        if (/[A-Za-z0-9_]$/.test(name) && /^\.[A-Za-z]/.test(rest)) return;
      }

      return {
        type: "spaceMention",
        raw: m[0],
        text: name,
      };
    },
    renderer(token) {
      const name = typeof token.text === "string" ? token.text : "";
      const safe = escapeHtml(name);
      return `<xc-mention data-raw="${safe}">@${safe}</xc-mention>`;
    },
  };

  return {
    breaks: true,
    gfm: true,
    extensions: [cjkBareLinkExtension, spaceMentionExtension],
  };
}
