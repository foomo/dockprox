<script setup lang="ts">
// ConnectionsGroup lists the connections with their state and the
// connect and disconnect actions; fixed targets show a TCP probe.
import { type Ref, computed, inject, ref } from "vue";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import ConnRowView from "./ConnRow.vue";
import FailureSheet from "./FailureSheet.vue";
import HostKeySheet from "./HostKeySheet.vue";
import { cap, forwardRow, proxyRow, upstreamRow } from "./connections";
import type { Section } from "./status";
import { useConnActions } from "./useConnActions";
import { useProbe } from "./useProbe";

const props = defineProps<{ status: StatusView }>();
const emit = defineEmits<{ navigate: [section: Section] }>();

const checking = inject<Ref<boolean>>("checking", ref(false));
const answering = useProbe(() => props.status);
const { pending, sheet, failure, act, details, fix, trust, openConfig } = useConnActions();

const rows = computed(() => {
  const s = props.status;
  return cap([
    ...s.upstreams.map((u) => upstreamRow(u, s.autoconnect, !!s.fromFile, checking.value)),
    ...s.forwards.map((f) => forwardRow(f, answering.value[f.name], !!s.fromFile)),
    ...s.proxies.map(proxyRow),
  ]);
});
</script>

<template>
  <div class="group-head">
    <h2>Connections</h2>
    <span class="caption">{{ status.fromFile ? "From the config file; live state appears when Dockprox runs." : "" }}</span>
    <button type="button" class="link" @click="emit('navigate', 'connections')">Open Connections</button>
  </div>
  <section class="group">
    <ConnRowView
      v-for="r in rows.shown"
      :key="r.name"
      :row="r"
      :pending="pending[r.name]"
      @act="act(r.name, r.action!.kind, r.hostKey, r.changedKey)"
      @details="details(r)"
    />
    <div v-if="rows.more" class="group-row">
      <button type="button" class="link" @click="emit('navigate', 'connections')">and {{ rows.more }} more · Open Connections</button>
    </div>
  </section>

  <HostKeySheet
    v-if="sheet"
    :upstream="sheet.upstream"
    :host-key="sheet.hostKey"
    :changed="sheet.changed"
    :busy="sheet.busy"
    @trust="trust"
    @cancel="sheet = null"
    @open-config="openConfig"
  />
  <FailureSheet
    v-if="failure"
    :view="failure.view"
    :busy="failure.busy"
    :copied="failure.copied"
    @fix="fix"
    @close="failure = null"
  />
</template>
