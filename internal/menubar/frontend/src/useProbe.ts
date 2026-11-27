// useProbe probes the fixed targets while running: on start, after an
// apply, and whenever the window becomes visible.
import { onMounted, onUnmounted, ref, watch } from "vue";
import { ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";

export function useProbe(status: () => StatusView) {
  const answering = ref<Record<string, boolean>>({});

  async function probe(): Promise<void> {
    const s = status();
    if (s.state !== "running" || !s.forwards.length) return;
    answering.value = (await ControlService.ProbeForwards()) ?? {};
  }

  function onVisible(): void {
    if (document.visibilityState === "visible") void probe();
  }

  watch(() => [status().state, status().appliedAt], () => void probe());
  onMounted(() => {
    void probe();
    document.addEventListener("visibilitychange", onVisible);
  });
  onUnmounted(() => document.removeEventListener("visibilitychange", onVisible));

  return answering;
}
