<script setup lang="ts">
// LocalPortsPage edits the listeners, each with its live state and the
// start and stop actions on top.
import { computed } from "vue";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import ConnRowView from "./ConnRow.vue";
import FailureSheet from "./FailureSheet.vue";
import ListPage from "./ListPage.vue";
import { type ConnRow, tunnelRow } from "./connections";
import type { Config, FieldError } from "./draft";
import type { Schema } from "./schema";
import { useConnActions } from "./useConnActions";

const props = defineProps<{ root: Schema; cfg: Config; errors: FieldError[]; status: StatusView }>();

const { pending, failure, act, details, fix } = useConnActions("start");
const empty = computed(() => (props.cfg.listeners ?? []).length === 0);

// row is the live row of a draft listener, keyed by its listen address.
function row(l: { listen?: string; upstream?: string; target?: string }): ConnRow {
  const s = props.status;
  const live = s.tunnels.find((t) => t.listen === l.listen);
  if (live) return tunnelRow(live, s.upstreams, !!s.fromFile);

  const r = tunnelRow({ listen: l.listen || "New local port", upstream: l.upstream, target: l.target, state: "" }, s.upstreams, true);
  return { ...r, state: s.fromFile ? "—" : "Not applied yet" };
}
</script>

<template>
  <section v-if="empty" class="group padded empty-state">
    <div class="row-title">No local ports</div>
    <p class="row-detail">
      A local port is a SOCKS5 or TCP listener for tools that cannot use an HTTP proxy, such as a database client through a
      jumphost.
    </p>
  </section>
  <p v-else-if="status.fromFile" class="muted">Shown from the config file. Live state appears when Dockprox runs.</p>

  <ListPage :root="root" :cfg="cfg" :errors="errors" field="listeners" item="Listener" collapsible unordered add-label="Add local port">
    <template #head="{ item }">
      <div class="live">
        <ConnRowView :row="row(item)" :pending="pending[item.listen]" @act="act(item.listen, row(item).action!.kind)" @details="details(row(item))" />
      </div>
    </template>
  </ListPage>

  <FailureSheet
    v-if="failure"
    :view="failure.view"
    :busy="failure.busy"
    :copied="failure.copied"
    @fix="fix"
    @close="failure = null"
  />
</template>
