// stabilizer hides a short "starting" state: Start goes stopped → starting
// → running within a moment, and showing every step makes the window
// flicker. A "starting" that lasts longer than delay shows; any other
// state shows at once.
type Timers = { set: (fn: () => void, ms: number) => unknown; clear: (t: unknown) => void };

export function stabilizer<T extends { state: string }>(
  show: (v: T) => void,
  delay = 500,
  timers: Timers = { set: (fn, ms) => setTimeout(fn, ms), clear: (t) => clearTimeout(t as number) },
): (v: T) => void {
  let shown: T | null = null;
  let pending: T | null = null;
  let timer: unknown;

  const apply = (v: T) => {
    shown = v;
    show(v);
  };

  return (v: T) => {
    if (v.state === "starting" && shown && shown.state !== "starting") {
      // Keep the first timer: later "starting" events only update the value.
      if (pending === null) {
        timer = timers.set(() => {
          if (pending) apply(pending);
          pending = null;
        }, delay);
      }
      pending = v;
      return;
    }

    if (pending !== null) {
      timers.clear(timer);
      pending = null;
    }
    apply(v);
  };
}
