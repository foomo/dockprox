import { describe, expect, test } from "bun:test";
import { activeHoldMs, counts, formatBytes, formatRate, formatSince, historyLen, hold, holdStepMs, isActive, lastActive, level, push, rate, sum, tier } from "./traffic";
import { graph } from "./topology";

const c = (i: number, o: number, since = 1) => ({ in: i, out: o, open: 0, conns: 0, since });

describe("rate", () => {
  test("bytes per second between samples", () => {
    expect(rate(c(100, 50), c(1100, 250), 2)).toEqual({ in: 500, out: 100 });
  });

  test("no previous sample is no rate", () => {
    expect(rate(undefined, c(10, 10), 1)).toEqual({ in: 0, out: 0 });
  });

  test("a restarted counter counts from zero", () => {
    expect(rate(c(5000, 5000, 1), c(300, 100, 2), 1)).toEqual({ in: 300, out: 100 });
    expect(rate(c(5000, 5000), c(300, 6000), 1)).toEqual({ in: 300, out: 6000 });
  });
});

test("sum keeps the earliest since", () => {
  expect(sum([c(1, 2, 30), undefined, c(3, 4, 10)])).toEqual({ in: 4, out: 6, open: 0, conns: 0, since: 10 });
});

describe("tier", () => {
  test("rates map to tiers", () => {
    expect([0, 63, 64, 20e3, 300e3, 5e6].map((b) => tier(b))).toEqual([0, 0, 1, 2, 3, 4]);
  });

  test("steps down only well below an edge", () => {
    expect(tier(15e3, 2)).toBe(2);
    expect(tier(11e3, 2)).toBe(1);
    expect(tier(15e3, 1)).toBe(1);
  });
});

test("level is log scaled and capped", () => {
  expect(level(0)).toBe(0);
  expect(level(100)).toBe(0);
  expect(level(10 ** 5)).toBeCloseTo(0.5, 5);
  expect(level(1e12)).toBe(1);
});

test("formatting", () => {
  expect([0, 999, 1000, 1234, 56_789, 1.5e6, 2.5e9].map(formatBytes)).toEqual(["0 B", "999 B", "1.0 KB", "1.2 KB", "57 KB", "1.5 MB", "2.5 GB"]);
  expect(formatRate(2048)).toBe("2.0 KB/s");
  const now = 10_000_000_000;
  expect(formatSince(now - 40_000, now)).toBe("40 s");
  expect(formatSince(now - 8_040_000, now)).toBe("2 h 14 m");
  expect(formatSince(now - 3 * 86_400_000, now)).toBe("3 d");
  expect(formatSince(0, now)).toBe("");
});

test("push keeps the last points", () => {
  let h: { t: number; in: number; out: number }[] = [];
  for (let i = 0; i < historyLen + 5; i++) h = push(h, { t: i, in: i, out: 0 });
  expect(h).toHaveLength(historyLen);
  expect(h[0]?.t).toBe(5);
});

describe("counts", () => {
  const s = {
    state: "running",
    listenAddr: "127.0.0.1:8888",
    upstreams: [
      { name: "vpn", type: "openconnect", state: "connected" },
      { name: "bastion", type: "ssh", state: "connected" },
    ],
    forwards: [],
    proxies: [],
    tunnels: [{ listen: "127.0.0.1:5432", upstream: "bastion", target: "db:5432", state: "listening" }],
    fromFile: false,
  };
  const g = graph(
    [
      { upstream: "bastion", type: "ssh", patterns: ["a", "b"] },
      { upstream: "vpn", type: "openconnect", patterns: ["v"] },
    ],
    s as never,
    { bastion: "vpn" },
  );
  const v = {
    at: 0,
    hops: { bastion: c(5000, 5000), vpn: c(9000, 9000) },
    rules: { a: c(100, 10), b: c(200, 20), v: c(400, 40), "*": c(1, 1) },
    ports: { "127.0.0.1:5432": c(1000, 100) },
  };
  const m = counts(v as never, g);

  test("a route sums its rules", () => {
    expect(m.get("route:bastion")).toMatchObject({ in: 300, out: 30 });
  });

  test("a hop reports its own counter", () => {
    expect(m.get("up:bastion")).toMatchObject({ in: 5000 });
    expect(m.get("up:vpn")).toMatchObject({ in: 9000 });
  });

  test("an edge sums the flows that cross it", () => {
    expect(m.get("route:bastion>up:vpn")).toMatchObject({ in: 300 });
    expect(m.get("up:vpn>up:bastion")).toMatchObject({ in: 1300 }, "the route and the port both cross it");
    expect(m.get("tools>dockprox")).toMatchObject({ in: 1701 });
    expect(m.get("dockprox")).toMatchObject({ in: 1701 });
    expect(m.get("internet")).toMatchObject({ in: 1 });
  });
});

describe("hold", () => {
  test("rises at once, falls a step per holdStepMs", () => {
    let h = hold(3, undefined, 0);
    expect(h.t).toBe(3);
    h = hold(0, h, 1000);
    expect(h.t).toBe(3);
    h = hold(0, h, holdStepMs);
    expect(h.t).toBe(2);
    h = hold(0, h, holdStepMs + 1000);
    expect(h.t).toBe(2);
    h = hold(4, h, holdStepMs + 1500);
    expect(h).toEqual({ t: 4, at: holdStepMs + 1500 });
  });
});

describe("active", () => {
  test("a trickle does not start it", () => {
    expect(lastActive(100, undefined, 0)).toBeUndefined();
  });

  test("it outlasts a pause", () => {
    const last = lastActive(5000, undefined, 1000);
    expect(isActive(last, 1000 + activeHoldMs - 1)).toBe(true);
    expect(isActive(lastActive(0, last, 5000), 1000 + activeHoldMs)).toBe(false);
  });
});
