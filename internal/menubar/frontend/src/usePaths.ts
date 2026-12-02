// usePaths loads the routes by path for Overview and the map, and reloads
// them when the proxy starts, applies a config, or the file changes while
// stopped. null until loaded; none means everything goes direct.
import { Events } from "@wailsio/runtime";
import { type Ref, onMounted, onUnmounted, ref, watch } from "vue";
import { CheckService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { PathView, StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";

export function usePaths(status: () => StatusView | null): Ref<PathView[] | null> {
  const paths = ref<PathView[] | null>(null);
  const load = async () => {
    paths.value = (await CheckService.Paths()) ?? [];
  };

  let off: (() => void) | undefined;
  watch(() => [status()?.state, status()?.appliedAt], () => void load());
  onMounted(() => {
    void load();
    off = Events.On("config:changed", () => void load());
  });
  onUnmounted(() => off?.());

  return paths;
}
