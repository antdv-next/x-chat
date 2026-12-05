import type { ConfigOption, ConfigSelectOption } from "./types";

export type FlatModel = { value: string; label: string; description?: string | null };

/**
 * CodeBuddy lists regional variants under the same display name (e.g.
 * "Deepseek-V4.1-Flash" for both deepseek-v4.1-flash and
 * deepseek-v4.1-flash-sg). Append the part of the id that tells them apart so
 * every distinct model id gets a unique, pickable label — even when a naive
 * suffix would collide with another model's existing label.
 */
export function disambiguateLabels(list: FlatModel[]): FlatModel[] {
  const counts = new Map<string, number>();
  for (const m of list) counts.set(m.label, (counts.get(m.label) ?? 0) + 1);

  const peersByLabel = new Map<string, FlatModel[]>();
  for (const m of list) {
    if ((counts.get(m.label) ?? 0) >= 2) {
      let peers = peersByLabel.get(m.label);
      if (!peers) {
        peers = [];
        peersByLabel.set(m.label, peers);
      }
      peers.push(m);
    }
  }

  const sharedByLabel = new Map<string, string>();
  for (const [label, peers] of peersByLabel) {
    let shared = peers[0].value;
    for (let k = 1; k < peers.length; k++) {
      const val = peers[k].value;
      let i = 0;
      while (i < shared.length && i < val.length && shared[i] === val[i]) i++;
      shared = shared.slice(0, i);
    }
    sharedByLabel.set(label, shared);
  }

  // First pass: propose tail-disambiguated labels for duplicate groups.
  const proposed = list.map((m) => {
    if ((counts.get(m.label) ?? 0) < 2) return m;
    const shared = sharedByLabel.get(m.label) ?? "";
    const tail = m.value.slice(shared.length);
    if (!tail) return m;
    return { ...m, label: `${m.label}${/^[-_.]/.test(tail) ? tail : ` (${tail})`}` };
  });

  // Second pass: resolve any secondary collision across the whole list
  // (e.g., disambiguating "M" + "-pro" colliding with another row already named "M-pro").
  const finalCounts = new Map<string, number>();
  for (const m of proposed) finalCounts.set(m.label, (finalCounts.get(m.label) ?? 0) + 1);

  const used = new Set<string>();
  return proposed.map((m, idx) => {
    if ((finalCounts.get(m.label) ?? 0) < 2) {
      used.add(m.label);
      return m;
    }
    const orig = list[idx];
    let candidate = `${orig.label} (${orig.value})`;
    if (used.has(candidate)) {
      let n = 2;
      while (used.has(`${candidate} #${n}`)) n++;
      candidate = `${candidate} #${n}`;
    }
    used.add(candidate);
    return { ...m, label: candidate };
  });
}

export function flattenModels(o: ConfigOption | null | undefined): FlatModel[] {
  if (!o?.options) return [];
  const list = o.options;
  const flat: FlatModel[] =
    Array.isArray(list) && list.length && "group" in (list[0] as object)
      ? (list as { group: string; name: string; options: ConfigSelectOption[] }[]).flatMap((g) =>
          g.options.map((x) => ({ value: x.value, label: `${x.name} · ${g.name}`, description: x.description })),
        )
      : (list as ConfigSelectOption[]).map((x) => ({ value: x.value, label: x.name, description: x.description }));
  return disambiguateLabels(flat);
}

/**
 * Agents like CodeBuddy put the billing multiplier in the option description.
 * CN returns "x0.29 credits", the international gateway returns a bare "x0.29";
 * some other agents use the "0.29x" form.
 */
export function creditOf(description?: string | null): string | null {
  if (!description) return null;
  const prefixed = /(?:^|\s)[x×]\s*(\d+(?:\.\d+)?)(?=\s|$)/i.exec(description);
  if (prefixed) return `x${prefixed[1]}`;
  const suffixed = /(?:^|\s)(\d+(?:\.\d+)?)\s*[x×](?=\s|$)/i.exec(description);
  return suffixed ? `x${suffixed[1]}` : null;
}

export function isFreeCredit(credit: string): boolean {
  return Number(credit.slice(1)) === 0;
}
