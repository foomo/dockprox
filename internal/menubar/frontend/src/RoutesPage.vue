<script setup lang="ts">
// RoutesPage edits the rules grouped by path: which hosts go through each
// connection. The Order view edits them as the ordered list they are,
// where the first match wins.
import { computed, reactive, ref } from "vue";
import ListPage from "./ListPage.vue";
import { typeLabels } from "./check";
import { type Config, type FieldError, errorsAt } from "./draft";
import { type Rule, groupRoutes, shadows, visibleItems } from "./routes";
import type { Schema } from "./schema";
import type { Section } from "./status";

const props = defineProps<{ root: Schema; cfg: Config; errors: FieldError[] }>();
const emit = defineEmits<{ navigate: [section: Section, anchor?: string] }>();

const order = ref(false);
const filters = reactive<Record<string, string>>({});
const all = reactive<Record<string, boolean>>({});
const adding = reactive({ upstream: "", match: "" });

const rules = computed<Rule[]>(() => props.cfg.rules ?? []);
const names = computed(() => Object.keys(props.cfg.upstreams ?? {}));
const types = computed(() =>
  Object.fromEntries(Object.entries(props.cfg.upstreams ?? {}).map(([n, u]) => [n, (u as { type?: string }).type ?? ""])),
);
const groups = computed(() => groupRoutes(rules.value, types.value));
const shadowed = computed(() => shadows(rules.value));

function setRules(next: Rule[]): void {
  if (next.length === 0) {
    delete props.cfg.rules;
  } else {
    props.cfg.rules = next;
  }
}

function setMatch(i: number, v: string): void {
  rules.value[i].match = v;
}

function removeRule(i: number): void {
  setRules(rules.value.filter((_, j) => j !== i));
}

function addHost(upstream: string): void {
  setRules([...rules.value, { match: "", upstream }]);
}

function setPath(from: string, to: string): void {
  setRules(rules.value.map((r) => (r.upstream === from ? { ...r, upstream: to } : r)));
}

function addRoute(): void {
  if (!adding.upstream || !adding.match.trim()) return;
  setRules([...rules.value, { match: adding.match.trim(), upstream: adding.upstream }]);
  adding.match = "";
}

function shown(upstream: string, items: Parameters<typeof visibleItems>[0]) {
  return visibleItems(items, filters[upstream] ?? "", all[upstream] ? Number.POSITIVE_INFINITY : 10);
}
</script>

<template>
  <section v-if="rules.length === 0" class="group padded empty-state">
    <div class="row-title">No routes yet</div>
    <p class="row-detail">Everything goes direct. A route sends chosen hosts through a connection; all other hosts stay direct.</p>
    <button type="button" class="link" @click="emit('navigate', 'settings', 'config-file')">I already have a config file</button>
  </section>

  <div v-if="rules.length >= 2" class="row">
    <span class="spacer" />
    <div class="tabs" role="tablist" aria-label="View">
      <button type="button" role="tab" :aria-selected="!order" @click="order = false">By path</button>
      <button type="button" role="tab" :aria-selected="order" @click="order = true">Order</button>
    </div>
  </div>

  <template v-if="order">
    <p class="muted">The first rule that matches a host wins. Move a rule up to let it apply before the ones below.</p>
    <ListPage :root="root" :cfg="cfg" :errors="errors" field="rules" item="Rule">
      <template #head="{ index }">
        <p v-if="shadowed.has(index)" class="badge">
          <span class="alert" role="img" aria-label="Never applies">⚠︎</span>
          Never applies: <code>{{ rules[shadowed.get(index)!].match }}</code> (rule {{ shadowed.get(index)! + 1 }}) matches first
        </p>
      </template>
    </ListPage>
  </template>

  <template v-else>
    <section v-for="g in groups" :key="g.upstream" class="group route">
      <div class="group-row">
        <div class="grow">
          <div class="row-title">via {{ g.upstream || "—" }}</div>
          <div class="row-detail">
            <template v-if="g.missing"><span class="alert" role="img" aria-label="Error">⚠︎</span> Uses <code>{{ g.upstream }}</code>, which doesn't exist.</template>
            <template v-else>{{ typeLabels[g.type] ?? g.type }} · {{ g.items.length === 1 ? "1 host" : `${g.items.length} hosts` }}</template>
          </div>
        </div>
        <label class="inline">Path
          <select :value="g.upstream" @change="setPath(g.upstream, ($event.target as HTMLSelectElement).value)">
            <option v-for="n in names" :key="n" :value="n">{{ n }}</option>
            <option v-if="g.missing" :value="g.upstream">{{ g.upstream }} (missing)</option>
          </select>
        </label>
      </div>

      <div v-if="g.items.length > 10" class="group-row">
        <input v-model="filters[g.upstream]" class="host-field" type="search" placeholder="Search hosts" :aria-label="`Search hosts via ${g.upstream}`">
      </div>

      <div v-for="it in shown(g.upstream, g.items).shown" :key="it.index" class="group-row host">
        <div class="grow">
          <input
            type="text"
            class="host-field"
            :value="it.match"
            placeholder="*.example.com"
            :aria-label="`Host ${it.index + 1}`"
            spellcheck="false"
            @input="setMatch(it.index, ($event.target as HTMLInputElement).value)"
          >
          <p v-if="it.shadowedBy" class="badge">
            <span class="alert" role="img" aria-label="Never applies">⚠︎</span>
            Never applies: <code>{{ it.shadowedBy.match }}</code> matches first.
            <button type="button" class="link" @click="order = true">Show in Order view</button>
          </p>
          <p v-for="msg in errorsAt(errors, ['rules', it.index])" :key="msg" class="error">{{ msg }}</p>
          <p v-for="msg in errorsAt(errors, ['rules', it.index, 'match'])" :key="msg" class="error">{{ msg }}</p>
        </div>
        <button type="button" title="Remove host" :aria-label="`Remove ${it.match}`" @click="removeRule(it.index)">−</button>
      </div>

      <div class="group-row">
        <button v-if="shown(g.upstream, g.items).more" type="button" class="link" @click="all[g.upstream] = true">
          and {{ shown(g.upstream, g.items).more }} more · Show all
        </button>
        <span class="spacer" />
        <button type="button" @click="addHost(g.upstream)">Add host</button>
      </div>
    </section>

    <h2>Add a route</h2>
    <section class="group">
      <div v-if="!names.length" class="group-row">
        <span class="grow muted">A route needs a connection to send hosts through.</span>
        <button type="button" class="primary" @click="emit('navigate', 'connections')">Add a connection</button>
      </div>
      <div v-else class="group-row">
        <input v-model="adding.match" class="host-field" type="text" placeholder="*.example.com" aria-label="Host" spellcheck="false" @keydown.enter="addRoute">
        <select v-model="adding.upstream" aria-label="Path">
          <option value="" disabled>through…</option>
          <option v-for="n in names" :key="n" :value="n">{{ n }}</option>
        </select>
        <button type="button" class="primary" :disabled="!adding.upstream || !adding.match.trim()" @click="addRoute">Add</button>
      </div>
      <div class="group-row muted">*.example.com matches every subdomain; example.com matches only itself. Save to apply.</div>
    </section>
  </template>
</template>
