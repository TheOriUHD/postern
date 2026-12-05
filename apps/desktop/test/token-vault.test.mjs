// Unit tests for src/main/token-vault.ts, the storage behind token-store.ts (Node strips the types).
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { TokenVault } from "../src/main/token-vault.ts";

const HUB = "https://mail.example.com";
const EDGE = JSON.stringify({ "CF-Access-Client-Id": "abc.access", "CF-Access-Client-Secret": "s3cr3t" });

/** Reversible, recognizable "encryption" (like the smoke test's cipher). */
function testCipher(available = true) {
  return {
    available: () => available,
    encrypt: (plain) => Buffer.concat([Buffer.from("ENC:"), Buffer.from(plain, "utf8").reverse()]),
    decrypt: (data) => {
      if (!data.subarray(0, 4).equals(Buffer.from("ENC:"))) throw new Error("not ours");
      return Buffer.from(data.subarray(4)).reverse().toString("utf8");
    },
  };
}

const quiet = { warn: () => {}, error: () => {} };

function setup(cipher = testCipher()) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "mc-vault-"));
  const file = path.join(dir, "hub-tokens.json");
  const make = () => new TokenVault(() => file, () => cipher, quiet);
  return { file, make, cleanup: () => fs.rmSync(dir, { recursive: true, force: true }) };
}

test("token and gateway headers round-trip, encrypted at rest", () => {
  const t = setup();
  try {
    t.make().save(HUB, "tok_device", EDGE);
    const raw = fs.readFileSync(t.file, "utf8");
    assert.ok(!raw.includes("tok_device") && !raw.includes("s3cr3t"), "secrets must not be stored in the clear");
    const entry = JSON.parse(raw).tokens[HUB];
    assert.equal(typeof entry.data, "string");
    assert.equal(typeof entry.edge, "string");
    if (process.platform !== "win32") assert.equal(fs.statSync(t.file).mode & 0o777, 0o600);
    // A fresh vault (next launch) reads both back from the file.
    assert.deepEqual(t.make().load(HUB), { token: "tok_device", edge: EDGE });
  } finally {
    t.cleanup();
  }
});

test("files from before gateway headers still load (no edge)", () => {
  const t = setup();
  try {
    const old = { version: 1, tokens: { [HUB]: { data: testCipher().encrypt("tok_old").toString("base64"), savedAt: "2026-01-01T00:00:00.000Z" } } };
    fs.writeFileSync(t.file, JSON.stringify(old));
    const v = t.make();
    assert.deepEqual(v.load(HUB), { token: "tok_old", edge: null });
    assert.ok(v.has(HUB));
    // Saving without headers writes no edge field.
    v.save(HUB, "tok_new", null);
    assert.ok(!("edge" in JSON.parse(fs.readFileSync(t.file, "utf8")).tokens[HUB]));
    assert.deepEqual(t.make().load(HUB), { token: "tok_new", edge: null });
  } finally {
    t.cleanup();
  }
});

test("a new sign-in without headers drops the old ones; clear forgets both", () => {
  const t = setup();
  try {
    const v = t.make();
    v.save(HUB, "tok_1", EDGE);
    v.save("https://other.example.com", "tok_other", null);
    v.save(HUB, "tok_2", null);
    assert.deepEqual(t.make().load(HUB), { token: "tok_2", edge: null });
    v.save(HUB, "tok_3", EDGE);
    v.clear(HUB);
    assert.equal(v.load(HUB), null);
    assert.ok(!v.has(HUB));
    const fresh = t.make();
    assert.equal(fresh.load(HUB), null);
    assert.deepEqual(fresh.load("https://other.example.com"), { token: "tok_other", edge: null });
  } finally {
    t.cleanup();
  }
});

test("undecryptable entries read as signed out", () => {
  const t = setup();
  try {
    fs.writeFileSync(
      t.file,
      JSON.stringify({ version: 1, tokens: { [HUB]: { data: Buffer.from("garbage").toString("base64"), savedAt: "x" } } }),
    );
    assert.equal(t.make().load(HUB), null);
    // A token that decrypts with headers that don't: sign in again rather than run without them.
    const c = testCipher();
    fs.writeFileSync(
      t.file,
      JSON.stringify({ version: 1, tokens: { [HUB]: { data: c.encrypt("tok").toString("base64"), edge: Buffer.from("garbage").toString("base64"), savedAt: "x" } } }),
    );
    assert.equal(t.make().load(HUB), null);
    // Junk files are ignored.
    fs.writeFileSync(t.file, "{not json");
    assert.equal(t.make().load(HUB), null);
  } finally {
    t.cleanup();
  }
});

test("without OS encryption: memory only, nothing on disk", () => {
  const t = setup(testCipher(false));
  try {
    const v = t.make();
    v.save(HUB, "tok_mem", EDGE);
    assert.deepEqual(v.load(HUB), { token: "tok_mem", edge: EDGE });
    assert.ok(!fs.readFileSync(t.file, "utf8").includes(HUB));
    assert.equal(t.make().load(HUB), null, "gone after a restart");
    assert.ok(!v.persists());
  } finally {
    t.cleanup();
  }
});
