import { describe, expect, it } from "vitest";
import { createSpaceMarkdownConfig, markdownConfig } from "./markdown";

type TokenizerExt = {
  name: string;
  start?: (src: string) => number | undefined;
  tokenizer?: (src: string, tokens: unknown[]) => unknown;
};

function getExtension(cfg: typeof markdownConfig, name: string): TokenizerExt {
  const ext = cfg.extensions?.find((e) => e.name === name);
  if (!ext || !("tokenizer" in ext)) throw new Error(`missing tokenizer extension ${name}`);
  return ext as unknown as TokenizerExt;
}

describe("markdown extensions", () => {
  it("stops bare URLs at CJK punctuation and unbalanced ASCII punctuation", () => {
    const ext = getExtension(markdownConfig, "cjkBareLink");
    expect(ext.start?.("请看 https://example.com/a（说明）")).toBe(3);

    const tok1 = ext.tokenizer?.("https://example.com/path（说明）", []);
    expect(tok1).toMatchObject({
      type: "link",
      raw: "https://example.com/path",
      href: "https://example.com/path",
    });

    const tok2 = ext.tokenizer?.("https://en.wikipedia.org/wiki/Foo_(bar)).", []);
    expect(tok2).toMatchObject({
      type: "link",
      raw: "https://en.wikipedia.org/wiki/Foo_(bar)",
      href: "https://en.wikipedia.org/wiki/Foo_(bar)",
    });

    const tok3 = ext.tokenizer?.("www.example.com，测试", []);
    expect(tok3).toMatchObject({
      type: "link",
      raw: "www.example.com",
      href: "http://www.example.com",
    });
  });

  it("highlights Space @mentions while ignoring scoped packages and false prefixes", () => {
    const cfg = createSpaceMarkdownConfig(["Alice", "架构师"]);
    const ext = getExtension(cfg, "spaceMention");

    expect(ext.tokenizer?.("@Alice 请看下", [])).toMatchObject({ type: "spaceMention", text: "Alice" });
    expect(ext.tokenizer?.("@架构师，帮审一下", [])).toMatchObject({ type: "spaceMention", text: "架构师" });
    expect(ext.tokenizer?.("@你 请确认", [])).toMatchObject({ type: "spaceMention", text: "你" });

    // Must not match scoped packages, word prefixes, or prose like "@你们"
    expect(ext.tokenizer?.("@Alice/pkg", [])).toBeUndefined();
    expect(ext.tokenizer?.("@Alice123", [])).toBeUndefined();
    expect(ext.tokenizer?.("@你们好", [])).toBeUndefined();
  });
});
