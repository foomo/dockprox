<script setup lang="ts">
// SettingsPage holds the app's preferences (appearance, autoconnect,
// traffic on the map, start at login, Full Disk Access), the config file,
// the general config fields and tun mode's sudoers file.
import { computed, onMounted, onUnmounted, ref } from "vue";
import { AppService, ConfigService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { AppPrefs } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import SchemaForm from "./SchemaForm.vue";
import type { Config, FieldError } from "./draft";
import { type Schema, def } from "./schema";

const props = defineProps<{
  root: Schema;
  cfg: Config;
  errors: FieldError[];
  names: string[];
  configPath: string;
  // autoconnect is the live setting from the status.
  autoconnect: boolean;
}>();

const modes = [
  { id: "system", label: "System" },
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
];
const prefs = ref<AppPrefs | null>(null);
const failed = ref("");
const installing = ref(false);

// usesTun is set when an openconnect upstream runs in tun mode, which
// needs the sudoers file.
const usesTun = computed(() =>
  Object.values(props.cfg.upstreams ?? {}).some((u) => (u as { type?: string; tun?: boolean }).type === "openconnect" && (u as { tun?: boolean }).tun),
);

async function load(): Promise<void> {
  try {
    prefs.value = await AppService.Prefs();
  } catch (e) {
    failed.value = String(e);
  }
}

async function run(fn: () => Promise<void>): Promise<void> {
  failed.value = "";
  try {
    await fn();
  } catch (e) {
    failed.value = String(e);
  }
  await load();
}

function setAppearance(mode: string): Promise<void> {
  if (prefs.value) prefs.value.appearance = mode;
  return run(() => AppService.SetAppearance(mode));
}

async function installSudoers(): Promise<void> {
  installing.value = true;
  await run(() => AppService.InstallSudoers());
  installing.value = false;
}

function onVisible(): void {
  if (document.visibilityState === "visible") void load();
}

onMounted(() => {
  void load();
  document.addEventListener("visibilitychange", onVisible);
});
onUnmounted(() => document.removeEventListener("visibilitychange", onVisible));
</script>

<template>
  <p v-if="failed" class="banner error">{{ failed }}</p>

  <h2>App</h2>
  <section class="group">
    <div class="group-row">
      <div class="grow">Appearance</div>
      <div class="segmented" role="radiogroup" aria-label="Appearance">
        <button
          v-for="m in modes"
          :key="m.id"
          type="button"
          role="radio"
          :aria-checked="prefs?.appearance === m.id"
          :aria-pressed="prefs?.appearance === m.id"
          @click="setAppearance(m.id)"
        >
          {{ m.label }}
        </button>
      </div>
    </div>
    <div class="group-row">
      <label class="grow" for="autoconnect">
        <div>Connect automatically</div>
        <div class="row-detail">Open a jumphost or VPN when a request needs it. Off: only connections you open yourself are used.</div>
      </label>
      <input
        id="autoconnect"
        class="switch"
        type="checkbox"
        role="switch"
        :checked="autoconnect"
        @change="run(() => AppService.SetAutoconnect(($event.target as HTMLInputElement).checked))"
      >
    </div>
    <div class="group-row">
      <label class="grow" for="traffic">
        <div>Show traffic on the map</div>
        <div class="row-detail">Count the bytes through each route, local port and connection, for live rates and totals on the map. Off: nothing is counted.</div>
      </label>
      <input
        id="traffic"
        class="switch"
        type="checkbox"
        role="switch"
        :checked="prefs?.traffic"
        :disabled="!prefs"
        @change="run(() => AppService.SetTraffic(($event.target as HTMLInputElement).checked))"
      >
    </div>
    <div class="group-row">
      <label class="grow" for="login">
        <div>Start at login</div>
        <div class="row-detail">Open Dockprox in the menu bar when you log in.</div>
      </label>
      <input
        id="login"
        class="switch"
        type="checkbox"
        role="switch"
        :checked="prefs?.startAtLogin"
        :disabled="!prefs"
        @change="run(() => AppService.SetStartAtLogin(($event.target as HTMLInputElement).checked))"
      >
    </div>
    <div class="group-row">
      <div class="grow">
        <div>Full Disk Access</div>
        <div class="row-detail">
          <template v-if="prefs?.fullDiskAccess">Allowed. Dockprox can read 1Password's data for op:// secrets and the SSH agent.</template>
          <template v-else>Needed for op:// secrets and the 1Password SSH agent. After allowing it, quit and reopen Dockprox.</template>
        </div>
      </div>
      <span v-if="prefs?.fullDiskAccess" class="conn-state"><span class="ok-glyph" aria-hidden="true">✓</span>Allowed</span>
      <button v-else-if="prefs" type="button" @click="run(() => AppService.OpenPrivacySettings())">Open System Settings</button>
    </div>
  </section>

  <h2 id="config-file">Config file</h2>
  <section class="group">
    <div class="group-row">
      <div class="grow">
        <div class="selectable">{{ configPath }}</div>
        <div class="row-detail">
          Dockprox reads this file at start and applies every save. To use another file, start the app with
          <code>--config</code>.
        </div>
      </div>
      <div class="actions">
        <button type="button" @click="run(() => AppService.RevealConfig())">Show in Finder</button>
        <button type="button" @click="ConfigService.OpenConfigFile()">Open in editor</button>
      </div>
    </div>
  </section>
  <h2>General</h2>
  <section class="group form-group">
    <SchemaForm
      :root="root"
      :schema="def(root, 'Config')"
      :cfg="cfg"
      :path="[]"
      :errors="errors"
      :upstream-names="names"
      :omit="['version', 'upstreams', 'rules', 'listeners', 'chrome', 'logLevel']"
    />
  </section>
  <template v-if="usesTun || prefs?.sudoersInstalled">
    <h2>VPN tun mode</h2>
    <section class="group">
      <div class="group-row">
        <div class="grow">
          <div>Sudoers file</div>
          <div class="row-detail">
            <template v-if="prefs?.sudoersInstalled">Installed at <code>{{ prefs.sudoersPath }}</code>. Tun mode runs openconnect with sudo without asking for a password.</template>
            <template v-else>Tun mode runs openconnect with sudo. Installing lets it do so without a password prompt; macOS asks for your administrator password once.</template>
          </div>
        </div>
        <div class="actions">
          <button v-if="prefs?.sudoersInstalled" type="button" @click="run(() => AppService.RevealSudoers())">Show in Finder</button>
          <button type="button" :class="{ primary: !prefs?.sudoersInstalled }" :disabled="installing" @click="installSudoers">
            <template v-if="installing"><span class="spinner" aria-hidden="true" />Installing…</template>
            <template v-else>{{ prefs?.sudoersInstalled ? "Reinstall…" : "Install…" }}</template>
          </button>
        </div>
      </div>
    </section>
  </template>
</template>
