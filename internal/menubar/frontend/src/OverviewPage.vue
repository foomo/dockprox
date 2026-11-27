<script setup lang="ts">
// OverviewPage shows, in order: the status row (the proxy's state, the fix
// for a failed start, changes in the file that are not applied), Check a
// host, Connections, and Where traffic goes.
import { computed, ref } from "vue";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import CheckHost from "./CheckHost.vue";
import ConnectionsGroup from "./ConnectionsGroup.vue";
import PathsGroup from "./PathsGroup.vue";
import { ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import { type Action, type Section, actionLabel, statusRow } from "./status";

const props = defineProps<{ status: StatusView | null }>();
// navigate opens a section, scrolled to the element with id anchor.
const emit = defineEmits<{ navigate: [section: Section, anchor?: string] }>();

const row = computed(() => statusRow(props.status));
const busy = ref(false);
// failed is an error a call returned; the status row covers most.
const failed = ref("");

async function run(a: Action): Promise<void> {
  if (a === "changePort" || a === "showLog") {
    emit("navigate", "settings", a === "showLog" ? "log" : "listen");
    return;
  }

  busy.value = true;
  failed.value = "";
  try {
    await (a === "start" ? ControlService.Start() : ControlService.Stop());
  } catch (e) {
    // A failed Start shows in the status row with its reason.
    if (a === "stop") failed.value = String(e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section v-if="row" class="group" aria-label="Status">
    <div class="group-row status-row">
      <div class="grow">
        <div class="row-title">{{ row.title }}</div>
        <div v-if="row.detail" class="row-detail">{{ row.detail }}</div>
        <div v-if="row.raw" class="row-raw">{{ row.raw }}</div>
        <div v-if="failed" class="row-raw">{{ failed }}</div>
      </div>
      <div class="actions">
        <button
          v-for="(a, i) in row.actions"
          :key="a"
          type="button"
          :class="{ primary: i === 0 }"
          :disabled="busy || !!row.disabled"
          :title="row.disabled"
          @click="run(a)"
        >
          {{ actionLabel(status, a) }}
        </button>
      </div>
    </div>
    <div v-if="row.drift" class="group-row">
      <div class="grow">
        <div class="row-title"><span class="alert" role="img" aria-label="Needs attention">⚠︎</span> Changes in the file are not applied</div>
        <div class="row-raw">{{ row.drift }}</div>
      </div>
    </div>
  </section>

  <template v-if="status">
    <CheckHost :status="status" @navigate="(s, a) => emit('navigate', s, a)" />
    <ConnectionsGroup v-if="status.upstreams.length || status.forwards.length" :status="status" @navigate="emit('navigate', $event)" />
    <PathsGroup :status="status" @navigate="emit('navigate', $event)" />
  </template>
</template>
