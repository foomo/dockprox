import { describe, expect, test } from "bun:test";
import { mount } from "@vue/test-utils";
import { nextTick, reactive } from "vue";
import schemaJSON from "../../../../dockprox.schema.json";
import LogView from "./LogView.vue";
import SchemaForm from "./SchemaForm.vue";
import UpstreamsPage from "./UpstreamsPage.vue";
import { type Schema, appliesTo, def } from "./schema";

const root = schemaJSON as unknown as Schema;
const upstream = def(root, "Upstream");

// expected lists the Upstream properties a type shows: those whose x-types
// include it, plus the common ones.
function expected(type: string): string[] {
  return Object.entries(upstream.properties ?? {})
    .filter(([name, p]) => name !== "type" && appliesTo(p, type))
    .map(([name]) => name);
}

function shown(wrapper: ReturnType<typeof mount>): string[] {
  return [...wrapper.element.children].map((f) => f.getAttribute("data-field") ?? "");
}

describe("UpstreamsPage", () => {
  const types = (upstream.properties?.type?.enum ?? []).map(String);

  test.each(types)("type %s shows exactly its fields", async (type) => {
    const cfg = reactive<Record<string, any>>({ upstreams: { u: { type } } });
    const w = mount(UpstreamsPage, { props: { root, cfg, errors: [], renames: {}, fileNames: ["u"] } });

    const form = w.findComponent(SchemaForm);
    expect(shown(form)).toEqual(expected(type));
  });

  test("switching type removes the fields that do not apply", async () => {
    const cfg = reactive<Record<string, any>>({
      upstreams: { u: { type: "ssh", host: "h", user: "me", via: "v" }, v: { type: "socks5", addr: "a:1" } },
      rules: [{ match: "x", upstream: "u" }],
    });
    const w = mount(UpstreamsPage, { props: { root, cfg, errors: [], renames: {}, fileNames: ["u", "v"] } });

    await w.find('[data-upstream="u"] select.type').setValue("socks5");
    expect(cfg.upstreams.u).toEqual({ type: "socks5" });

    await w.find('[data-upstream="v"] select.type').setValue("forward");
    expect(cfg.upstreams.v).toEqual({ type: "forward", addr: "a:1" });
  });

  test("renaming rewrites references and records the rename", async () => {
    const renames: Record<string, string> = reactive({});
    const cfg = reactive<Record<string, any>>({
      upstreams: { vpn: { type: "socks5" }, ssh: { type: "ssh", via: "vpn" } },
      rules: [{ match: "x", upstream: "vpn" }],
      listeners: [{ listen: ":1", upstream: "vpn" }],
    });
    const w = mount(UpstreamsPage, { props: { root, cfg, errors: [], renames, fileNames: ["vpn", "ssh"] } });

    await w.find('[data-upstream="vpn"] input.name').setValue("corp");
    expect(cfg.rules[0].upstream).toBe("corp");
    expect(cfg.listeners[0].upstream).toBe("corp");
    expect(cfg.upstreams.ssh.via).toBe("corp");
    expect(renames).toEqual({ vpn: "corp" });
  });

  test("x-ref fields list the other upstream names", () => {
    const cfg = reactive<Record<string, any>>({ upstreams: { a: { type: "ssh" }, b: { type: "socks5" }, c: { type: "http" } } });
    const w = mount(UpstreamsPage, { props: { root, cfg, errors: [], renames: {}, fileNames: [] } });

    const opts = w.find('[data-upstream="a"] [data-field="via"] select').findAll("option").map((o) => o.text());
    expect(opts).toEqual(["None", "b", "c"]);
  });

  test("errors land on their fields", () => {
    const cfg = reactive<Record<string, any>>({ upstreams: { a: { type: "ssh" } } });
    const errors = [
      { path: "upstreams.a.host", message: "required" },
      { path: "upstreams.a", message: "unreferenced ssh upstream" },
    ];
    const w = mount(UpstreamsPage, { props: { root, cfg, errors, renames: {}, fileNames: [] } });

    expect(w.find('[data-upstream="a"] [data-field="host"] .error').text()).toBe("required");
    expect(w.find('[data-upstream="a"] > .error').text()).toBe("unreferenced ssh upstream");
  });
});

describe("SchemaForm", () => {
  test("an untouched field stays unset; default is a placeholder", async () => {
    const cfg = reactive<Record<string, any>>({ version: 1 });
    const w = mount(SchemaForm, {
      props: { root, schema: def(root, "Config"), cfg, path: [], errors: [], upstreamNames: [], omit: ["version", "upstreams", "rules", "listeners", "chrome"] },
    });

    const listen = w.find('[data-field="listen"] input');
    expect((listen.element as HTMLInputElement).value).toBe("");
    expect(cfg).toEqual({ version: 1 });

    await listen.setValue("127.0.0.1:1");
    expect(cfg.listen).toBe("127.0.0.1:1");
    await listen.setValue("");
    expect(cfg).toEqual({ version: 1 });

    const level = w.find('[data-field="logLevel"] select');
    expect(level.findAll("option")[0].text()).toBe("Default (info)");
  });
});

test("a log line with HTML renders as text", async () => {
  const w = mount(LogView, { props: { lines: [{ id: 0, text: '<img src=x onerror="alert(1)"><b>bold</b>' }] } });
  await nextTick();

  expect(w.find("img").exists()).toBe(false);
  expect(w.find("b").exists()).toBe(false);
  expect(w.find(".line").text()).toBe('<img src=x onerror="alert(1)"><b>bold</b>');
});
