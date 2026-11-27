<script setup lang="ts">
// CheckHost answers where a host goes as the user types, and tests on
// request that it is reachable through the same path the proxy uses.
import { Events } from "@wailsio/runtime";
import { computed, inject, onMounted, onUnmounted, ref, watch } from "vue";
import { AppService, CheckService, ConfigService, ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type {
  CheckProgress,
  RouteResult,
  StatusView,
  TestResult,
} from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import HostKeySheet from "./HostKeySheet.vue";
import { type NextStep, installCommand, nextStepLabels, progressLabel, resultView, routeView } from "./check";
import type { Section } from "./status";
import type { Draft } from "./useDraft";

const props = defineProps<{ status: StatusView | null }>();
const emit = defineEmits<{ navigate: [section: Section, anchor?: string]; tools: [] }>();
const d = inject<Draft>("draft");

const input = ref("");
const field = ref<HTMLInputElement | null>(null);
const route = ref<RouteResult | null>(null);
const testing = ref<{ id: string; progress: CheckProgress | null; slow: boolean } | null>(null);
const result = ref<TestResult | null>(null);
// resultApplied is the config's applied time when the result came in.
const resultApplied = ref("");
const recent = ref<{ input: string; title: string; outcome: string }[]>([]);
const sheet = ref<{ upstream: string; changed: boolean; busy: boolean } | null>(null);
const copied = ref(false);

const view = computed(() => (route.value && !route.value.invalid ? routeView(route.value, props.status) : null));
const outcome = computed(() => (result.value ? resultView(result.value) : null));
const stale = computed(() => !!result.value && (props.status?.appliedAt ?? "") !== resultApplied.value);
// steps are the result's next steps; a stale result only offers a recheck.
const steps = computed<NextStep[]>(() => (stale.value ? ["testAgain"] : (outcome.value?.steps ?? [])));

let seq = 0;
let lookup: ReturnType<typeof setTimeout> | undefined;
let slowTimer: ReturnType<typeof setTimeout> | undefined;

async function resolve(): Promise<void> {
  const text = input.value;
  if (!text.trim()) {
    route.value = null;
    return;
  }
  const r = await CheckService.Route(text);
  if (text === input.value) route.value = r;
}

function onInput(): void {
  if (testing.value) {
    void CheckService.Cancel(testing.value.id);
    testing.value = null;
  }
  result.value = null;
  clearTimeout(lookup);
  lookup = setTimeout(resolve, 150);
}

// armSlow shows "taking longer" after 10 s on one hop, not while waiting
// for an approval.
function armSlow(): void {
  clearTimeout(slowTimer);
  if (!testing.value || testing.value.progress?.approval) return;
  const id = testing.value.id;
  slowTimer = setTimeout(() => {
    if (testing.value?.id === id) testing.value.slow = true;
  }, 10_000);
}

async function runTest(connect = view.value?.test.connect ?? false): Promise<void> {
  const text = input.value;
  const id = String(++seq);
  testing.value = { id, progress: null, slow: false };
  result.value = null;
  armSlow();

  const res = await CheckService.Test(id, text, connect);
  if (testing.value?.id !== id) return;

  testing.value = null;
  clearTimeout(slowTimer);
  result.value = res;
  resultApplied.value = props.status?.appliedAt ?? "";

  const r = resultView(res);
  const entry = {
    input: text,
    title: view.value?.title ?? "",
    outcome: res.ok ? `Reachable in ${res.ms} ms` : r.message,
  };
  recent.value = [entry, ...recent.value.filter((x) => x.input !== text)].slice(0, 5);
}

function cancel(): void {
  if (testing.value) void CheckService.Cancel(testing.value.id);
}

function again(text: string): void {
  input.value = text;
  void resolve().then(() => runTest());
}

function focusField(): void {
  field.value?.focus();
  field.value?.select();
}

async function step(s: NextStep): Promise<void> {
  switch (s) {
    case "connectAndTest":
      return runTest(true);
    case "testAgain":
      return runTest();
    case "reviewHostKey":
    case "hostKeyDetails":
      sheet.value = { upstream: outcome.value?.hostKeyUpstream ?? "", changed: s === "hostKeyDetails", busy: false };
      return;
    case "openConnections":
      return emit("navigate", "connections");
    case "copyInstall":
      await navigator.clipboard?.writeText(installCommand);
      copied.value = true;
      return;
    case "checkName":
    case "checkPort":
      return focusField();
    case "showLog":
      return emit("navigate", "settings", "log");
    case "openPrivacy":
      return AppService.OpenPrivacySettings();
    case "connectTools":
      return emit("tools");
  }
}

async function trust(): Promise<void> {
  const hk = result.value?.failure?.hostKey;
  if (!sheet.value || !hk || !d) return;
  sheet.value.busy = true;
  if (!(await d.pinHostKey(sheet.value.upstream, hk.fingerprint))) {
    sheet.value.busy = false;
    return;
  }
  // Test again once the pinned key is applied.
  const retest = () => {
    sheet.value = null;
    void runTest(true);
  };
  if (!d.waiting.value) return retest();
  const stop = watch(d.waiting, (w) => {
    if (w) return;
    stop();
    retest();
  });
}

async function start(): Promise<void> {
  try {
    await ControlService.Start();
  } catch {
    // The status row shows why.
  }
}

async function openConfig(): Promise<void> {
  sheet.value = null;
  await ConfigService.OpenConfigFile();
}

// A config change or a start can move the host to another path.
watch(
  () => [props.status?.state, props.status?.appliedAt],
  () => void resolve(),
);

let off: (() => void) | undefined;

onMounted(() => {
  off = Events.On("check:progress", (ev) => {
    const p = ev.data as CheckProgress;
    if (testing.value?.id !== p.id) return;
    testing.value.progress = p;
    testing.value.slow = false;
    armSlow();
  });
});

onUnmounted(() => {
  off?.();
  clearTimeout(lookup);
  clearTimeout(slowTimer);
});

defineExpose({ focus: focusField });
</script>

<template>
  <h2>Check a host</h2>
  <section class="group check">
    <div class="group-row">
      <input
        ref="field"
        v-model="input"
        class="host-field"
        type="text"
        placeholder="Host, host:port or URL"
        aria-label="Host to check"
        autocomplete="off"
        spellcheck="false"
        @input="onInput"
        @keydown.enter="view && !view.test.disabled && !testing && runTest()"
      >
    </div>

    <div v-if="route?.invalid" class="group-row"><p class="error">{{ route.invalid }}</p></div>
    <div v-else-if="route?.configError" class="group-row">
      <div class="grow">
        <div class="row-title">The config file has an error</div>
        <div class="row-raw">{{ route.configError }}</div>
      </div>
    </div>

    <template v-else-if="view">
      <div class="group-row">
        <div class="grow">
          <div class="row-title">{{ view.title }}</div>
          <div class="row-detail">
            {{ view.detail }}
            <template v-if="route?.rule"> · <button type="button" class="link" @click="emit('navigate', 'routes')">Open route</button></template>
          </div>
          <div v-if="view.pathState" class="row-detail">{{ view.pathState }}</div>
          <div v-if="view.note" class="row-detail">{{ view.note }}</div>
        </div>
      </div>

      <div v-if="view.shadowed" class="group-row">
        <div class="grow">
          <div class="row-title"><span class="alert" role="img" aria-label="Note">⚠︎</span> {{ view.shadowed.title }}</div>
          <div class="row-detail">{{ view.shadowed.detail }}</div>
        </div>
        <button type="button" @click="emit('navigate', 'routes')">Change rule order</button>
      </div>

      <div class="group-row">
        <div class="grow">
          <div v-if="testing" class="row-detail" aria-live="polite">
            {{ progressLabel(testing.progress, route!.target) }}
            <template v-if="testing.slow"> This is taking longer than usual.</template>
          </div>
          <div v-else class="row-detail">
            {{ view.port }}<template v-if="view.test.disabled"> · {{ view.test.disabled }}</template>
            <template v-else-if="view.test.caption"> · {{ view.test.caption }}</template>
          </div>
        </div>
        <div class="actions">
          <button v-if="testing" type="button" @click="cancel">Cancel</button>
          <button v-else type="button" class="primary" :disabled="!!view.test.disabled" @click="runTest()">{{ view.test.label }}</button>
          <button v-if="!testing && (status?.state === 'stopped' || status?.state === 'error')" type="button" @click="start">
            Start
          </button>
        </div>
      </div>

      <div v-if="outcome" class="group-row result" :class="outcome.tone" aria-live="polite">
        <div class="grow">
          <div class="row-title">
            <span v-if="outcome.tone === 'ok'" class="ok-glyph" role="img" aria-label="Reachable">✓</span>
            <span v-else-if="outcome.tone === 'fail'" class="alert" role="img" aria-label="Failed">⚠︎</span>
            {{ outcome.message }}
          </div>
          <div v-if="outcome.hint" class="row-detail">{{ outcome.hint }}</div>
          <div v-if="stale" class="row-detail">The config changed since this check.</div>
          <div v-if="copied" class="row-detail">Copied: <code>{{ installCommand }}</code></div>
          <details v-if="outcome.detail" class="row-detail">
            <summary>Show details</summary>
            <div class="row-raw">{{ outcome.detail }}</div>
          </details>
        </div>
        <div class="actions">
          <button v-for="(s, i) in steps" :key="s" type="button" :class="{ primary: i === 0 }" @click="step(s)">
            {{ stale ? "Check again" : nextStepLabels[s] }}
          </button>
        </div>
      </div>
    </template>

    <template v-if="!input.trim()">
      <div v-if="!recent.length" class="group-row"><span class="muted">Try a host your tools fail to reach.</span></div>
      <button v-for="r in recent" :key="r.input" type="button" class="group-row recent" @click="again(r.input)">
        <span class="grow">
          <span class="row-title">{{ r.input }}</span>
          <span class="row-detail">{{ r.title }} · {{ r.outcome }}</span>
        </span>
      </button>
    </template>
  </section>

  <HostKeySheet
    v-if="sheet && result?.failure?.hostKey"
    :upstream="sheet.upstream"
    :via="route?.via"
    :host-key="result.failure.hostKey"
    :changed="sheet.changed"
    :busy="sheet.busy"
    @trust="trust"
    @cancel="sheet = null"
    @open-config="openConfig"
  />
</template>
