import { describe, expect, test } from "bun:test";
import { proxyURLs, toolTabs } from "./tools";

describe("proxyURLs", () => {
  test.each([
    ["127.0.0.1:8888", "http://127.0.0.1:8888", "http://host.docker.internal:8888"],
    ["localhost:3128", "http://localhost:3128", "http://host.docker.internal:3128"],
    ["0.0.0.0:8888", "http://127.0.0.1:8888", "http://host.docker.internal:8888"],
    [":8888", "http://127.0.0.1:8888", "http://host.docker.internal:8888"],
    ["[::1]:8888", "http://[::1]:8888", "http://host.docker.internal:8888"],
    ["[::]:8888", "http://127.0.0.1:8888", "http://host.docker.internal:8888"],
  ])("%s", (listen, local, container) => {
    expect(proxyURLs(listen)).toEqual({ local, container });
  });

  test("no address", () => {
    expect(proxyURLs("")).toBeNull();
    expect(toolTabs("")).toEqual([]);
  });
});

describe("toolTabs", () => {
  const tabs = toolTabs("127.0.0.1:8888");

  test("terminal exports both variables", () => {
    expect(tabs[0].snippet).toBe("export HTTP_PROXY=http://127.0.0.1:8888\nexport HTTPS_PROXY=http://127.0.0.1:8888");
  });

  test("containers never use 127.0.0.1", () => {
    const cli = tabs.find((t) => t.id === "docker-cli");
    expect(JSON.parse(cli?.snippet ?? "")).toEqual({
      proxies: { default: { httpProxy: "http://host.docker.internal:8888", httpsProxy: "http://host.docker.internal:8888" } },
    });
    expect(cli?.note).toContain("-e HTTPS_PROXY=http://host.docker.internal:8888");
  });

  test("Docker Desktop pulls use the host address", () => {
    expect(tabs.find((t) => t.id === "docker-desktop")?.snippet).toBe("http://127.0.0.1:8888");
  });
});
