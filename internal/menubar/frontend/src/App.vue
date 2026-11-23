<script setup lang="ts">
// App is the config window: it loads the config file as a draft, edits it
// in pages generated from the schema, and saves it through the
// ConfigService. The watcher applies a saved file; config:changed reports
// the result.
import { Events } from "@wailsio/runtime";
import { computed, onMounted, onUnmounted, reactive, ref, watch } from "vue";
import { ConfigService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { Applied, CostItem, StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import ListPage from "./ListPage.vue";
import LogPage from "./LogPage.vue";
import SchemaForm from "./SchemaForm.vue";
import UpstreamsPage from "./UpstreamsPage.vue";
import type { Config, FieldError } from "./draft";
import { type Schema, def } from "./schema";

const pages = ["Main", "Upstreams", "Rules", "Listeners", "Chrome", "Log"] as const;
type Page = (typeof pages)[number];

const page = ref<Page>("Main");
const root = ref<Schema | null>(null);
const cfg = ref<Config>({});
const hash = ref("");
const renames = reactive<Record<string, string>>({});
const fileNames = ref<string[]>([]);
const baseline = ref("");
const errors = ref<FieldError[]>([]);
const loadError = ref("");
const banner = ref("");
const status = ref<StatusView | null>(null);
const result = ref<Applied | null>(null);
const saveError = ref("");
// ownHash is the hash of the file the window's last save wrote; a
// config:changed with it is the window's own change.
const ownHash = ref("");
const waiting = ref(false);
const confirm = ref<{ summary: string; cost: CostItem[]; stopped: boolean } | null>(null);

const dirty = computed(() => JSON.stringify(cfg.value) !== baseline.value || Object.keys(renames).length > 0);
const names = computed(() => Object.keys(cfg.value.upstreams ?? {}));

async function load(): Promise<void> {
  try {
    const d = await ConfigService.Load();
    cfg.value = (d.config as Config) ?? {};
    hash.value = d.hash;
    for (const k of Object.keys(renames)) delete renames[k];
    fileNames.value = Object.keys(cfg.value.upstreams ?? {});
    baseline.value = JSON.stringify(cfg.value);
    loadError.value = "";
    void validate();
  } catch (e) {
    loadError.value = String(e);
  }
}

function draft() {
  return { config: cfg.value, hash: hash.value, renames: { ...renames } };
}

async function validate(): Promise<void> {
  try {
    errors.value = (await ConfigService.Validate(draft())) ?? [];
  } catch (e) {
    errors.value = [{ path: "", message: String(e) }];
  }
}

let timer: ReturnType<typeof setTimeout> | undefined;
watch(
  cfg,
  () => {
    clearTimeout(timer);
    timer = setTimeout(validate, 300);
  },
  { deep: true },
);

function reloadExternal(): void {
  if (dirty.value) {
    banner.value = "The config file changed on disk; unsaved edits were discarded.";
  }
  void load();
}

async function preview(): Promise<void> {
  saveError.value = "";
  try {
    const p = await ConfigService.Preview(draft());
    confirm.value = { summary: p.summary, cost: p.cost ?? [], stopped: p.stopped };
  } catch (e) {
    saveError.value = String(e);
  }
}

async function save(ack: string[]): Promise<void> {
  confirm.value = null;
  saveError.value = "";
  try {
    const res = await ConfigService.Save(draft(), ack);
    if (res.errors?.length) {
      errors.value = res.errors;
      saveError.value = "Fix the errors before saving.";
    } else if (res.changedOnDisk) {
      reloadExternal();
    } else if (res.confirm?.length) {
      confirm.value = { summary: "More sessions would be cut than shown before.", cost: res.confirm, stopped: false };
    } else if (res.hash) {
      const changed = res.hash !== hash.value;
      hash.value = res.hash;
      for (const k of Object.keys(renames)) delete renames[k];
      fileNames.value = names.value;
      baseline.value = JSON.stringify(cfg.value);
      result.value = null;
      if (changed) {
        ownHash.value = res.hash;
        waiting.value = true;
      } else {
        banner.value = "Nothing to save.";
      }
    }
  } catch (e) {
    saveError.value = String(e);
  }
}

// onLevel is the log page's level switch: it writes only logLevel and
// keeps other unsaved edits.
async function onLevel(level: string): Promise<void> {
  try {
    const res = await ConfigService.SetLogLevel(level, hash.value);
    if (res.changedOnDisk) {
      reloadExternal();
    } else if (res.errors?.length) {
      errors.value = res.errors;
      saveError.value = "The config file has errors; fix them first.";
    } else if (res.hash) {
      hash.value = res.hash;
      ownHash.value = res.hash;
      const base = JSON.parse(baseline.value || "{}");
      base.logLevel = level;
      baseline.value = JSON.stringify(base);
      cfg.value.logLevel = level;
    }
  } catch (e) {
    saveError.value = String(e);
  }
}

const offs: (() => void)[] = [];

onMounted(async () => {
  offs.push(
    Events.On("config:changed", (ev) => {
      const a = ev.data as Applied;
      if (a.hash === ownHash.value) {
        result.value = a;
        waiting.value = false;
      } else {
        reloadExternal();
      }
    }),
    Events.On("status", (ev) => {
      status.value = ev.data as StatusView;
    }),
  );

  try {
    root.value = (await ConfigService.Schema()) as Schema;
  } catch (e) {
    loadError.value = String(e);
  }
  await load();
});

onUnmounted(() => offs.forEach((off) => off()));

const mainSchema = computed(() => (root.value ? def(root.value, "Config") : {}));
</script>

<template>
  <div class="app">
    <nav>
      <button v-for="p in pages" :key="p" type="button" :class="{ active: page === p }" @click="page = p">{{ p }}</button>
      <span class="spacer" />
      <span v-if="status" class="state">{{ status.state }}</span>
      <button type="button" :disabled="!dirty" @click="load">Revert</button>
      <button type="button" class="primary" :disabled="!dirty || waiting" @click="preview">Save…</button>
    </nav>

    <div v-if="status?.configError" class="banner error">Config not applied: {{ status.configError }}</div>
    <div v-if="banner" class="banner" @click="banner = ''">{{ banner }}</div>
    <div v-if="loadError" class="banner error">{{ loadError }}</div>
    <div v-if="saveError" class="banner error">{{ saveError }}</div>
    <div v-if="waiting" class="banner">Saved; applying…</div>
    <div v-if="result" class="banner" :class="{ error: result.error || result.items?.some((i) => i.error) }" @click="result = null">
      <div>Applied: {{ result.summary || "no change" }}<template v-if="result.discarded"> (discarded)</template></div>
      <div v-if="result.error">{{ result.error }}</div>
      <div v-for="it in result.items ?? []" :key="it.kind + it.name">{{ it.kind }} {{ it.name }} {{ it.action }}: {{ it.error }}</div>
      <div v-for="c in result.cut ?? []" :key="c.upstream">Cut {{ c.upstream }} ({{ c.reason }})</div>
    </div>
    <p v-for="e in errors.filter((x) => x.path === '')" :key="e.message" class="banner error">{{ e.message }}</p>

    <main v-if="root">
      <SchemaForm
        v-if="page === 'Main'"
        :root="root"
        :schema="mainSchema"
        :cfg="cfg"
        :path="[]"
        :errors="errors"
        :upstream-names="names"
        :omit="['version', 'upstreams', 'rules', 'listeners', 'chrome']"
      />
      <UpstreamsPage v-else-if="page === 'Upstreams'" :root="root" :cfg="cfg" :errors="errors" :renames="renames" :file-names="fileNames" />
      <ListPage v-else-if="page === 'Rules'" :root="root" :cfg="cfg" :errors="errors" field="rules" item="Rule" />
      <ListPage v-else-if="page === 'Listeners'" :root="root" :cfg="cfg" :errors="errors" field="listeners" item="Listener" />
      <SchemaForm
        v-else-if="page === 'Chrome'"
        :root="root"
        :schema="def(root, 'Chrome')"
        :cfg="cfg"
        :path="['chrome']"
        :errors="errors"
        :upstream-names="names"
      />
      <LogPage v-else :level="cfg.logLevel ?? ''" @level="onLevel" />
    </main>

    <div v-if="confirm" class="dialog">
      <div class="panel">
        <h2>Save changes</h2>
        <p v-if="confirm.stopped">The proxy is not running; the file is saved and applies on Start.</p>
        <p v-else>{{ confirm.summary || "No change to the running proxy." }}</p>
        <template v-if="confirm.cost.length">
          <p>These sessions will be cut:</p>
          <ul>
            <li v-for="c in confirm.cost" :key="c.upstream">{{ c.upstream }} ({{ c.state }}, {{ c.reason }})</li>
          </ul>
        </template>
        <div class="row">
          <button type="button" @click="confirm = null">Cancel</button>
          <button type="button" class="primary" @click="save(confirm.cost.map((c) => c.upstream))">Save</button>
        </div>
      </div>
    </div>
  </div>
</template>
