// Traffic on the map: what crosses each node and edge, from the samples
// the TrafficService sends once a second. A route's traffic is its rules'
// summed, a port's its own, and an edge's that of the flows (routes and
// ports) that cross it. A hop with a connection reports its own counter:
// the bytes on the wire, which for a VPN in tun mode include other apps.
import type { TrafficCount, TrafficView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { type Graph, nodeFlows } from "./topology";

export type Count = Pick<TrafficCount, "in" | "out" | "open" | "conns" | "since"> & { iface?: string; own?: Count | null };

// Rate is bytes per second each way: in is received, out is sent.
export type Rate = { in: number; out: number };

// Point is one rate sample in a history, at t (unix milliseconds).
export type Point = { t: number; in: number; out: number };

export const zero: Count = { in: 0, out: 0, open: 0, conns: 0, since: 0 };

// historyLen is how many samples a sparkline keeps: two minutes.
export const historyLen = 120;

// sum adds counts; since is the earliest.
export function sum(cs: (Count | undefined | null)[]): Count {
  const out = { ...zero };
  for (const c of cs) {
    if (!c) continue;
    out.in += c.in;
    out.out += c.out;
    out.open += c.open;
    out.conns += c.conns;
    if (c.since && (!out.since || c.since < out.since)) out.since = c.since;
  }
  return out;
}

// rate is the bytes per second between two counts dt seconds apart. A
// count that went down restarted, such as a new session: what it shows
// now came in since.
export function rate(prev: Count | undefined, cur: Count, dt: number): Rate {
  if (!prev || dt <= 0) return { in: 0, out: 0 };
  const restarted = cur.since !== prev.since || cur.in < prev.in || cur.out < prev.out;
  const d = (a: number, b: number) => Math.max(0, restarted ? a : a - b) / dt;
  return { in: d(cur.in, prev.in), out: d(cur.out, prev.out) };
}

// flowCount is the traffic of a flow: a route node (its rules summed, or
// the hosts no rule matches) or a port node.
export function flowCount(v: TrafficView, g: Graph, flow: string): Count {
  if (flow === "route:*") return v.rules["*"] ?? zero;
  if (flow.startsWith("port:")) return v.ports[flow.slice("port:".length)] ?? zero;
  const n = g.nodes.find((x) => x.id === flow);
  return sum((n?.hosts ?? []).map((h) => v.rules[h]));
}

// counts returns the traffic of every node and edge of g in v, by id. A
// hop with its own counter reports it; anything else sums its flows.
export function counts(v: TrafficView, g: Graph): Map<string, Count> {
  const flows = new Map<string, Count>();
  const flow = (f: string) => {
    let c = flows.get(f);
    if (!c) {
      c = flowCount(v, g, f);
      flows.set(f, c);
    }
    return c;
  };
  const out = new Map<string, Count>();
  for (const n of g.nodes) {
    const hop = n.kind === "upstream" ? v.hops[n.label] : undefined;
    out.set(n.id, hop ?? sum(nodeFlows(g, n.id).map(flow)));
  }
  for (const e of g.edges) out.set(e.id, sum(e.flows.map(flow)));
  return out;
}

// tierEdges split rates into tiers 0 (idle) to 4 (busy), in bytes per
// second; a tier sets how many packets an edge carries and how fast.
export const tierEdges = [64, 16e3, 256e3, 4e6];

// tier returns the tier of bps. From prev it steps down only once bps is
// a quarter below the edge, so a rate near an edge does not flicker.
export function tier(bps: number, prev = 0): number {
  let t = 0;
  while (t < tierEdges.length && bps >= (tierEdges[t] ?? Infinity)) t++;
  if (t < prev && bps >= (tierEdges[t] ?? Infinity) * 0.75) return t + 1;
  return t;
}

// Held is a tier that falls slowly: one step per holdStepMs, so a trickle
// that comes and goes keeps its packets instead of blinking them.
export type Held = { t: number; at: number };

export const holdStepMs = 3000;

// hold returns the tier to show, next being the rate's tier now.
export function hold(next: number, prev: Held | undefined, now: number): Held {
  if (!prev || next >= prev.t) return { t: next, at: now };
  if (now - prev.at < holdStepMs) return prev;
  return { t: prev.t - 1, at: now };
}

// A node is active, showing its live rate rather than its total, from a
// rate of activeMin bytes per second (both ways) until activeHoldMs after
// the rate last reached it.
export const activeMin = 512;
export const activeHoldMs = 10_000;

// lastActive returns when bps last made a node active, given the previous
// time, at now.
export function lastActive(bps: number, prev: number | undefined, now: number): number | undefined {
  return bps >= activeMin ? now : prev;
}

// isActive reports whether a node that was last active at last is still.
export function isActive(last: number | undefined, now: number): boolean {
  return last !== undefined && now - last < activeHoldMs;
}

// level maps bps to 0..1 on a log scale for widths and arcs: 0 up to
// about 300 B/s, 0.5 at 30 KB/s, 1 from 30 MB/s.
export function level(bps: number): number {
  if (bps <= 0) return 0;
  return Math.min(1, Math.max(0, (Math.log10(bps) - 2.5) / 5));
}

const units = ["B", "KB", "MB", "GB", "TB", "PB"];

// formatBytes shows n bytes with SI units: one decimal below 10.
export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) n = 0;
  let u = 0;
  while (n >= 1000 && u < units.length - 1) {
    n /= 1000;
    u++;
  }
  if (u === 0) return `${Math.round(n)} B`;
  return `${n < 10 ? n.toFixed(1) : Math.round(n)} ${units[u]}`;
}

// formatRate shows bytes per second.
export function formatRate(bps: number): string {
  return `${formatBytes(bps)}/s`;
}

// formatSince shows how long ago since (unix milliseconds) was, in at
// most two units: "40 s", "5 m", "2 h 14 m", "3 d 2 h".
export function formatSince(since: number, now: number): string {
  if (!since) return "";
  const s = Math.max(0, Math.floor((now - since) / 1000));
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d) return h ? `${d} d ${h} h` : `${d} d`;
  if (h) return m ? `${h} h ${m} m` : `${h} h`;
  if (m) return `${m} m`;
  return `${s} s`;
}

// push appends p to a history, keeping the last historyLen points.
export function push(h: Point[], p: Point): Point[] {
  const out = h.length >= historyLen ? h.slice(h.length - historyLen + 1) : h.slice();
  out.push(p);
  return out;
}
