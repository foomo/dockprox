// Groups the draft's rules by path and finds rules that never apply.

export type Rule = { match?: string; upstream?: string };

export type RouteItem = {
  // index is the rule's position in the config.
  index: number;
  match: string;
  // shadowedBy is the earlier rule that matches every host this one does.
  shadowedBy?: { index: number; match: string };
};

export type RouteGroup = {
  upstream: string;
  type: string;
  // missing is set when the upstream is not in the config.
  missing: boolean;
  items: RouteItem[];
};

// covers reports whether pattern a matches every host pattern b matches.
// Patterns are an exact host or "*.suffix", compared case-insensitively.
export function covers(a: string, b: string): boolean {
  const x = a.trim().toLowerCase();
  const y = b.trim().toLowerCase();
  if (!x || !y) return false;
  if (x === y) return true;
  if (!x.startsWith("*.")) return false;

  // "*.s" matches every host ending in ".s", so it covers an exact host or
  // a suffix pattern ending in ".s".
  return y.slice(y.startsWith("*.") ? 1 : 0).endsWith(x.slice(1));
}

// shadows maps a rule index to the first earlier rule that covers it.
export function shadows(rules: Rule[]): Map<number, number> {
  const out = new Map<number, number>();

  rules.forEach((r, j) => {
    const i = rules.slice(0, j).findIndex((e) => covers(e.match ?? "", r.match ?? ""));
    if (i >= 0) out.set(j, i);
  });

  return out;
}

// groupRoutes groups rules by upstream, in the order each upstream first
// appears; items keep rule order.
export function groupRoutes(rules: Rule[], types: Record<string, string>): RouteGroup[] {
  const sh = shadows(rules);
  const groups: RouteGroup[] = [];
  const at = new Map<string, RouteGroup>();

  rules.forEach((r, index) => {
    const upstream = r.upstream ?? "";
    let g = at.get(upstream);
    if (!g) {
      g = { upstream, type: types[upstream] ?? "", missing: upstream !== "" && !(upstream in types), items: [] };
      at.set(upstream, g);
      groups.push(g);
    }

    const s = sh.get(index);
    g.items.push({
      index,
      match: r.match ?? "",
      shadowedBy: s === undefined ? undefined : { index: s, match: rules[s].match ?? "" },
    });
  });

  return groups;
}

// visibleItems caps a long route at max hosts unless a filter is typed.
export function visibleItems(items: RouteItem[], filter: string, max = 10): { shown: RouteItem[]; more: number } {
  const f = filter.trim().toLowerCase();
  if (f) {
    const shown = items.filter((i) => i.match.toLowerCase().includes(f));
    return { shown, more: 0 };
  }

  return { shown: items.slice(0, max), more: Math.max(0, items.length - max) };
}
