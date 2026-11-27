<script setup lang="ts">
// SettingsPage holds the app's appearance, the config file, the general
// config fields, Chrome and the log.
import { onMounted, ref } from "vue";
import { AppService, ConfigService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import SchemaForm from "./SchemaForm.vue";
import LogPage from "./LogPage.vue";
import type { Config, FieldError } from "./draft";
import { type Schema, def } from "./schema";

defineProps<{ root: Schema; cfg: Config; errors: FieldError[]; names: string[]; configPath: string }>();
const emit = defineEmits<{ level: [level: string] }>();

const modes = [
  { id: "system", label: "System" },
  { id: "light", label: "Light" },
  { id: "dark", label: "Dark" },
];
const appearance = ref("system");

async function setAppearance(mode: string): Promise<void> {
  const prev = appearance.value;
  appearance.value = mode;
  try {
    await AppService.SetAppearance(mode);
  } catch {
    appearance.value = prev;
  }
}

onMounted(async () => {
  try {
    appearance.value = await AppService.Appearance();
  } catch {
    // Keep System.
  }
});
</script>

<template>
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
          :aria-checked="appearance === m.id"
          :aria-pressed="appearance === m.id"
          @click="setAppearance(m.id)"
        >
          {{ m.label }}
        </button>
      </div>
    </div>
  </section>

  <h2 id="config-file">Config file</h2>
  <section class="group">
    <div class="group-row">
      <div class="grow">
        <div class="selectable">{{ configPath }}</div>
        <div class="row-detail">
          dockprox reads this file at start and applies every save. To use another file, start the app with
          <code>--config</code>.
        </div>
      </div>
      <button type="button" @click="ConfigService.OpenConfigFile()">Open in editor</button>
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
      :omit="['version', 'upstreams', 'rules', 'listeners', 'chrome']"
    />
  </section>
  <h2>Chrome</h2>
  <section class="group form-group">
    <SchemaForm :root="root" :schema="def(root, 'Chrome')" :cfg="cfg" :path="['chrome']" :errors="errors" :upstream-names="names" />
  </section>
  <h2 id="log">Log</h2>
  <section class="group form-group log-group">
    <LogPage :level="cfg.logLevel ?? ''" @level="emit('level', $event)" />
  </section>
</template>
