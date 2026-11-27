<script setup lang="ts">
// ConnectionsGroup lists the connections with their state and the
// connect and disconnect actions; fixed targets show a TCP probe.
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { type ConnAction, cap, forwardRow, upstreamRow } from "./connections";
import type { Section } from "./status";

const props = defineProps<{ status: StatusView }>();
const emit = defineEmits<{ navigate: [section: Section] }>();

const answering = ref<Record<string, boolean>>({});
const pending = ref<Record<string, boolean>>({});
const failed = ref("");

const rows = computed(() => {
  const s = props.status;
  return cap([
    ...s.upstreams.map((u) => upstreamRow(u, s.autoconnect, !!s.fromFile)),
    ...s.forwards.map((f) => forwardRow(f, answering.value[f.name], !!s.fromFile)),
  ]);
});

async function probe(): Promise<void> {
  if (props.status.state !== "running" || !props.status.forwards.length) return;
  answering.value = (await ControlService.ProbeForwards()) ?? {};
}

async function act(name: string, kind: ConnAction): Promise<void> {
  // The first press switches the row; a second is a no-op.
  if (pending.value[name]) return;
  pending.value[name] = true;
  failed.value = "";
  try {
    await (kind === "connect" ? ControlService.ConnectUpstream(name) : ControlService.DisconnectUpstream(name));
  } catch (e) {
    failed.value = String(e);
  } finally {
    pending.value[name] = false;
  }
}

function onVisible(): void {
  if (document.visibilityState === "visible") void probe();
}

watch(() => [props.status.state, props.status.appliedAt], () => void probe());
onMounted(() => {
  void probe();
  document.addEventListener("visibilitychange", onVisible);
});
onUnmounted(() => document.removeEventListener("visibilitychange", onVisible));
</script>

<template>
  <div class="group-head">
    <h2>Connections</h2>
    <button type="button" class="link" @click="emit('navigate', 'connections')">Open Connections</button>
  </div>
  <section class="group">
    <div v-if="status.fromFile" class="group-row muted">Shown from the config file. Live state appears when dockprox runs.</div>
    <div v-for="r in rows.shown" :key="r.name" class="group-row">
      <div class="grow">
        <div class="row-title">{{ r.name }}</div>
        <div class="row-detail">{{ r.description }}</div>
      </div>
      <span class="conn-state">
        <span v-if="r.alert" class="alert" role="img" aria-label="Failed">⚠︎</span>
        <span v-else-if="r.ok" role="img" aria-label="OK">✓</span>
        {{ r.state }}
      </span>
      <button v-if="r.action" type="button" :disabled="pending[r.name]" @click="act(r.name, r.action.kind)">{{ r.action.label }}</button>
    </div>
    <div v-if="rows.more" class="group-row">
      <button type="button" class="link" @click="emit('navigate', 'connections')">and {{ rows.more }} more · Open Connections</button>
    </div>
    <div v-if="failed" class="group-row row-raw">{{ failed }}</div>
  </section>
</template>
