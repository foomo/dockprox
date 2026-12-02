<script setup lang="ts">
// TrafficMap draws where traffic goes as a graph: your tools reach
// Dockprox, which sends each route through its hops (outermost via first)
// to where it ends: the internet, a fixed target, or the network behind
// the last hop. A connection several routes share is one node. Edges take
// the state of the hop they lead into, and connected ones carry moving
// packets. Scroll or drag pans, pinch or ⌘-scroll zooms; clicking a node
// traces its paths and opens its card with the actions. highlight traces
// a node's paths while nothing is hovered or selected; the default slot
// floats over the top left.
import { computed, inject, onMounted, onUnmounted, ref, watch } from "vue";
import type { PathView, StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import FailureSheet from "./FailureSheet.vue";
import Icon from "./Icon.vue";
import { typeLabels } from "./check";
import { type ConnRow, tunnelRow, upstreamRow } from "./connections";
import type { Section } from "./status";
import { type EdgeState, type GraphEdge, type GraphNode, type Vias, graph, related } from "./topology";
import { useConnActions } from "./useConnActions";
import type { Draft } from "./useDraft";

const props = defineProps<{ status: StatusView; paths: PathView[]; highlight?: string | null }>();
const emit = defineEmits<{ navigate: [section: Section] }>();

const d = inject<Draft>("draft");
const vias = computed<Vias>(() =>
  Object.fromEntries(Object.entries(d?.cfg.value.upstreams ?? {}).map(([n, u]) => [n, (u as { via?: string }).via || undefined])),
);
const g = computed(() => graph(props.paths, props.status, vias.value));
const byId = computed(() => new Map(g.value.nodes.map((n) => [n.id, n])));

// Node sizes: the radius an edge stops at.
const radius: Record<string, number> = { tools: 30, dockprox: 32, route: 22, upstream: 24, port: 18, internet: 34, network: 26, target: 24 };

function edgePath(e: GraphEdge): { d: string; mx: number; my: number } {
  const a = byId.value.get(e.from);
  const b = byId.value.get(e.to);
  if (!a || !b) return { d: "", mx: 0, my: 0 };
  const x0 = a.x + (radius[a.kind] ?? 20) + 4;
  const x3 = b.x - (radius[b.kind] ?? 20) - 4;
  const dx = Math.max(30, (x3 - x0) / 2);
  const [x1, x2] = [x0 + dx, x3 - dx];
  // The midpoint of the cubic, for the failure mark.
  const mx = (x0 + 3 * x1 + 3 * x2 + x3) / 8;
  const my = (a.y + b.y) / 2;
  return { d: `M${x0},${a.y} C${x1},${a.y} ${x2},${b.y} ${x3},${b.y}`, mx, my };
}
const edges = computed(() => g.value.edges.map((e) => ({ ...e, ...edgePath(e) })));

// Selection and hover trace a node's paths; the rest dims.
const selected = ref<string | null>(null);
const hovered = ref<string | null>(null);
const focus = computed(() => hovered.value ?? selected.value ?? (props.highlight && byId.value.has(props.highlight) ? props.highlight : null));
const lit = computed(() => (focus.value ? related(g.value, focus.value) : null));
const dim = (id: string) => !!lit.value && !lit.value.has(id);
const sel = computed(() => (selected.value ? byId.value.get(selected.value) : undefined));
watch(g, () => {
  if (selected.value && !byId.value.has(selected.value)) selected.value = null;
});

// Pan and zoom: the scene is drawn at scale k, offset by (tx, ty).
const box = ref<HTMLElement | null>(null);
const view = ref({ k: 1, tx: 0, ty: 0, w: 600, h: 440 });
let touched = false;

function bounds() {
  const xs = g.value.nodes.map((n) => n.x);
  const ys = g.value.nodes.map((n) => n.y);
  return { x0: Math.min(...xs) - 70, x1: Math.max(...xs) + 70, y0: Math.min(...ys) - 60, y1: Math.max(...ys) + 70 };
}

const minFit = 0.72;
// maxFit lets a small graph grow with a large window.
const maxFit = 1.6;

function fit(): void {
  const { w, h } = view.value;
  const b = bounds();
  // Never below minFit: past that, labels are too small to read, and
  // the rest of the map is a drag away.
  const k = Math.max(minFit, Math.min(w / (b.x1 - b.x0), h / (b.y1 - b.y0), maxFit));
  // Too wide to fit: start at your tools and Dockprox; too tall: center on
  // Dockprox's row.
  const tx = (b.x1 - b.x0) * k > w ? 12 - b.x0 * k : w / 2 - ((b.x0 + b.x1) / 2) * k;
  const ty = (b.y1 - b.y0) * k > h ? h / 2 : h / 2 - ((b.y0 + b.y1) / 2) * k;
  view.value = { ...view.value, k, tx, ty };
}

function zoomAt(factor: number, cx: number, cy: number): void {
  const v = view.value;
  const k = Math.min(3, Math.max(0.3, v.k * factor));
  const f = k / v.k;
  view.value = { ...v, k, tx: cx - (cx - v.tx) * f, ty: cy - (cy - v.ty) * f };
  touched = true;
}

function zoomBy(factor: number): void {
  zoomAt(factor, view.value.w / 2, view.value.h / 2);
}

function local(e: { clientX: number; clientY: number }): [number, number] {
  const r = box.value?.getBoundingClientRect();
  return r ? [e.clientX - r.left, e.clientY - r.top] : [0, 0];
}

function onWheel(e: WheelEvent): void {
  // Panels scroll as usual.
  if ((e.target as Element).closest(".map-card, .map-overlay")) return;
  e.preventDefault();
  if (e.ctrlKey || e.metaKey) {
    const [x, y] = local(e);
    zoomAt(Math.exp(-e.deltaY * 0.01), x, y);
    return;
  }
  view.value = { ...view.value, tx: view.value.tx - e.deltaX, ty: view.value.ty - e.deltaY };
  touched = true;
}

let drag: { x: number; y: number; tx: number; ty: number; moved: boolean } | null = null;

function onDown(e: PointerEvent): void {
  if ((e.target as Element).closest(".node, .map-card, .map-zoom")) return;
  drag = { x: e.clientX, y: e.clientY, tx: view.value.tx, ty: view.value.ty, moved: false };
  (e.currentTarget as Element).setPointerCapture(e.pointerId);
}

function onMove(e: PointerEvent): void {
  if (!drag) return;
  const dx = e.clientX - drag.x;
  const dy = e.clientY - drag.y;
  if (Math.abs(dx) + Math.abs(dy) > 3) drag.moved = true;
  view.value = { ...view.value, tx: drag.tx + dx, ty: drag.ty + dy };
}

function onUp(): void {
  if (drag && !drag.moved) selected.value = null;
  if (drag?.moved) touched = true;
  drag = null;
}

function onDbl(e: MouseEvent): void {
  if ((e.target as Element).closest(".node, .map-card, .map-zoom")) return;
  const [x, y] = local(e);
  zoomAt(1.6, x, y);
}

// cardW is the card's width plus its margins; a picked node under the
// card slides into the free area left of it.
const cardW = 264;

function pick(n: GraphNode): void {
  selected.value = selected.value === n.id ? null : n.id;
  if (!selected.value) return;
  const v = view.value;
  const sx = v.tx + n.x * v.k;
  if (sx > v.w - cardW - 40) view.value = { ...v, tx: (v.w - cardW) / 2 - n.x * v.k };
}

let ro: ResizeObserver | undefined;
onMounted(() => {
  box.value?.addEventListener("wheel", onWheel, { passive: false });
  ro = new ResizeObserver(([entry]) => {
    if (!entry) return;
    view.value = { ...view.value, w: entry.contentRect.width, h: entry.contentRect.height };
    if (!touched) fit();
  });
  if (box.value) ro.observe(box.value);
});
onUnmounted(() => {
  box.value?.removeEventListener("wheel", onWheel);
  ro?.disconnect();
});
// A new layout refits unless the user has moved the view.
watch(
  () => g.value.nodes.map((n) => n.id).join(),
  () => {
    if (!touched) fit();
  },
);

// The card: the selected node's details and actions.
const { pending, failure, act, details, fix } = useConnActions();
const portActs = useConnActions("start");

const card = computed(() => {
  const n = sel.value;
  if (!n) return null;
  const s = props.status;
  if (n.kind === "upstream") {
    const u = s.upstreams.find((x) => x.name === n.label);
    const target = u?.target ?? s.proxies.find((x) => x.name === n.label)?.addr ?? s.forwards.find((x) => x.name === n.label)?.addr;
    const row: ConnRow | undefined = u ? upstreamRow(u, s.autoconnect, !!s.fromFile) : undefined;
    const via = vias.value[n.label];
    const routes = g.value.nodes.filter((r) => r.kind === "route" && related(g.value, n.id).has(r.id)).flatMap((r) => r.hosts ?? []);
    return { n, kindLabel: typeLabels[n.type ?? ""] ?? n.type, target, row, via, hosts: routes, edit: "connections" as Section };
  }
  if (n.kind === "port") {
    const t = s.tunnels.find((x) => `port:${x.listen}` === n.id);
    const row = t ? tunnelRow(t, s.upstreams, !!s.fromFile) : undefined;
    return { n, kindLabel: t?.target ? `TCP forward to ${t.target}` : "SOCKS5 listener", row, port: true, edit: "ports" as Section };
  }
  if (n.kind === "route") {
    const hops = g.value.nodes.filter((h) => h.kind === "upstream" && related(g.value, n.id).has(h.id)).map((h) => h.label);
    return { n, kindLabel: n.direct ? "Goes direct" : `Through ${hops.join(" → ")}`, hosts: n.hosts ?? [], edit: "routes" as Section };
  }
  if (n.kind === "dockprox") {
    return { n, kindLabel: `${s.state === "running" ? "Running" : s.state} · ${s.listenAddr ?? ""}`, note: "Point your tools' HTTP and HTTPS proxy here.", edit: "settings" as Section };
  }
  if (n.kind === "internet") return { n, kindLabel: "Where direct traffic ends", note: "Hosts no route names, and direct routes, go here." };
  if (n.kind === "network") {
    return { n, kindLabel: `Behind ${n.hop}`, note: networkNotes[n.type ?? ""] ?? `These hosts are reached through ${n.hop}.`, hosts: n.hosts ?? [], edit: "routes" as Section };
  }
  if (n.kind === "target") {
    // A loopback target is the machine that dials it: the last hop, or
    // this Mac.
    const hop = g.value.edges.find((e) => e.to === n.id && e.from.startsWith("up:"))?.from.slice("up:".length);
    return {
      n,
      kindLabel: n.local ? (hop ? `${hop} itself` : "This Mac") : "Host",
      note: hop ? `${hop} connects to this address.` : "Dockprox connects to this address.",
    };
  }
  return { n, kindLabel: "Browsers, Docker, CLIs", note: "Anything that uses Dockprox as its proxy." };
});

// networkNotes say where a hop's traffic ends, by its type.
const networkNotes: Record<string, string> = {
  ssh: "The jumphost connects to these hosts from its own network.",
  openconnect: "These hosts are reached inside the VPN.",
  http: "The proxy connects to these hosts; where they are is up to it.",
  socks5: "The proxy connects to these hosts; where they are is up to it.",
};

function runRow(row: ConnRow, port?: boolean): void {
  const a = port ? portActs : { act, details };
  if (!row.action) return;
  if (row.action.kind === "fix") return a.details(row);
  if (row.action.kind === "reviewHostKey") return emit("navigate", "connections");
  void a.act(row.name, row.action.kind);
}

const stateText: Record<EdgeState, string> = {
  up: "Connected",
  connecting: "Connecting…",
  failed: "Failed",
  idle: "Not connected",
  stateless: "Dialed per request",
  direct: "Direct",
};

// short keeps a label within its column.
function short(s: string): string {
  return s.length > 24 ? `${s.slice(0, 23)}…` : s;
}

const zoomPct = computed(() => `${Math.round(view.value.k * 100)}%`);
</script>

<template>
  <section class="group map" aria-label="Map of where traffic goes">
    <div
      ref="box"
      class="map-stage"
      @pointerdown="onDown"
      @pointermove="onMove"
      @pointerup="onUp"
      @pointercancel="onUp"
      @dblclick="onDbl"
      @keydown.esc="selected = null"
    >
      <svg :width="view.w" :height="view.h" class="map-svg" role="img" aria-label="Traffic graph">
        <defs>
          <pattern id="map-dots" :width="24 * view.k" :height="24 * view.k" patternUnits="userSpaceOnUse" :x="view.tx" :y="view.ty">
            <circle :cx="1.2 * view.k" :cy="1.2 * view.k" :r="Math.max(0.6, 1.1 * view.k)" class="map-dot" />
          </pattern>
          <radialGradient id="g-core" cx="35%" cy="30%" r="80%">
            <stop offset="0" stop-color="rgb(120 180 255)" />
            <stop offset="1" stop-color="rgb(0 90 215)" />
          </radialGradient>
          <radialGradient id="g-globe" cx="35%" cy="30%" r="85%">
            <stop offset="0" stop-color="rgb(110 215 235)" />
            <stop offset="1" stop-color="rgb(20 120 190)" />
          </radialGradient>
          <linearGradient id="g-ssh" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="rgb(255 184 70)" /><stop offset="1" stop-color="rgb(245 130 0)" /></linearGradient>
          <linearGradient id="g-vpn" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="rgb(205 125 245)" /><stop offset="1" stop-color="rgb(150 60 210)" /></linearGradient>
          <linearGradient id="g-proxy" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="rgb(120 130 255)" /><stop offset="1" stop-color="rgb(80 80 215)" /></linearGradient>
          <linearGradient id="g-fwd" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="rgb(90 215 225)" /><stop offset="1" stop-color="rgb(30 160 185)" /></linearGradient>
          <filter id="glow" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="4" /></filter>
        </defs>
        <rect :width="view.w" :height="view.h" fill="url(#map-dots)" />

        <g :transform="`translate(${view.tx} ${view.ty}) scale(${view.k})`">
          <!-- Edges, under the nodes. -->
          <g v-for="e in edges" :key="e.id" class="edge" :class="[e.state, { dim: dim(e.id), lit: lit?.has(e.id) }]">
            <path :id="`p-${e.id}`" :d="e.d" class="edge-under" />
            <path :d="e.d" class="edge-line" />
            <template v-if="e.state === 'up' || e.state === 'direct' || e.state === 'stateless'">
              <circle v-for="i in e.state === 'up' ? 3 : 1" :key="i" r="2.6" class="packet">
                <animateMotion :dur="e.state === 'up' ? '2.4s' : '3.6s'" :begin="`${(i - 1) * 0.8}s`" repeatCount="indefinite" :path="e.d" />
              </circle>
            </template>
            <g v-if="e.state === 'failed'" :transform="`translate(${e.mx} ${e.my})`" class="break">
              <circle r="7" />
              <path d="M-2.6,-2.6 L2.6,2.6 M2.6,-2.6 L-2.6,2.6" />
            </g>
          </g>

          <!-- Nodes. -->
          <g
            v-for="n in g.nodes"
            :key="n.id"
            class="node"
            :class="[n.kind, n.type, n.state, { dim: dim(n.id), selected: selected === n.id }]"
            :transform="`translate(${n.x} ${n.y})`"
            tabindex="0"
            role="button"
            :aria-label="`${n.label}${n.state ? ', ' + stateText[n.state] : ''}`"
            @click.stop="pick(n)"
            @keydown.enter.prevent="pick(n)"
            @pointerenter="hovered = n.id"
            @pointerleave="hovered = null"
          >
            <g class="body">
            <!-- Your tools: a laptop. -->
            <template v-if="n.kind === 'tools'">
              <circle r="30" class="plate" />
              <g class="glyph laptop">
                <rect x="-14" y="-11" width="28" height="18" rx="2.5" />
                <path d="M-19,11 H19" />
              </g>
            </template>

            <!-- Dockprox: the core, pulsing while it runs. -->
            <template v-else-if="n.kind === 'dockprox'">
              <circle v-if="n.state === 'up'" r="32" class="pulse" />
              <circle v-if="n.state === 'up'" r="32" class="pulse late" />
              <circle r="30" fill="url(#g-core)" class="core" />
              <g class="core-glyph" transform="scale(1.25) translate(-12 -12)">
                <path d="M6 19a3 3 0 1 0 0-6 3 3 0 0 0 0 6z M18 11a3 3 0 1 0 0-6 3 3 0 0 0 0 6z M9 16h3a4 4 0 0 0 4-4V11" />
              </g>
            </template>

            <!-- A route: a deck of host cards with the count. -->
            <template v-else-if="n.kind === 'route'">
              <rect x="-13" y="-19" width="30" height="22" rx="4" class="card-back" />
              <rect x="-15" y="-15" width="30" height="22" rx="4" class="card-back" />
              <rect x="-17" y="-11" width="30" height="22" rx="4" class="card-front" :class="{ direct: n.direct }" />
              <text x="-2" y="4" class="count">{{ n.label === "Everything else" ? "∗" : (n.hosts?.length ?? 0) }}</text>
            </template>

            <!-- A connection: a shape per type inside its state ring. -->
            <template v-else-if="n.kind === 'upstream'">
              <circle v-if="n.state === 'up'" r="27" class="halo" filter="url(#glow)" />
              <circle v-if="n.state !== 'stateless'" r="27" class="ring" />
              <path v-if="n.type === 'openconnect'" d="M0,-20 L16,-13 V0 C16,10 8,16 0,20 C-8,16 -16,10 -16,0 V-13 Z" fill="url(#g-vpn)" class="shape" />
              <path v-else-if="n.type === 'http' || n.type === 'socks5'" d="M0,-21 L21,0 L0,21 L-21,0 Z" fill="url(#g-proxy)" class="shape" />
              <path v-else-if="n.type === 'forward'" d="M-10,-18 H10 L20,0 L10,18 H-10 L-20,0 Z" fill="url(#g-fwd)" class="shape" />
              <rect v-else x="-18" y="-18" width="36" height="36" rx="9" fill="url(#g-ssh)" class="shape" />
              <path v-if="n.type === 'openconnect'" d="M-6,-1 V-5 A6,6 0 0 1 6,-5 V-1 M-8,-1 H8 V9 H-8 Z" class="mark" />
              <path v-else-if="n.type === 'http' || n.type === 'socks5'" d="M-6,6 L6,-6 M-1,-6 H6 V1" class="mark" />
              <path v-else-if="n.type === 'forward'" d="M-7,0 H7 M2,-5 L7,0 L2,5" class="mark" />
              <path v-else d="M-8,-6 L-2,0 L-8,6 M0,7 H8" class="mark" />
              <g v-if="n.state === 'failed'" transform="translate(18 -18)" class="badge"><circle r="7" /><text y="3.5">!</text></g>
            </template>

            <!-- A local port: a socket. -->
            <template v-else-if="n.kind === 'port'">
              <circle r="18" class="socket" />
              <path d="M-5,-6 V-1 M5,-6 V-1 M-8,-1 H8 V3 A8,8 0 0 1 -8,3 Z M0,8 V12" class="socket-glyph" />
            </template>

            <!-- The internet: a turning globe. -->
            <template v-else-if="n.kind === 'internet'">
              <circle r="34" class="halo-globe" />
              <circle r="30" fill="url(#g-globe)" class="globe" />
              <g class="meridians">
                <ellipse rx="12" ry="30"><animate attributeName="rx" values="30;0.5;30" dur="9s" repeatCount="indefinite" /></ellipse>
                <ellipse rx="22" ry="30"><animate attributeName="rx" values="0.5;30;0.5" dur="9s" repeatCount="indefinite" /></ellipse>
                <path d="M-30,0 H30 M-26,-14 H26 M-26,14 H26" />
              </g>
            </template>

            <!-- The network behind a hop: a cloud in the hop's color. -->
            <template v-else-if="n.kind === 'network'">
              <path d="M-22,14 H22 A10,10 0 0 0 23,-5 A13,13 0 0 0 -1,-14 A11,11 0 0 0 -19,-3 A8.5,8.5 0 0 0 -22,14 Z" class="cloud" />
              <path d="M-8,6 L0,-2 L8,6" class="cloud-glyph" />
              <circle cx="-8" cy="6" r="2.4" class="cloud-dot" />
              <circle cy="-2" r="2.4" class="cloud-dot" />
              <circle cx="8" cy="6" r="2.4" class="cloud-dot" />
            </template>

            <!-- A target on loopback: a laptop, the machine that dials it. -->
            <template v-else-if="n.local">
              <circle r="24" class="plate" />
              <g class="glyph laptop" transform="scale(0.8)">
                <rect x="-14" y="-11" width="28" height="18" rx="2.5" />
                <path d="M-19,11 H19" />
              </g>
            </template>

            <!-- Any other target: a host. -->
            <template v-else>
              <rect x="-15" y="-17" width="30" height="15" rx="3.5" class="host" />
              <rect x="-15" y="2" width="30" height="15" rx="3.5" class="host" />
              <path d="M-9,-9.5 h.01 M-9,9.5 h.01 M-2,-9.5 H9 M-2,9.5 H9" class="host-line" />
            </template>

            </g>
            <text :y="(radius[n.kind] ?? 20) + 16" class="label">{{ short(n.label) }}<title>{{ n.label }}</title></text>
            <text v-if="n.sub" :y="(radius[n.kind] ?? 20) + 29" class="sub">{{ n.sub }}</text>
          </g>
        </g>
      </svg>

      <div v-if="$slots.default" class="map-overlay" @pointerdown.stop @dblclick.stop>
        <slot />
      </div>

      <div class="map-zoom" @pointerdown.stop @dblclick.stop>
        <button type="button" aria-label="Zoom out" @click="zoomBy(1 / 1.25)">−</button>
        <span class="pct">{{ zoomPct }}</span>
        <button type="button" aria-label="Zoom in" @click="zoomBy(1.25)">+</button>
        <button type="button" class="fit" @click="touched = false; fit()">Fit</button>
      </div>

      <Transition name="card">
        <aside v-if="card" class="map-card" @pointerdown.stop @dblclick.stop>
          <div class="map-card-head">
            <span class="swatch" :class="[card.n.kind, card.n.type]" />
            <div class="grow">
              <div class="row-title">{{ card.n.kind === "route" && card.n.hosts?.length ? `${card.n.hosts.length} host${card.n.hosts.length > 1 ? "s" : ""}` : card.n.label }}</div>
              <div class="row-detail">{{ card.kindLabel }}</div>
            </div>
            <button type="button" class="close" aria-label="Close" @click="selected = null"><Icon name="close" /></button>
          </div>
          <div v-if="card.target" class="map-card-line selectable"><span class="muted">Address</span>{{ card.target }}</div>
          <div v-if="card.via" class="map-card-line"><span class="muted">Through</span>{{ card.via }}</div>
          <div v-if="card.row" class="map-card-line">
            <span class="muted">State</span><span :class="{ 'state-bad': card.row.alert, 'state-ok': card.row.ok }">{{ card.row.state }}</span>
          </div>
          <p v-if="card.row?.failure" class="map-card-note">{{ card.row.failure.message }}</p>
          <p v-if="card.note" class="map-card-note">{{ card.note }}</p>
          <template v-if="card.hosts?.length">
            <div class="map-card-sub">{{ card.n.kind === "route" ? "Hosts" : "Hosts through it" }}</div>
            <ul class="map-hosts">
              <li v-for="h in card.hosts.slice(0, 6)" :key="h" class="selectable">{{ h }}</li>
              <li v-if="card.hosts.length > 6" class="more">and {{ card.hosts.length - 6 }} more</li>
            </ul>
          </template>
          <div class="map-card-actions">
            <button v-if="card.edit" type="button" @click="emit('navigate', card.edit)">Edit…</button>
            <button
              v-if="card.row?.action"
              type="button"
              class="primary"
              :disabled="(card.port ? portActs.pending.value : pending)[card.row.name]"
              @click="runRow(card.row, card.port)"
            >
              {{ card.row.action.label }}
            </button>
          </div>
        </aside>
      </Transition>
    </div>

    <div class="map-legend" aria-hidden="true">
      <span><i class="up" />Connected</span>
      <span><i class="connecting" />Connecting</span>
      <span><i class="failed" />Failed</span>
      <span><i class="idle" />Not connected</span>
      <span><i class="stateless" />Proxy</span>
      <span><i class="direct" />Direct</span>
      <span class="map-hint">Drag to move · pinch or ⌘-scroll to zoom · click a node</span>
    </div>
  </section>

  <FailureSheet v-if="failure" :view="failure.view" :busy="failure.busy" :copied="failure.copied" @fix="fix" @close="failure = null" />
  <FailureSheet
    v-if="portActs.failure.value"
    :view="portActs.failure.value.view"
    :busy="portActs.failure.value.busy"
    :copied="portActs.failure.value.copied"
    @fix="portActs.fix"
    @close="portActs.failure.value = null"
  />
</template>
