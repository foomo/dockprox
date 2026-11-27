// useWake reports, after the Mac wakes from sleep, that connection states
// may be stale: until they change, or for at most 10 s. No connection is
// redialed, since that would ask for approvals.
import { Events } from "@wailsio/runtime";
import { type Ref, onMounted, onUnmounted, ref, watch } from "vue";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";

export function useWake(status: Ref<StatusView | null>): Ref<boolean> {
  const checking = ref(false);
  let timer: ReturnType<typeof setTimeout> | undefined;

  watch(
    () => status.value?.upstreams.map((u) => `${u.name}:${u.state}`).join(","),
    () => {
      checking.value = false;
    },
  );

  let off: (() => void) | undefined;

  onMounted(() => {
    off = Events.On("system:wake", () => {
      checking.value = true;
      clearTimeout(timer);
      timer = setTimeout(() => {
        checking.value = false;
      }, 10_000);
    });
  });

  onUnmounted(() => {
    off?.();
    clearTimeout(timer);
  });

  return checking;
}
