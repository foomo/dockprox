<script setup lang="ts">
// LogPage follows the log: Tail when it opens, then log:lines events.
import { Events } from "@wailsio/runtime";
import { nextTick, onMounted, onUnmounted, ref, shallowRef } from "vue";
import { AppService, LogService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import LogView, { type LogLine } from "./LogView.vue";

const max = 2000;

defineProps<{ level: string }>();
const emit = defineEmits<{ level: [level: string] }>();

// Each line keeps an id, so trimming the top does not re-render the rest.
const lines = shallowRef<LogLine[]>([]);
let nextId = 0;
const follow = ref(true);
const view = ref<HTMLElement | null>(null);
const path = ref("");
const failed = ref("");

function append(more: string[]): void {
  lines.value = [...lines.value, ...more.map((text) => ({ id: nextId++, text }))].slice(-max);
  if (follow.value) {
    void nextTick(() => view.value?.scrollTo({ top: view.value.scrollHeight }));
  }
}

async function reveal(): Promise<void> {
  failed.value = "";
  try {
    await AppService.RevealLog();
  } catch (e) {
    failed.value = String(e);
  }
}

let off: (() => void) | undefined;

onMounted(async () => {
  off = Events.On("log:lines", (ev) => append(ev.data as string[]));
  lines.value = [];
  void AppService.Prefs()
    .then((p) => (path.value = p.logPath))
    .catch(() => {});
  append((await LogService.Tail(max)) ?? []);
});

onUnmounted(() => off?.());
</script>

<template>
  <section class="logpage">
    <p v-if="failed" class="banner error">{{ failed }}</p>
    <div class="row">
      <label class="inline">Level
        <select :value="level || 'info'" @change="emit('level', ($event.target as HTMLSelectElement).value)">
          <option v-for="l in ['debug', 'info', 'warn', 'error']" :key="l" :value="l">{{ l }}</option>
        </select>
      </label>
      <label class="inline">Follow <input v-model="follow" class="switch" type="checkbox" role="switch"></label>
      <span class="spacer" />
      <button type="button" @click="reveal">Show in Finder</button>
    </div>
    <div ref="view" class="scroll">
      <LogView :lines="lines" />
    </div>
    <div class="caption selectable">{{ path }}</div>
  </section>
</template>
