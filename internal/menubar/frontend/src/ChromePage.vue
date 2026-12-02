<script setup lang="ts">
// ChromePage opens the isolated Chrome profile that uses Dockprox and
// edits the config's chrome section.
import { ref } from "vue";
import { AppService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import SchemaForm from "./SchemaForm.vue";
import type { Config, FieldError } from "./draft";
import { type Schema, def } from "./schema";

defineProps<{ root: Schema; cfg: Config; errors: FieldError[]; names: string[]; running: boolean }>();

const failed = ref("");
const launching = ref(false);

async function launch(): Promise<void> {
  failed.value = "";
  launching.value = true;
  try {
    await AppService.LaunchChrome();
  } catch (e) {
    failed.value = String(e);
  }
  launching.value = false;
}
</script>

<template>
  <p v-if="failed" class="banner error">{{ failed }}</p>

  <h2>Isolated Chrome</h2>
  <section class="group">
    <div class="group-row">
      <div class="grow">
        <div>Chrome with its own profile</div>
        <div class="row-detail">
          Every request goes through Dockprox. Cookies, logins and extensions stay apart from your own Chrome.
          <template v-if="!running">Start Dockprox first.</template>
        </div>
      </div>
      <button type="button" class="primary" :disabled="!running || launching" @click="launch">
        <template v-if="launching"><span class="spinner" aria-hidden="true" />Launching…</template>
        <template v-else>Launch Chrome</template>
      </button>
    </div>
  </section>

  <h2>Options</h2>
  <section class="group form-group">
    <SchemaForm :root="root" :schema="def(root, 'Chrome')" :cfg="cfg" :path="['chrome']" :errors="errors" :upstream-names="names" />
  </section>
</template>
