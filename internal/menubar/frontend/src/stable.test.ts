import { describe, expect, test } from "bun:test";
import { stabilizer } from "./stable";

function setup() {
  const shown: string[] = [];
  let due: (() => void) | null = null;
  const push = stabilizer<{ state: string; n?: number }>((v) => shown.push(v.state + (v.n ?? "")), 500, {
    set: (fn) => {
      due = fn;
      return 1;
    },
    clear: () => {
      due = null;
    },
  });
  return { shown, push, fire: () => due?.() };
}

describe("stabilizer", () => {
  test("a quick start skips starting", () => {
    const s = setup();
    s.push({ state: "stopped" });
    s.push({ state: "starting" });
    s.push({ state: "starting" });
    s.push({ state: "running" });
    s.fire();
    expect(s.shown).toEqual(["stopped", "running"]);
  });

  test("a slow start shows the latest starting once", () => {
    const s = setup();
    s.push({ state: "stopped" });
    s.push({ state: "starting", n: 1 });
    s.push({ state: "starting", n: 2 });
    s.fire();
    s.push({ state: "running" });
    expect(s.shown).toEqual(["stopped", "starting2", "running"]);
  });

  test("the first status shows at once, even starting", () => {
    const s = setup();
    s.push({ state: "starting" });
    expect(s.shown).toEqual(["starting"]);
  });
});
