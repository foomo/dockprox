import { describe, expect, test } from "bun:test";
import { covers, groupRoutes, shadows, visibleItems } from "./routes";

describe("covers", () => {
  test.each<[string, string, boolean]>([
    ["*.example.com", "api.example.com", true],
    ["*.example.com", "a.b.example.com", true],
    ["*.example.com", "*.corp.example.com", true],
    ["*.example.com", "example.com", false],
    ["*.example.com", "*.example.com", true],
    ["*.EXAMPLE.com", "Api.example.COM", true],
    ["api.example.com", "api.example.com", true],
    ["api.example.com", "*.example.com", false],
    ["*.corp.example.com", "*.example.com", false],
    ["*.ample.com", "api.example.com", false],
    ["", "x", false],
  ])("%s covers %s: %p", (a, b, want) => {
    expect(covers(a, b)).toBe(want);
  });
});

describe("shadows", () => {
  test("first covering rule wins", () => {
    const rules = [
      { match: "*.example.com", upstream: "proxy" },
      { match: "ghcr.io", upstream: "bastion" },
      { match: "*.corp.example.com", upstream: "vpn" },
      { match: "git.corp.example.com", upstream: "vpn" },
      { match: "ghcr.io", upstream: "vpn" },
    ];
    expect([...shadows(rules)]).toEqual([
      [2, 0],
      [3, 0],
      [4, 1],
    ]);
  });
});

describe("groupRoutes", () => {
  test("groups by first appearance, flags shadowed and missing", () => {
    const rules = [
      { match: "*.example.com", upstream: "proxy" },
      { match: "*.azurecr.io", upstream: "bastion" },
      { match: "*.corp.example.com", upstream: "vpn" },
      { match: "ghcr.io", upstream: "bastion" },
      { match: "x.test", upstream: "bastoin" },
    ];
    const groups = groupRoutes(rules, { proxy: "http", bastion: "ssh", vpn: "openconnect" });
    expect(groups).toEqual([
      { upstream: "proxy", type: "http", missing: false, items: [{ index: 0, match: "*.example.com", shadowedBy: undefined }] },
      {
        upstream: "bastion",
        type: "ssh",
        missing: false,
        items: [
          { index: 1, match: "*.azurecr.io", shadowedBy: undefined },
          { index: 3, match: "ghcr.io", shadowedBy: undefined },
        ],
      },
      {
        upstream: "vpn",
        type: "openconnect",
        missing: false,
        items: [{ index: 2, match: "*.corp.example.com", shadowedBy: { index: 0, match: "*.example.com" } }],
      },
      { upstream: "bastoin", type: "", missing: true, items: [{ index: 4, match: "x.test", shadowedBy: undefined }] },
    ]);
  });
});

describe("visibleItems", () => {
  const items = Array.from({ length: 200 }, (_, i) => ({ index: i, match: `h${i}.example.com` }));

  test("caps at 10", () => {
    const v = visibleItems(items, "");
    expect(v.shown).toHaveLength(10);
    expect(v.more).toBe(190);
  });

  test("a filter searches every host", () => {
    expect(visibleItems(items, "H199").shown.map((i) => i.index)).toEqual([199]);
  });
});
