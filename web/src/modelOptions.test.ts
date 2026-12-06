import { describe, expect, it } from "vitest";
import {
  effortTierOf,
  findThoughtOption,
  flattenModels,
  flattenThoughtOptions,
  resolveModelLabel,
  resolveThoughtLabel,
} from "./modelOptions";
import type { ConfigOption } from "./types";

describe("model and thought option alignment helpers", () => {
  const groupedModelOpt: ConfigOption = {
    id: "model",
    name: "Model",
    category: "model",
    type: "select",
    currentValue: "deepseek-v4.1-flash-sg",
    options: [
      {
        group: "deepseek",
        name: "DeepSeek",
        options: [
          { value: "deepseek-v4.1-flash", name: "Deepseek-V4.1-Flash", description: "x0.29 credits" },
          { value: "deepseek-v4.1-flash-sg", name: "Deepseek-V4.1-Flash", description: "x0.29 credits" },
        ],
      },
    ],
  };

  it("resolves grouped and disambiguated model labels identically to Chat", () => {
    const flat = flattenModels(groupedModelOpt);
    expect(flat.map((m) => m.label)).toEqual([
      "Deepseek-V4.1-Flash · DeepSeek",
      "Deepseek-V4.1-Flash · DeepSeek-sg",
    ]);
    expect(resolveModelLabel(groupedModelOpt, "deepseek-v4.1-flash-sg")).toBe(
      "Deepseek-V4.1-Flash · DeepSeek-sg",
    );
    expect(resolveModelLabel(groupedModelOpt, "deepseek-v4.1-flash")).toBe(
      "Deepseek-V4.1-Flash · DeepSeek",
    );
  });

  it("finds and flattens thought_level options with Chat-aligned fallbacks", () => {
    const thoughtOpt: ConfigOption = {
      id: "reasoning_effort",
      name: "Reasoning Effort",
      category: "thought_level",
      type: "select",
      currentValue: "high",
      options: [
        { value: "low", name: "Low" },
        { value: "medium", name: "Medium" },
        { value: "high", name: "High" },
        { value: "xhigh", name: "Extra High" },
      ],
    };

    expect(findThoughtOption([groupedModelOpt, thoughtOpt])?.id).toBe("reasoning_effort");
    expect(flattenThoughtOptions(thoughtOpt).map((o) => o.value)).toEqual(["low", "medium", "high", "xhigh"]);
    expect(flattenThoughtOptions(null).map((o) => o.value)).toEqual(["low", "medium", "high", "xhigh", "max"]);
    expect(resolveThoughtLabel(thoughtOpt, "xhigh")).toBe("Extra High");
    expect(effortTierOf("xhigh")).toBe("xhigh");
    expect(effortTierOf("max")).toBe("max");
  });
});
