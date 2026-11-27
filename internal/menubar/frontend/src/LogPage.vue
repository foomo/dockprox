<script setup lang="ts">
// LogPage follows the log: Tail when it opens, then log:lines events.
import { Events } from "@wailsio/runtime";
import { nextTick, onMounted, onUnmounted, ref } from "vue";
import { LogService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import LogView from "./LogView.vue";

const max = 2000;

defineProps<{ level: string }>();
const emit = defineEmits<{ level: [level: string] }>();

const lines = ref<string[]>([]);
const follow = ref(true);
const view = ref<HTMLElement | null>(null);

function append(more: string[]): void {
  lines.value = [...lines.value, ...more].slice(-max);
  if (follow.value) {
    void nextTick(() => view.value?.scrollTo({ top: view.value.scrollHeight }));
  }
}

let off: (() => void) | undefined;

onMounted(async () => {
  off = Events.On("log:lines", (ev) => append(ev.data as string[]));
  lines.value = [];
  append((await LogService.Tail(max)) ?? []);
});

onUnmounted(() => off?.());
</script>

<template>
  <section class="logpage">
    <div class="row">
      <label class="inline">Level
        <select :value="level || 'info'" @change="emit('level', ($event.target as HTMLSelectElement).value)">
          <option v-for="l in ['debug', 'info', 'warn', 'error']" :key="l" :value="l">{{ l }}</option>
        </select>
      </label>
      <span class="spacer" />
      <label class="inline">Follow <input v-model="follow" class="switch" type="checkbox" role="switch"></label>
    </div>
    <div ref="view" class="scroll">
      <LogView :lines="lines" />
    </div>
  </section>
</template>
