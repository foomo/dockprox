// useTraffic watches the traffic while the map is open: it asks the
// TrafficService for a sample now and one a second after, and turns each
// into what every node and edge of the graph carries: its total, its live
// rate each way, the rate's tier for the packets, and for nodes a two
// minute history. Shown numbers glide to each new sample.
import { Events } from "@wailsio/runtime";
import { type Ref, onMounted, onUnmounted, ref, shallowRef } from "vue";
import { TrafficService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { TrafficView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import type { Graph } from "./topology";
import { type Count, type Held, type Point, type Rate, counts, hold, isActive, lastActive, push, rate, tier } from "./traffic";

export type Live = {
  total: Count;
  rate: Rate;
  // tiers of the rate received (in) and sent (out), 0 when idle; they
  // fall slowly (see hold).
  tiers: Rate;
  // active is set while the node carries traffic, and for a while after:
  // its live rate is shown rather than its total.
  active: boolean;
};

// Shown is what the map prints: the rate and total easing towards the
// last sample.
export type Shown = { in: number; out: number; totalIn: number; totalOut: number };

export type Traffic = {
  // ready is set once a sample arrived.
  ready: Ref<boolean>;
  live: Ref<Map<string, Live>>;
  shown: Ref<Map<string, Shown>>;
  history: Ref<Map<string, Point[]>>;
  // now is the time of the last sample, for "since" texts.
  now: Ref<number>;
};

// tweenMs is how long shown numbers take to reach a new sample.
const tweenMs = 700;

const ease = (t: number) => 1 - (1 - t) ** 3;

export function useTraffic(graph: () => Graph): Traffic {
  const ready = ref(false);
  const live = shallowRef(new Map<string, Live>());
  const shown = shallowRef(new Map<string, Shown>());
  const history = shallowRef(new Map<string, Point[]>());
  const now = ref(Date.now());

  let prev: { at: number; counts: Map<string, Count> } | null = null;
  // held tiers and when each id was last active, between samples.
  const held = new Map<string, { in: Held; out: Held }>();
  const lastOn = new Map<string, number>();
  const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

  // The tween runs from the shown values to the targets.
  let from = new Map<string, Shown>();
  let to = new Map<string, Shown>();
  let start = 0;
  let frame = 0;

  const step = (t: number) => {
    const k = reduced ? 1 : ease(Math.min(1, (t - start) / tweenMs));
    const out = new Map<string, Shown>();
    for (const [id, b] of to) {
      const a = from.get(id) ?? b;
      const lerp = (x: number, y: number) => x + (y - x) * k;
      out.set(id, { in: lerp(a.in, b.in), out: lerp(a.out, b.out), totalIn: lerp(a.totalIn, b.totalIn), totalOut: lerp(a.totalOut, b.totalOut) });
    }
    shown.value = out;
    frame = k < 1 ? requestAnimationFrame(step) : 0;
  };

  // clear forgets everything, for a sample that says counting is off: the
  // map then looks as it does without traffic.
  const clear = () => {
    prev = null;
    held.clear();
    lastOn.clear();
    live.value = new Map();
    shown.value = new Map();
    history.value = new Map();
    from = new Map();
    to = new Map();
    ready.value = false;
  };

  const take = (v: TrafficView) => {
    if (!v.enabled) {
      clear();
      return;
    }
    const g = graph();
    const cur = counts(v, g);
    // Each rule too, for a route's card.
    for (const [p, c] of Object.entries(v.rules)) if (c) cur.set(`rule:${p}`, c);
    const dt = prev ? (v.at - prev.at) / 1000 : 0;
    // Two samples close together, such as Watch's and a tick right after
    // it, make a noisy rate: the later one only becomes the base for the
    // next, at most a second away.
    if (prev && dt < 0.5) {
      prev = { at: v.at, counts: cur };
      return;
    }
    const nextLive = new Map<string, Live>();
    const nextHist = new Map(history.value);
    const nodes = new Set(g.nodes.map((n) => n.id));

    for (const [id, c] of cur) {
      const r = rate(prev?.counts.get(id), c, dt);
      const was = held.get(id);
      const h = { in: hold(tier(r.in, was?.in.t), was?.in, v.at), out: hold(tier(r.out, was?.out.t), was?.out, v.at) };
      held.set(id, h);
      const last = lastActive(r.in + r.out, lastOn.get(id), v.at);
      if (last !== undefined) lastOn.set(id, last);
      nextLive.set(id, { total: c, rate: r, tiers: { in: h.in.t, out: h.out.t }, active: isActive(last, v.at) });
      if (nodes.has(id) && prev) nextHist.set(id, push(nextHist.get(id) ?? [], { t: v.at, ...r }));
    }

    prev = { at: v.at, counts: cur };
    live.value = nextLive;
    history.value = nextHist;
    now.value = v.at;
    ready.value = true;

    from = shown.value;
    to = new Map([...nextLive].map(([id, l]) => [id, { in: l.rate.in, out: l.rate.out, totalIn: l.total.in, totalOut: l.total.out }]));
    // A first sample starts from its totals rather than from zero.
    if (!from.size) from = to;
    start = performance.now();
    if (!frame) frame = requestAnimationFrame(step);
  };

  let off: (() => void) | undefined;
  onMounted(() => {
    off = Events.On("traffic", (ev) => take(ev.data as TrafficView));
    TrafficService.Watch(true)
      .then((v) => v && take(v))
      .catch(() => {});
  });
  onUnmounted(() => {
    off?.();
    if (frame) cancelAnimationFrame(frame);
    TrafficService.Watch(false).catch(() => {});
  });

  return { ready, live, shown, history, now };
}
