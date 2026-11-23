import { describe, expect, test } from "bun:test";
import { pathString, renameUpstream, setPath } from "./draft";

function sample() {
  return {
    upstreams: { vpn: { type: "openconnect" }, bastion: { type: "ssh", via: "vpn" }, other: { type: "direct" } },
    rules: [{ match: "*.a", upstream: "vpn" }, { match: "b", upstream: "other" }],
    listeners: [{ listen: ":1080", upstream: "vpn" }],
  } as Record<string, any>;
}

describe("renameUpstream", () => {
  test("rewrites rule, listener and via references and records the rename", () => {
    const cfg = sample();
    const renames: Record<string, string> = {};

    expect(renameUpstream(cfg, renames, ["vpn", "bastion", "other"], "vpn", "corp")).toBe("");
    expect(Object.keys(cfg.upstreams)).toEqual(["corp", "bastion", "other"]);
    expect(cfg.rules[0].upstream).toBe("corp");
    expect(cfg.rules[1].upstream).toBe("other");
    expect(cfg.listeners[0].upstream).toBe("corp");
    expect(cfg.upstreams.bastion.via).toBe("corp");
    expect(renames).toEqual({ vpn: "corp" });
  });

  test("collapses chains and drops a rename back to the original", () => {
    const cfg = sample();
    const renames: Record<string, string> = {};
    const file = ["vpn", "bastion", "other"];

    renameUpstream(cfg, renames, file, "vpn", "b");
    renameUpstream(cfg, renames, file, "b", "c");
    expect(renames).toEqual({ vpn: "c" });

    renameUpstream(cfg, renames, file, "c", "vpn");
    expect(renames).toEqual({});
    expect(cfg.rules[0].upstream).toBe("vpn");
  });

  test("rejects a name in use and records nothing for a new upstream", () => {
    const cfg = sample();
    const renames: Record<string, string> = {};

    expect(renameUpstream(cfg, renames, ["vpn"], "vpn", "other")).toContain("already in use");
    expect(renameUpstream(cfg, renames, ["vpn"], "other", "fresh")).toBe("");
    expect(renames).toEqual({});
  });
});

describe("setPath", () => {
  test("an empty value removes the key and the objects it leaves empty", () => {
    const cfg: Record<string, any> = { upstreams: { u: { type: "socks5" } } };

    setPath(cfg, ["upstreams", "u", "auth", "username"], "me");
    expect(cfg.upstreams.u.auth).toEqual({ username: "me" });

    setPath(cfg, ["upstreams", "u", "auth", "username"], "");
    expect(cfg.upstreams.u).toEqual({ type: "socks5" });
  });

  test("clearing an untouched field creates nothing", () => {
    const cfg: Record<string, any> = {};

    setPath(cfg, ["chrome", "app"], "");
    expect(cfg).toEqual({});
  });

  test("list items stay when emptied", () => {
    const cfg: Record<string, any> = { rules: [{ match: "a" }] };

    setPath(cfg, ["rules", 0, "match"], "");
    expect(cfg.rules).toEqual([{}]);
  });
});

test("pathString matches the Go paths", () => {
  expect(pathString(["listen"])).toBe("listen");
  expect(pathString(["upstreams", "vpn", "server"])).toBe("upstreams.vpn.server");
  expect(pathString(["rules", 2, "upstream"])).toBe("rules[2].upstream");
});
