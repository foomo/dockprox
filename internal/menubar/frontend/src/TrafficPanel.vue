<script setup lang="ts">
// TrafficPanel is the traffic part of a map node's card: the totals each
// way with their live rate, the last two minutes, and what it is made
// of: a route's rules, or for a VPN in tun mode Dockprox's share of it.
import { computed } from "vue";
import TrafficSpark from "./TrafficSpark.vue";
import type { GraphNode } from "./topology";
import { type Count, type Point, formatBytes, formatRate, formatSince } from "./traffic";
import type { Live, Shown } from "./useTraffic";

const props = defineProps<{
  node: GraphNode;
  live?: Live;
  shown?: Shown;
  history: Point[];
  now: number;
  // rules are a route's rules with their traffic, by pattern.
  rules?: { pattern: string; live?: Live; shown?: Shown }[];
}>();

const total = computed(() => props.live?.total);
const hop = computed(() => props.node.kind === "upstream" && props.node.state !== "stateless");
const since = computed(() => {
  const s = total.value?.since;
  if (!s) return "";
  return `${hop.value ? "since connected" : "since Dockprox started"} ${formatSince(s, props.now)} ago`;
});

// own is Dockprox's share of a VPN that other apps use too.
const own = computed(() => {
  const t = total.value;
  const o = t?.own as Count | null | undefined;
  if (!t || !o) return null;
  const all = t.in + t.out;
  const mine = Math.min(all, o.in + o.out);
  return { pct: all ? Math.round((mine / all) * 100) : 0, mine, other: all - mine, iface: t.iface };
});

const ruleMax = computed(() => Math.max(1, ...(props.rules ?? []).map((r) => (r.live?.total.in ?? 0) + (r.live?.total.out ?? 0))));

const note = computed(() => {
  if (!hop.value) return "";
  if (props.node.type === "ssh") return "Everything through this jumphost, SSH encryption included.";
  if (own.value) return `Everything through ${own.value.iface}, other apps included.`;
  if (props.node.type === "openconnect") return "Everything through this VPN.";
  return "";
});
</script>

<template>
  <section class="traffic" aria-label="Traffic">
    <div class="traffic-head">
      <span class="map-card-sub-label">Traffic</span>
      <span class="traffic-since">{{ since }}</span>
    </div>

    <div class="traffic-totals">
      <div class="traffic-total rx">
        <span class="traffic-dir"><i class="rx" />Received</span>
        <strong>{{ formatBytes(shown?.totalIn ?? total?.in ?? 0) }}</strong>
        <span class="traffic-rate" :class="{ idle: !live?.active }">{{ formatRate(shown?.in ?? 0) }}</span>
      </div>
      <div class="traffic-total tx">
        <span class="traffic-dir"><i class="tx" />Sent</span>
        <strong>{{ formatBytes(shown?.totalOut ?? total?.out ?? 0) }}</strong>
        <span class="traffic-rate" :class="{ idle: !live?.active }">{{ formatRate(shown?.out ?? 0) }}</span>
      </div>
    </div>

    <TrafficSpark :points="history" :now="now" :width="236" :height="60" />

    <div class="traffic-conns">
      <span><b>{{ total?.open ?? 0 }}</b> open</span>
      <span><b>{{ total?.conns ?? 0 }}</b> connection{{ total?.conns === 1 ? "" : "s" }}</span>
    </div>

    <div v-if="own" class="traffic-share" :aria-label="`Dockprox ${own.pct}% of the VPN's traffic`">
      <div class="traffic-share-bar">
        <span class="mine" :style="{ width: `${own.pct}%` }" />
        <span class="other" :style="{ width: `${100 - own.pct}%` }" />
      </div>
      <div class="traffic-share-legend">
        <span><i class="mine" />Dockprox {{ formatBytes(own.mine) }}</span>
        <span><i class="other" />Other apps {{ formatBytes(own.other) }}</span>
      </div>
    </div>

    <p v-if="note" class="map-card-note">{{ note }}</p>

    <template v-if="rules?.length">
      <div class="map-card-sub">By rule</div>
      <ul class="traffic-rules">
        <li v-for="r in rules" :key="r.pattern">
          <div class="traffic-rule-top">
            <span class="selectable traffic-rule-name">{{ r.pattern === "*" ? "Everything else" : r.pattern }}</span>
            <span class="traffic-rule-num">{{ formatBytes((r.shown?.totalIn ?? 0) + (r.shown?.totalOut ?? 0)) }}</span>
          </div>
          <div class="traffic-rule-bar">
            <span
              class="rx"
              :style="{ width: `${((r.live?.total.in ?? 0) / ruleMax) * 100}%` }"
            />
            <span
              class="tx"
              :style="{ width: `${((r.live?.total.out ?? 0) / ruleMax) * 100}%` }"
            />
          </div>
          <div v-if="r.live?.active" class="traffic-rule-rate">
            ↓ {{ formatRate(r.shown?.in ?? 0) }} · ↑ {{ formatRate(r.shown?.out ?? 0) }}
          </div>
        </li>
      </ul>
    </template>
  </section>
</template>
