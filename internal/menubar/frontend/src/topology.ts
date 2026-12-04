// Maps the routes, connections and local ports to the map: a layered
// graph from your tools through Dockprox, the routes and each hop
// (outermost via first) to where the traffic ends. Direct traffic ends in
// the internet, a fixed target at its address, and anything else in the
// network behind its last hop. A connection several routes use is one
// node.
import type { PathView, StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";

// HopState colors a hop and the edges into it.
export type HopState = "up" | "connecting" | "failed" | "idle" | "stateless";

export type Hop = { name: string; type: string; state: HopState };

export type NodeKind = "tools" | "dockprox" | "route" | "upstream" | "port" | "internet" | "network" | "target";

export type GraphNode = {
  id: string;
  kind: NodeKind;
  label: string;
  // sub is a second line: a listen address, a type, a host count.
  sub?: string;
  // type is an upstream's type, or a network's last hop type; state its
  // live state.
  type?: string;
  state?: HopState;
  // hosts are a route's patterns, or those that end in a network.
  hosts?: string[];
  // direct is set on a route that goes straight to the internet.
  direct?: boolean;
  // hop is the connection a network is behind.
  hop?: string;
  // local is set on a target on the loopback address: the machine that
  // dials it.
  local?: boolean;
  col: number;
  x: number;
  y: number;
};

export type EdgeState = HopState | "direct";

// flows are the route and port nodes whose traffic crosses an edge: its
// traffic is theirs summed.
export type GraphEdge = { id: string; from: string; to: string; state: EdgeState; flows: string[] };

export type Graph = { nodes: GraphNode[]; edges: GraphEdge[] };

type Status = Pick<StatusView, "state" | "listenAddr" | "upstreams" | "forwards" | "proxies" | "tunnels" | "fromFile">;

// vias maps an upstream name to the upstream it is reached through.
export type Vias = Record<string, string | undefined>;

// colW and rowH space the layout in map units.
export const colW = 250;
export const rowH = 118;

function hopState(s: Status, name: string): HopState {
  const u = s.upstreams.find((x) => x.name === name);
  if (!u || s.fromFile) return u ? "idle" : "stateless";
  if (u.failure) return "failed";
  if (u.state === "connected") return "up";
  if (u.state === "connecting" || u.state === "awaiting approval") return "connecting";
  return "idle";
}

function hopType(s: Status, name: string): string {
  return (
    s.upstreams.find((x) => x.name === name)?.type ??
    s.proxies.find((x) => x.name === name)?.type ??
    (s.forwards.some((x) => x.name === name) ? "forward" : "")
  );
}

// chain returns name's hops, outermost via first. A cycle or a missing
// upstream ends the chain.
export function chain(s: Status, vias: Vias, name: string): Hop[] {
  const hops: Hop[] = [];
  const seen = new Set<string>();
  for (let n: string | undefined = name; n && !seen.has(n); n = vias[n]) {
    seen.add(n);
    hops.unshift({ name: n, type: hopType(s, n), state: hopState(s, n) });
  }
  return hops;
}

export function graph(paths: Pick<PathView, "upstream" | "type" | "patterns">[], s: Status, vias: Vias): Graph {
  const nodes = new Map<string, GraphNode>();
  const edges = new Map<string, GraphEdge>();
  const node = (n: Omit<GraphNode, "x" | "y">) => {
    if (!nodes.has(n.id)) nodes.set(n.id, { ...n, x: 0, y: 0 });
  };
  const edge = (from: string, to: string, state: EdgeState, flow?: string) => {
    const id = `${from}>${to}`;
    const e = edges.get(id) ?? { id, from, to, state, flows: [] };
    edges.set(id, e);
    if (flow && !e.flows.includes(flow)) e.flows.push(flow);
  };
  const flows: string[] = [];
  const running = s.state === "running";
  let last = 3;

  node({ id: "tools", kind: "tools", label: "Your tools", col: 0 });
  node({ id: "dockprox", kind: "dockprox", label: "Dockprox", sub: s.listenAddr || "not listening", state: running ? "up" : "idle", col: 1 });
  edge("tools", "dockprox", running ? "up" : "idle");

  // hops adds a chain from entry, carrying entry's flow, and returns its
  // last node and state.
  const hops = (entry: string, hs: Hop[]): [string, EdgeState] => {
    let prev = entry;
    hs.forEach((h, i) => {
      const id = `up:${h.name}`;
      node({ id, kind: "upstream", label: h.name, type: h.type, state: h.state, col: 3 + i });
      last = Math.max(last, 4 + i);
      edge(prev, id, h.state, entry);
      prev = id;
    });
    const end = hs[hs.length - 1];
    return [prev, end ? end.state : "direct"];
  };

  const exits: [string, string, EdgeState, string][] = [];
  // exit returns where traffic leaves the last hop: the internet for
  // direct, a forward's address, or the network behind the hop.
  const exit = (hs: Hop[], hosts: string[]): string => {
    const h = hs[hs.length - 1];
    if (!h) return "internet";
    if (h.type === "forward") return `target:${s.forwards.find((f) => f.name === h.name)?.addr || h.name}`;
    const id = `net:${h.name}`;
    const n = nodes.get(id);
    if (n) n.hosts = [...(n.hosts ?? []), ...hosts];
    else node({ id, kind: "network", label: `${h.name} network`, type: h.type, hop: h.name, hosts, col: 0 });
    return id;
  };

  const routes = [...paths, { upstream: "", type: "direct", patterns: [] as string[] }];
  for (const p of routes) {
    const direct = p.type === "direct";
    const id = p.upstream ? `route:${p.upstream}` : "route:*";
    const hs = direct ? [] : chain(s, vias, p.upstream);
    const n = p.patterns.length;
    node({
      id,
      kind: "route",
      label: p.upstream ? (p.patterns[0] ?? p.upstream) : "Everything else",
      sub: p.upstream ? (n > 1 ? `+${n - 1} more` : direct ? `direct (${p.upstream})` : "") : "direct",
      hosts: p.patterns,
      direct,
      col: 2,
    });
    edge("dockprox", id, hs[0]?.state ?? "direct", id);
    flows.push(id);
    const [end, state] = hops(id, hs);
    exits.push([end, exit(hs, p.patterns), state, id]);
  }

  for (const t of s.tunnels) {
    const id = `port:${t.listen}`;
    const hs = t.upstream ? chain(s, vias, t.upstream) : [];
    node({ id, kind: "port", label: t.listen, sub: t.target ? "TCP forward" : "SOCKS5", state: t.error ? "failed" : t.state === "listening" ? "up" : "idle", col: 2 });
    edge("dockprox", id, t.error ? "failed" : (hs[0]?.state ?? "direct"), id);
    flows.push(id);
    const [end, state] = hops(id, hs);
    if (t.target) exits.push([end, `target:${t.target}`, state, id]);
    else if (hs.length) exits.push([end, exit(hs, []), state, id]);
  }
  for (const f of flows) edge("tools", "dockprox", running ? "up" : "idle", f);

  node({ id: "internet", kind: "internet", label: "Internet", col: last });
  for (const [from, to, state, flow] of exits) {
    if (to.startsWith("target:")) {
      const addr = to.slice("target:".length);
      node({ id: to, kind: "target", label: addr, local: loopback(addr), col: last });
    }
    edge(from, to, state, flow);
  }
  for (const n of nodes.values()) {
    if (n.kind !== "network") continue;
    n.col = last;
    const c = n.hosts?.length ?? 0;
    n.sub = c ? `${c} host${c > 1 ? "s" : ""}` : "";
  }

  return { nodes: layout([...nodes.values()], [...edges.values()]), edges: [...edges.values()] };
}

// layout places the nodes in columns, each centered on y = 0, ordered by
// the mean row of the nodes that lead into them so edges cross less.
function layout(nodes: GraphNode[], edges: GraphEdge[]): GraphNode[] {
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const cols = new Map<number, GraphNode[]>();
  for (const n of nodes) cols.set(n.col, [...(cols.get(n.col) ?? []), n]);

  for (const c of [...cols.keys()].sort((a, b) => a - b)) {
    const col = cols.get(c) ?? [];
    if (c > 2) {
      const mean = (n: GraphNode) => {
        const ys = edges.filter((e) => e.to === n.id).map((e) => byId.get(e.from)?.y ?? 0);
        return ys.length ? ys.reduce((a, b) => a + b, 0) / ys.length : 0;
      };
      const keys = new Map(col.map((n) => [n.id, mean(n)]));
      col.sort((a, b) => (keys.get(a.id) ?? 0) - (keys.get(b.id) ?? 0));
    }
    col.forEach((n, i) => {
      n.x = c * colW;
      n.y = (i - (col.length - 1) / 2) * rowH;
    });
  }
  return nodes;
}

// nodeFlows returns the flows that cross the node id: those of every edge
// at it.
export function nodeFlows(g: Graph, id: string): string[] {
  const out = new Set<string>();
  for (const e of g.edges) if (e.from === id || e.to === id) for (const f of e.flows) out.add(f);
  return [...out];
}

// related returns the nodes and edges on any path through id: everything
// that leads to it and everything it leads to. For a route or a port, the
// paths are its own: a hop it shares leads on only for the others.
export function related(g: Graph, id: string): Set<string> {
  const out = new Set<string>([id]);
  const own = g.edges.filter((e) => e.flows.includes(id));
  const edges = own.length ? own : g.edges;
  const walk = (down: boolean) => {
    const todo = [id];
    const seen = new Set<string>(todo);
    while (todo.length) {
      const cur = todo.pop() as string;
      for (const e of edges) {
        const [a, b] = down ? [e.from, e.to] : [e.to, e.from];
        if (a !== cur) continue;
        out.add(e.id);
        out.add(b);
        if (!seen.has(b)) {
          seen.add(b);
          todo.push(b);
        }
      }
    }
  };
  walk(true);
  walk(false);
  return out;
}

// loopback reports whether addr, a host:port, is on the loopback address.
export function loopback(addr: string): boolean {
  const host = addr.replace(/:\d+$/, "").replace(/^\[(.*)\]$/, "$1").toLowerCase();
  return host === "localhost" || host === "::1" || /^127\./.test(host);
}

// routeNode returns the route node a checked host takes: its rule's
// upstream, or Everything else when no rule matches.
export function routeNode(r: { rule?: { upstream: string } | null }): string {
  return r.rule ? `route:${r.rule.upstream}` : "route:*";
}
