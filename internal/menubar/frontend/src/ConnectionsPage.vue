<script setup lang="ts">
// ConnectionsPage edits the upstreams, each with its live state and
// actions on top. While stopped the state reads "—".
import { type Ref, computed, inject, ref } from "vue";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import ConnRowView from "./ConnRow.vue";
import FailureSheet from "./FailureSheet.vue";
import HostKeySheet from "./HostKeySheet.vue";
import UpstreamsPage from "./UpstreamsPage.vue";
import { typeLabels } from "./check";
import { type ConnRow, forwardRow, upstreamRow } from "./connections";
import type { Config, FieldError } from "./draft";
import type { Schema } from "./schema";
import { useConnActions } from "./useConnActions";
import { useProbe } from "./useProbe";

const props = defineProps<{
  root: Schema;
  cfg: Config;
  errors: FieldError[];
  renames: Record<string, string>;
  fileNames: string[];
  status: StatusView;
}>();

const checking = inject<Ref<boolean>>("checking", ref(false));
const answering = useProbe(() => props.status);
const { pending, sheet, failure, act, details, fix, trust, openConfig } = useConnActions();
const empty = computed(() => Object.keys(props.cfg.upstreams ?? {}).length === 0);

// row is the live row of the draft's upstream name. A name the running
// config does not have yet is not saved or not applied.
function row(name: string): ConnRow {
  const s = props.status;
  const u = props.cfg.upstreams?.[name] ?? {};
  const live = s.upstreams.find((x) => x.name === name);
  const fwd = s.forwards.find((x) => x.name === name);

  if (live) return upstreamRow(live, s.autoconnect, !!s.fromFile, checking.value);
  if (fwd) return forwardRow(fwd, answering.value[name], !!s.fromFile);

  const target = u.addr || u.url || u.host || u.server || "";
  const description = [typeLabels[u.type] ?? u.type, target].filter(Boolean).join(" · ");
  // Types that get a live row once applied: ssh and openconnect in
  // status.upstreams (Go isConnType), forward in status.forwards.
  const hasLiveRow = ["ssh", "openconnect", "forward"].includes(u.type);
  return { name, description, state: hasLiveRow && !s.fromFile ? "Not applied yet" : "", alert: false, ok: false };
}
</script>

<template>
  <section v-if="empty" class="group padded empty-state">
    <div class="row-title">No connections yet</div>
    <p class="row-detail">A connection is a jumphost, VPN or proxy that routes can send hosts through.</p>
  </section>
  <p v-else-if="status.fromFile" class="muted">Shown from the config file. Live state appears when Dockprox runs.</p>

  <UpstreamsPage :root="root" :cfg="cfg" :errors="errors" :renames="renames" :file-names="fileNames" collapsible>
    <template #head="{ upstream: name }">
      <div class="live">
        <ConnRowView
          :row="row(name)"
          :pending="pending[name]"
          @act="act(name, row(name).action!.kind, row(name).hostKey, row(name).changedKey)"
          @details="details(row(name))"
        />
      </div>
    </template>
  </UpstreamsPage>

  <HostKeySheet
    v-if="sheet"
    :upstream="sheet.upstream"
    :via="cfg.upstreams?.[sheet.upstream]?.via"
    :host-key="sheet.hostKey"
    :changed="sheet.changed"
    :busy="sheet.busy"
    @trust="trust"
    @cancel="sheet = null"
    @open-config="openConfig"
  />
  <FailureSheet
    v-if="failure"
    :view="failure.view"
    :busy="failure.busy"
    :copied="failure.copied"
    @fix="fix"
    @close="failure = null"
  />
</template>
