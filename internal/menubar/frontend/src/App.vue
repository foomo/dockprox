<script setup lang="ts">
// App is the window shell: a sidebar with the status card and the
// sections, and the section's page. Every page but Map and Overview edits
// the one config draft, saved from the bar on top; Start and Stop are on
// the bar on every page.
import { Events } from "@wailsio/runtime";
import { nextTick, onMounted, onUnmounted, provide, ref } from "vue";
import { AppService, ConfigService, ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import ChromePage from "./ChromePage.vue";
import ConnectionsPage from "./ConnectionsPage.vue";
import LocalPortsPage from "./LocalPortsPage.vue";
import Icon from "./Icon.vue";
import LogPage from "./LogPage.vue";
import MapPage from "./MapPage.vue";
import OverviewPage from "./OverviewPage.vue";
import SettingsPage from "./SettingsPage.vue";
import Sidebar from "./Sidebar.vue";
import RoutesPage from "./RoutesPage.vue";
import type { Schema } from "./schema";
import { stabilizer } from "./stable";
import { type Section, actionLabel, sections } from "./status";
import { useDraft } from "./useDraft";
import { useWake } from "./useWake";

const section = ref<Section>("map");
const root = ref<Schema | null>(null);
const schemaError = ref("");
const status = ref<StatusView | null>(null);
const setStatus = stabilizer<StatusView>((v) => {
  status.value = v;
});
const scrolled = ref(false);
const version = ref("");
const d = useDraft();
provide("draft", d);
provide("checking", useWake(status));

async function navigate(s: Section, anchor?: string): Promise<void> {
  section.value = s;
  scrolled.value = false;
  document.querySelector("main")?.scrollTo({ top: 0 });
  if (!anchor) return;
  await nextTick();
  const el = document.getElementById(anchor);
  el?.scrollIntoView({ block: "center" });
  if (el instanceof HTMLInputElement) el.focus();
}

// power is the Start or Stop in flight.
const power = ref<"start" | "stop" | null>(null);

async function toggle(): Promise<void> {
  const a = status.value?.state === "running" ? "stop" : "start";
  power.value = a;
  try {
    await (a === "start" ? ControlService.Start() : ControlService.Stop());
  } catch (e) {
    // A failed Start shows in the status card and on Overview.
    if (a === "stop") d.banner.value = String(e);
  } finally {
    power.value = null;
  }
}

let off: (() => void) | undefined;

onMounted(async () => {
  const offStatus = Events.On("status", (ev) => {
    setStatus(ev.data as StatusView);
  });
  // The menu bar's "Check a host…" opens the window on the field.
  const offCheck = Events.On("window:check", async () => {
    await navigate("map");
    await nextTick();
    document.querySelector<HTMLInputElement>("input.host-field[aria-label='Host to check']")?.focus();
  });
  // A clicked notification opens the section it is about.
  const offNavigate = Events.On("window:navigate", (ev) => {
    const s = ev.data as Section;
    if (sections.some((x) => x.id === s)) void navigate(s);
  });
  off = () => {
    offStatus();
    offCheck();
    offNavigate();
  };

  try {
    setStatus(await ConfigService.Status());
  } catch {
    // The next status event fills it in.
  }

  try {
    version.value = (await AppService.Prefs()).version;
  } catch {
    // No version shown.
  }

  try {
    root.value = (await ConfigService.Schema()) as Schema;
  } catch (e) {
    schemaError.value = String(e);
  }
});

onUnmounted(() => off?.());
</script>

<template>
  <div class="app">
    <Sidebar :status="status" :section="section" :version="version" @select="navigate" />

    <div class="content">
      <header class="toolbar" :class="{ scrolled }">
        <span class="title">{{ sections.find((s) => s.id === section)?.label }}</span>
        <span class="spacer" />
        <template v-if="(section !== 'map' && section !== 'overview') || d.dirty.value">
          <span v-if="d.dirty.value" class="muted">Unsaved changes</span>
          <button type="button" :disabled="!d.dirty.value" @click="d.load">Revert</button>
          <button type="button" class="primary" :disabled="!d.dirty.value || d.waiting.value" @click="d.preview">Save…</button>
        </template>
        <button
          v-if="status"
          type="button"
          class="power wide"
          :class="{ primary: status.state === 'stopped' || status.state === 'error' }"
          :disabled="!!power || status.state === 'starting'"
          @click="toggle"
        >
          <span v-if="power || status.state === 'starting'" class="spinner" aria-hidden="true" />
          <Icon v-else name="power" />
          {{ power === "stop" ? "Stopping…" : power || status.state === "starting" ? "Starting…" : actionLabel(status, status.state === "running" ? "stop" : "start") }}
        </button>
      </header>

      <div class="banners">
        <div v-if="d.banner.value" class="banner" @click="d.banner.value = ''">{{ d.banner.value }}</div>
        <div v-if="d.loadError.value" class="banner error">{{ d.loadError.value }}</div>
        <div v-if="schemaError" class="banner error">{{ schemaError }}</div>
        <div v-if="d.saveError.value" class="banner error">{{ d.saveError.value }}</div>
        <div v-if="d.waiting.value" class="banner">Saved; applying…</div>
        <div
          v-if="d.result.value"
          class="banner"
          :class="{ error: d.result.value.error || d.result.value.items?.some((i) => i.error) }"
          @click="d.result.value = null"
        >
          <div>Applied: {{ d.result.value.summary || "no change" }}<template v-if="d.result.value.discarded"> (discarded)</template></div>
          <div v-if="d.result.value.error">{{ d.result.value.error }}</div>
          <div v-for="it in d.result.value.items ?? []" :key="it.kind + it.name">{{ it.kind }} {{ it.name }} {{ it.action }}: {{ it.error }}</div>
          <div v-for="c in d.result.value.cut ?? []" :key="c.upstream">Cut {{ c.upstream }} ({{ c.reason }})</div>
        </div>
        <p v-for="e in d.errors.value.filter((x) => x.path === '')" :key="e.message" class="banner error">{{ e.message }}</p>
      </div>

      <main :class="{ full: section === 'map' }" @scroll="scrolled = ($event.target as HTMLElement).scrollTop > 0">
        <MapPage v-if="section === 'map'" :status="status" @navigate="navigate" />
        <OverviewPage v-else-if="section === 'overview'" :status="status" @navigate="navigate" />
        <template v-else-if="root">
          <RoutesPage v-if="section === 'routes'" :root="root" :cfg="d.cfg.value" :errors="d.errors.value" @navigate="navigate" />
          <template v-else-if="section === 'connections' || section === 'ports'">
            <template v-if="status">
              <ConnectionsPage
                v-if="section === 'connections'"
                :root="root"
                :cfg="d.cfg.value"
                :errors="d.errors.value"
                :renames="d.renames"
                :file-names="d.fileNames.value"
                :status="status"
              />
              <LocalPortsPage v-else :root="root" :cfg="d.cfg.value" :errors="d.errors.value" :status="status" />
            </template>
          </template>
          <ChromePage
            v-else-if="section === 'chrome'"
            :root="root"
            :cfg="d.cfg.value"
            :errors="d.errors.value"
            :names="d.names.value"
            :running="status?.state === 'running'"
          />
          <LogPage v-else-if="section === 'logs'" :level="d.cfg.value.logLevel ?? ''" @level="d.setLevel" />
          <SettingsPage
            v-else
            :root="root"
            :cfg="d.cfg.value"
            :errors="d.errors.value"
            :names="d.names.value"
            :config-path="status?.configPath ?? ''"
            :autoconnect="status?.autoconnect ?? true"
          />
        </template>
      </main>
    </div>

    <div v-if="d.confirm.value" class="dialog">
      <div class="panel" role="dialog" aria-modal="true" aria-labelledby="confirm-title">
        <h2 id="confirm-title">Save changes</h2>
        <p v-if="d.confirm.value.stopped">The proxy is not running; the file is saved and applies on Start.</p>
        <p v-else>{{ d.confirm.value.summary || "No change to the running proxy." }}</p>
        <template v-if="d.confirm.value.cost.length">
          <p>These sessions will be cut:</p>
          <ul>
            <li v-for="c in d.confirm.value.cost" :key="c.upstream">{{ c.upstream }} ({{ c.state }}, {{ c.reason }})</li>
          </ul>
        </template>
        <div class="row end">
          <button type="button" @click="d.confirm.value = null">Cancel</button>
          <button type="button" class="primary" @click="d.save(d.confirm.value.cost.map((c) => c.upstream))">Save</button>
        </div>
      </div>
    </div>
  </div>
</template>
