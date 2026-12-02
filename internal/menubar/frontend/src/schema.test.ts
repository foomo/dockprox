import { describe, expect, test } from "bun:test";
import { hintOf, labelOf } from "./schema";

describe("labelOf", () => {
  test.each([
    ["listen", "Listen"],
    ["logLevel", "Log level"],
    ["keyFilePassphrase", "Key file passphrase"],
    ["caFile", "CA file"],
    ["dns", "DNS"],
    ["url", "URL"],
    ["insecureSkipVerify", "Insecure skip verify"],
    ["hostKey", "Host key"],
  ])("%s", (key, want) => {
    expect(labelOf(key)).toBe(want);
  });
});

describe("hintOf", () => {
  test.each([
    ["ssh: bastion hostname or IP", "Bastion hostname or IP"],
    ["local proxy listen address (host:port)", "Local proxy listen address (host:port)"],
    ["tcp: host:port every connection is forwarded to", "Host:port every connection is forwarded to"],
  ])("%s", (d, want) => {
    expect(hintOf(d)).toBe(want);
  });
});
