<script setup lang="ts">
// TrafficSpark charts the live rate each way over the last two minutes:
// received as a filled area, sent as a line over it, on one axis. Hovering
// shows a crosshair with both rates at that second. compact drops the
// axis label and the hover, for the summary in the corner.
import { computed, ref } from "vue";
import { type Point, formatRate, historyLen } from "./traffic";

const props = withDefaults(defineProps<{ points: Point[]; width?: number; height?: number; compact?: boolean; now?: number; seconds?: number }>(), {
  width: 240,
  height: 64,
  compact: false,
  now: 0,
  seconds: historyLen,
});

// pad keeps the line's stroke and the dots inside the box.
const pad = 3;

// span is the time the chart covers, so a young history grows in from the
// right instead of stretching; older points fall off the left.
// The compact chart has no time axis, so it stretches a young history over
// its width, at least ten seconds.
const windowMs = computed(() => (props.seconds - 1) * 1000);
const shownPoints = computed(() => props.points.filter((p) => (props.points.at(-1)?.t ?? 0) - p.t <= windowMs.value));
const span = computed(() => {
  if (!props.compact) return windowMs.value;
  const first = shownPoints.value[0]?.t ?? 0;
  const last = shownPoints.value.at(-1)?.t ?? 0;
  return Math.max(10_000, last - first);
});

const peak = computed(() => Math.max(1024, ...shownPoints.value.map((p) => Math.max(p.in, p.out))) * 1.15);
const end = computed(() => props.points.at(-1)?.t ?? props.now);

function x(t: number): number {
  return props.width - pad - ((end.value - t) / span.value) * (props.width - 2 * pad);
}

function y(v: number): number {
  return props.height - pad - (v / peak.value) * (props.height - 2 * pad);
}

function line(key: "in" | "out"): string {
  return shownPoints.value.map((p, i) => `${i ? "L" : "M"}${x(p.t).toFixed(1)},${y(p[key]).toFixed(1)}`).join(" ");
}

function area(key: "in" | "out"): string {
  const pts = shownPoints.value;
  const first = pts[0];
  const last = pts.at(-1);
  if (!first || !last) return "";
  const base = (props.height - pad).toFixed(1);
  return `${line(key)} L${x(last.t).toFixed(1)},${base} L${x(first.t).toFixed(1)},${base} Z`;
}

const last = computed(() => props.points.at(-1));
const paths = computed(() => ({ inLine: line("in"), inArea: area("in"), outLine: line("out"), outArea: area("out") }));

// The hover: the point under the pointer.
const hover = ref<Point | null>(null);
const box = ref<SVGSVGElement | null>(null);

function onMove(e: PointerEvent): void {
  if (props.compact || !props.points.length) return;
  const r = box.value?.getBoundingClientRect();
  if (!r) return;
  const px = ((e.clientX - r.left) / r.width) * props.width;
  let best = shownPoints.value[0] ?? null;
  for (const p of shownPoints.value) if (best && Math.abs(x(p.t) - px) < Math.abs(x(best.t) - px)) best = p;
  hover.value = best;
}

const tipLeft = computed(() => {
  if (!hover.value) return 0;
  return Math.min(Math.max(x(hover.value.t), 52), props.width - 52);
});

function ago(t: number): string {
  const s = Math.round((end.value - t) / 1000);
  return s <= 0 ? "now" : `${s} s ago`;
}

const summary = computed(() => {
  const l = props.points.at(-1);
  return l ? `Received ${formatRate(l.in)}, sent ${formatRate(l.out)}; peak ${formatRate(peak.value / 1.15)} in the last two minutes.` : "No traffic yet.";
});
</script>

<template>
  <div class="spark" :class="{ compact }" :style="{ width: `${width}px` }">
    <svg
      ref="box"
      :viewBox="`0 0 ${width} ${height}`"
      :width="width"
      :height="height"
      role="img"
      :aria-label="summary"
      @pointermove="onMove"
      @pointerleave="hover = null"
    >
      <defs>
        <linearGradient :id="`spark-rx-${compact ? 'c' : 'f'}`" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" class="spark-rx-stop" stop-opacity="0.42" />
          <stop offset="1" class="spark-rx-stop" stop-opacity="0.02" />
        </linearGradient>
      </defs>
      <line v-if="!compact" :x1="pad" :x2="width - pad" :y1="height - pad + 0.5" :y2="height - pad + 0.5" class="spark-base" />
      <line v-if="!compact" :x1="pad" :x2="width - pad" :y1="pad + 0.5" :y2="pad + 0.5" class="spark-grid" />
      <template v-if="shownPoints.length > 1">
        <path :d="paths.inArea" :fill="`url(#spark-rx-${compact ? 'c' : 'f'})`" />
        <path :d="paths.outArea" class="spark-tx-area" />
        <path :d="paths.inLine" class="spark-line rx" />
        <path :d="paths.outLine" class="spark-line tx" />
        <template v-if="!hover && last">
          <circle :cx="x(last.t)" :cy="y(last.in)" r="2.6" class="spark-dot rx" />
          <circle :cx="x(last.t)" :cy="y(last.out)" r="2.6" class="spark-dot tx" />
        </template>
      </template>
      <template v-if="hover">
        <line :x1="x(hover.t)" :x2="x(hover.t)" :y1="pad" :y2="height - pad" class="spark-cross" />
        <circle :cx="x(hover.t)" :cy="y(hover.in)" r="3.2" class="spark-dot rx" />
        <circle :cx="x(hover.t)" :cy="y(hover.out)" r="3.2" class="spark-dot tx" />
      </template>
    </svg>
    <span v-if="!compact" class="spark-peak">{{ formatRate(peak / 1.15) }}</span>
    <span v-if="!compact" class="spark-span">{{ seconds >= 120 ? "2 min" : `${seconds} s` }}</span>
    <div v-if="hover" class="spark-tip" :style="{ left: `${tipLeft}px` }">
      <div class="spark-tip-when">{{ ago(hover.t) }}</div>
      <div><i class="rx" />{{ formatRate(hover.in) }}</div>
      <div><i class="tx" />{{ formatRate(hover.out) }}</div>
    </div>
    <p v-if="!compact && shownPoints.length < 2" class="spark-wait">Collecting…</p>
  </div>
</template>
