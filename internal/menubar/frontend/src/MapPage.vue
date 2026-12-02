<script setup lang="ts">
// MapPage is the map of where traffic goes, filling the window, with Check
// a host floating over it: the route a checked host takes is traced.
// Check a host appears with the first route.
import { ref } from "vue";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import CheckHost from "./CheckHost.vue";
import ConnectTools from "./ConnectTools.vue";
import TrafficMap from "./TrafficMap.vue";
import type { Section } from "./status";
import { routeNode } from "./topology";
import { usePaths } from "./usePaths";

const props = defineProps<{ status: StatusView | null }>();
const emit = defineEmits<{ navigate: [section: Section, anchor?: string] }>();

const paths = usePaths(() => props.status);
// checked is the route node of the host being checked.
const checked = ref<string | null>(null);
const tools = ref(false);
</script>

<template>
  <TrafficMap v-if="status && paths" :status="status" :paths="paths" :highlight="checked" @navigate="emit('navigate', $event)">
    <CheckHost
      v-if="paths.length"
      :status="status"
      @navigate="(s, a) => emit('navigate', s, a)"
      @tools="tools = true"
      @route="checked = $event ? routeNode($event) : null"
    />
  </TrafficMap>

  <ConnectTools v-if="tools" :listen="status?.listenAddr ?? ''" @close="tools = false" />
</template>
