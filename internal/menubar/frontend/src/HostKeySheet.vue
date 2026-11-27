<script setup lang="ts">
// HostKeySheet reviews an ssh host key. An unknown key can be trusted,
// which pins it in the config file; a changed key never can from here.
import { computed } from "vue";
import type { HostKeyView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";

const props = defineProps<{ upstream: string; via?: string; hostKey: HostKeyView; changed: boolean; busy: boolean }>();
const emit = defineEmits<{ trust: []; cancel: []; openConfig: [] }>();

// groups splits a fingerprint so it reads in chunks.
const groups = (fp: string) => fp.replace(/^SHA256:/, "").match(/.{1,4}/g) ?? [];
const where = computed(() => (props.via ? `${props.upstream}, reached through ${props.via}` : props.upstream));
const hostPort = computed(() => (props.hostKey.port && props.hostKey.port !== 22 ? `${props.hostKey.host}:${props.hostKey.port}` : props.hostKey.host));
</script>

<template>
  <div class="dialog" @keydown.esc="emit('cancel')">
    <div class="panel sheet" role="dialog" aria-modal="true" aria-labelledby="hk-title">
      <template v-if="!changed">
        <h2 id="hk-title">Trust {{ upstream }}'s host key?</h2>
        <p>{{ where }} ({{ hostPort }}) presented this {{ hostKey.keyType }} key:</p>
        <p class="fingerprint" :aria-label="`SHA256 fingerprint ${groups(hostKey.fingerprint).join(' ')}`">{{ hostKey.fingerprint }}</p>
        <p class="muted">
          Compare it with the fingerprint your server admin gave you, or run
          <code>ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub</code> on the server.
          Trusting pins it as <code>hostKey</code> on {{ upstream }} in the config file.
        </p>
        <div class="row end">
          <button type="button" :disabled="busy" @click="emit('cancel')">Cancel</button>
          <button type="button" class="primary" :disabled="busy" @click="emit('trust')">Trust and connect</button>
        </div>
      </template>
      <template v-else>
        <h2 id="hk-title">{{ upstream }}'s host key changed</h2>
        <p>{{ where }} ({{ hostPort }}) presented:</p>
        <p class="fingerprint">{{ hostKey.fingerprint }}</p>
        <p>Expected <template v-if="hostKey.source === 'hostKey'">(pinned in the config file)</template><template v-else-if="hostKey.source">({{ hostKey.source }})</template>:</p>
        <p v-for="w in hostKey.want ?? []" :key="w" class="fingerprint">{{ w }}</p>
        <p class="muted">
          This can mean the server was reinstalled, or that someone is intercepting the connection.
          Check with your server admin before you change the expected key.
        </p>
        <div class="row end">
          <button type="button" @click="emit('cancel')">Cancel</button>
          <button type="button" class="primary" @click="emit('openConfig')">Open config file</button>
        </div>
      </template>
    </div>
  </div>
</template>
