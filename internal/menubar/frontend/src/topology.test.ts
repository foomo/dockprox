import { describe, expect, test } from "bun:test";
import { chain, graph, loopback, related, routeNode } from "./topology";

const s = {
  state: "running",
  listenAddr: "127.0.0.1:8888",
  upstreams: [
    { name: "vpn", type: "openconnect", state: "connected" },
    { name: "bastion", type: "ssh", state: "disconnected", failure: { kind: "timeout", detail: "" } },
  ],
  forwards: [{ name: "staging", addr: "10.0.0.1:443" }],
  proxies: [{ name: "corp", type: "http" }],
  tunnels: [{ listen: "127.0.0.1:5432", upstream: "bastion", target: "db:5432", state: "" }],
  fromFile: false,
};

describe("chain", () => {
  test("outermost via first", () => {
    expect(chain(s as never, { bastion: "vpn" }, "bastion")).toEqual([
      { name: "vpn", type: "openconnect", state: "up" },
      { name: "bastion", type: "ssh", state: "failed" },
    ]);
  });

  test("a cycle ends the chain", () => {
    expect(chain(s as never, { vpn: "bastion", bastion: "vpn" }, "vpn").map((h) => h.name)).toEqual(["bastion", "vpn"]);
  });

  test("proxies and forwards have no state", () => {
    expect(chain(s as never, {}, "corp")).toEqual([{ name: "corp", type: "http", state: "stateless" }]);
    expect(chain(s as never, {}, "staging")[0]?.type).toBe("forward");
  });
});

describe("graph", () => {
  const paths = [
    { upstream: "bastion", type: "ssh", patterns: ["a", "b", "c"] },
    { upstream: "vpn", type: "openconnect", patterns: ["v"] },
    { upstream: "lan", type: "direct", patterns: ["x"] },
    { upstream: "staging", type: "forward", patterns: ["s"] },
  ];
  const g = graph(paths, s as never, { bastion: "vpn" });
  const col = (id: string) => g.nodes.find((n) => n.id === id)?.col;

  test("a shared hop is one node, placed by its via depth", () => {
    expect(g.nodes.filter((n) => n.id === "up:vpn")).toHaveLength(1);
    expect([col("route:bastion"), col("up:vpn"), col("up:bastion"), col("internet")]).toEqual([2, 3, 4, 5]);
  });

  test("edges take the state of the hop they lead into", () => {
    const e = (id: string) => g.edges.find((x) => x.id === id)?.state;
    expect(e("route:bastion>up:vpn")).toBe("up");
    expect(e("up:vpn>up:bastion")).toBe("failed");
    expect(e("up:bastion>net:bastion")).toBe("failed");
    expect(e("route:lan>internet")).toBe("direct");
    expect(e("route:*>internet")).toBe("direct");
  });

  test("only direct traffic ends in the internet", () => {
    const into = (id: string) => g.edges.filter((x) => x.to === id).map((x) => x.from);
    expect(into("internet").sort()).toEqual(["route:*", "route:lan"]);
    expect(into("net:vpn")).toEqual(["up:vpn"]);
    expect(into("target:10.0.0.1:443")).toEqual(["up:staging"]);
    expect(g.nodes.find((n) => n.id === "net:bastion")).toMatchObject({ kind: "network", hosts: ["a", "b", "c"], sub: "3 hosts", col: 5 });
  });

  test("a local port ends at its target", () => {
    expect(g.edges.some((x) => x.id === "up:bastion>target:db:5432")).toBe(true);
    expect(g.nodes.find((n) => n.id === "route:bastion")).toMatchObject({ label: "a", sub: "+2 more" });
  });

  test("related follows paths both ways", () => {
    const r = related(g, "up:bastion");
    expect(r.has("route:bastion")).toBe(true);
    expect(r.has("dockprox")).toBe(true);
    expect(r.has("net:bastion")).toBe(true);
    expect(r.has("internet")).toBe(false);
    expect(r.has("route:lan")).toBe(false);
  });

  test("a route's paths are its own", () => {
    const r = related(g, "route:vpn");
    expect(r.has("up:vpn")).toBe(true);
    expect(r.has("net:vpn")).toBe(true);
    expect(r.has("up:bastion")).toBe(false);
    expect(r.has("route:bastion")).toBe(false);
  });

  test("edges carry the flows that cross them", () => {
    const flows = (id: string) => g.edges.find((x) => x.id === id)?.flows.sort();
    expect(flows("up:vpn>up:bastion")).toEqual(["port:127.0.0.1:5432", "route:bastion"]);
    expect(flows("tools>dockprox")).toContain("route:*");
  });
});

test("routeNode", () => {
  expect(routeNode({ rule: { upstream: "vpn" } })).toBe("route:vpn");
  expect(routeNode({ rule: null })).toBe("route:*");
});

test("loopback", () => {
  for (const a of ["localhost:5432", "127.0.0.1:80", "[::1]:22", "LOCALHOST:1"]) expect(loopback(a)).toBe(true);
  for (const a of ["db:5432", "10.0.0.1:443", "[fe80::1]:22", "localhost.example.com:80"]) expect(loopback(a)).toBe(false);
});
