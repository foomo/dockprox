<script setup lang="ts">
// OverviewPage shows, in order: the status row (the proxy's state, the fix
// for a failed start, changes in the file that are not applied), Check a
// host, then Connections and Where traffic goes as a list or as a map.
import { Events } from "@wailsio/runtime";
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import type { PathView, StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import CheckHost from "./CheckHost.vue";
import Icon from "./Icon.vue";
import ConnectTools from "./ConnectTools.vue";
import ConnectionsGroup from "./ConnectionsGroup.vue";
import PathsGroup from "./PathsGroup.vue";
import TrafficMap from "./TrafficMap.vue";
import { AppService, CheckService, ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import { type Action, type Section, actionLabel, statusRow } from "./status";

const props = defineProps<{ status: StatusView | null }>();
// navigate opens a section, scrolled to the element with id anchor.
const emit = defineEmits<{ navigate: [section: Section, anchor?: string] }>();

const row = computed(() => statusRow(props.status));
// paths are the routes by path; none means everything goes direct. null
// until loaded.
const paths = ref<PathView[] | null>(null);
// empty is the first-run state: no routes, so a check always says Direct.
// A failed start replaces it.
const empty = computed(() => paths.value?.length === 0 && props.status?.state !== "error");
const tools = ref(false);
// view is List or Map, kept across launches.
const view = ref(localStorage.getItem("overview.view") === "map" ? "map" : "list");
watch(view, (v) => localStorage.setItem("overview.view", v));

async function loadPaths(): Promise<void> {
  paths.value = (await CheckService.Paths()) ?? [];
}

let off: (() => void) | undefined;

watch(() => [props.status?.state, props.status?.appliedAt], () => void loadPaths());
onMounted(() => {
  void loadPaths();
  // While stopped, a saved file changes the paths too.
  off = Events.On("config:changed", () => void loadPaths());
});
onUnmounted(() => off?.());
// busy is the Start or Stop in flight; its button shows the progress.
const busy = ref<Action | null>(null);
// failed is an error a call returned; the status row covers most.
const failed = ref("");

async function run(a: Action): Promise<void> {
  if (a === "showLog") {
    emit("navigate", "logs");
    return;
  }
  if (a === "changePort") {
    emit("navigate", "settings", "listen");
    return;
  }
  if (a === "openPrivacy") {
    void AppService.OpenPrivacySettings().catch((e) => (failed.value = String(e)));
    return;
  }

  busy.value = a;
  failed.value = "";
  try {
    if (a === "installSudoers") {
      // Then start again, as the menu bar's install does.
      await AppService.InstallSudoers();
      await ControlService.Start();
    } else {
      await (a === "start" ? ControlService.Start() : ControlService.Stop());
    }
  } catch (e) {
    // A failed Start shows in the status row with its reason.
    if (a !== "start") failed.value = String(e);
  } finally {
    busy.value = null;
  }
}
</script>

<template>
  <section v-if="row" class="group" aria-label="Status">
    <div class="group-row status-row">
      <div class="symbol" :class="status?.state" aria-hidden="true"><Icon name="power" /></div>
      <div class="grow">
        <div class="row-title">{{ row.title }}</div>
        <div class="row-detail">{{ row.detail }}</div>
        <div v-if="row.raw" class="row-raw">{{ row.raw }}</div>
        <div v-if="failed" class="row-raw">{{ failed }}</div>
      </div>
      <div class="actions">
        <button
          v-for="(a, i) in row.actions"
          :key="a"
          type="button"
          :class="{ primary: i === 0, wide: a === 'start' || a === 'stop' }"
          :disabled="!!busy || !!row.disabled"
          :title="row.disabled"
          @click="run(a)"
        >
          <template v-if="busy === a"><span class="spinner" aria-hidden="true" />{{ a === "stop" ? "Stopping…" : a === "installSudoers" ? "Installing…" : "Starting…" }}</template>
          <template v-else>{{ actionLabel(status, a) }}</template>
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

  <template v-if="status && paths">
    <section v-if="empty" class="group padded empty-state">
      <div class="row-title">Everything goes direct right now</div>
      <p class="row-detail">
        Dockprox connects to every host directly. Add a route to send chosen hosts through a jumphost, VPN or proxy, and leave
        the rest alone.
      </p>
      <div class="actions">
        <button type="button" class="primary" @click="emit('navigate', 'routes')">Add a route</button>
        <button type="button" @click="tools = true">Connect your tools</button>
        <button type="button" class="link" @click="emit('navigate', 'settings', 'config-file')">I already have a config file</button>
      </div>
    </section>
    <template v-else>
      <CheckHost :status="status" @navigate="(s, a) => emit('navigate', s, a)" @tools="tools = true" />
      <div class="view-switch">
        <div class="segmented" role="radiogroup" aria-label="View">
          <button
            v-for="v in [{ id: 'list', label: 'List' }, { id: 'map', label: 'Map' }]"
            :key="v.id"
            type="button"
            role="radio"
            :aria-checked="view === v.id"
            :aria-pressed="view === v.id"
            @click="view = v.id"
          >
            <Icon :name="v.id" />{{ v.label }}
          </button>
        </div>
      </div>
      <template v-if="view === 'list'">
        <ConnectionsGroup v-if="status.upstreams.length || status.forwards.length || status.proxies.length" :status="status" @navigate="emit('navigate', $event)" />
        <PathsGroup :status="status" :paths="paths" @navigate="emit('navigate', $event)" />
      </template>
      <TrafficMap v-else :status="status" :paths="paths" @navigate="emit('navigate', $event)" />
    </template>
  </template>

  <ConnectTools v-if="tools" :listen="status?.listenAddr ?? ''" @close="tools = false" />
</template>
