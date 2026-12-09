import { describe, expect, it } from "vitest";
import catppuccin from "virtual:iconify-catppuccin";
import lucide from "virtual:iconify-lucide";

describe("iconify build-time subsets", () => {
  it("bundles only the lucide icons used across web/src", () => {
    const names = new Set([
      ...Object.keys(lucide.icons ?? {}),
      ...Object.keys(lucide.aliases ?? {}),
    ]);
    // Spot-check static and helper-referenced icons
    for (const id of [
      "plus",
      "folder",
      "message-square-plus",
      "orbit",
      "crown",
      "archive-arrow-up",
      "archive-arrow-down",
      "square-check",
    ]) {
      expect(names.has(id), `expected lucide:${id} in subset`).toBe(true);
    }
    // Subset must stay dramatically smaller than the 2,190-icon full pack
    expect(Object.keys(lucide.icons ?? {}).length).toBeLessThan(120);
  });

  it("bundles only the catppuccin icons used by fileIcons.ts", () => {
    const names = new Set([
      ...Object.keys(catppuccin.icons ?? {}),
      ...Object.keys(catppuccin.aliases ?? {}),
    ]);
    for (const id of ["file", "folder", "folder-open", "typescript", "go", "vue", "markdown", "docker"]) {
      expect(names.has(id), `expected catppuccin:${id} in subset`).toBe(true);
    }
    expect(Object.keys(catppuccin.icons ?? {}).length).toBeLessThan(120);
  });
});
