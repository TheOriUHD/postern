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
    assert.deepEqual(t.make().load(HUB), { token: "tok_device", edge: EDGE, deviceKey: null, accountKey: null });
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
    assert.deepEqual(v.load(HUB), { token: "tok_old", edge: null, deviceKey: null, accountKey: null });
    assert.ok(v.has(HUB));
    // Saving without headers writes no edge field.
    v.save(HUB, "tok_new", null);
    assert.ok(!("edge" in JSON.parse(fs.readFileSync(t.file, "utf8")).tokens[HUB]));
    assert.deepEqual(t.make().load(HUB), { token: "tok_new", edge: null, deviceKey: null, accountKey: null });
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
    assert.deepEqual(t.make().load(HUB), { token: "tok_2", edge: null, deviceKey: null, accountKey: null });
    v.save(HUB, "tok_3", EDGE);
    v.clear(HUB);
    assert.equal(v.load(HUB), null);
    assert.ok(!v.has(HUB));
    const fresh = t.make();
    assert.equal(fresh.load(HUB), null);
    assert.deepEqual(fresh.load("https://other.example.com"), { token: "tok_other", edge: null, deviceKey: null, accountKey: null });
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
    assert.deepEqual(v.load(HUB), { token: "tok_mem", edge: EDGE, deviceKey: null, accountKey: null });
    assert.ok(!fs.readFileSync(t.file, "utf8").includes(HUB));
    assert.equal(t.make().load(HUB), null, "gone after a restart");
    assert.ok(!v.persists());
  } finally {
    t.cleanup();
  }
});

const DEVICE_KEY = JSON.stringify({ privateKey: "cHJpdmF0ZQ==", publicKey: "cHVibGlj" });
const ACCOUNT_KEY = Buffer.alloc(32, 7).toString("base64");

test("zero-access keys are kept with the sign-in, encrypted at rest", () => {
  const t = setup();
  try {
    const v = t.make();
    v.save(HUB, "tok_device", EDGE, { deviceKey: DEVICE_KEY, accountKey: ACCOUNT_KEY });
    const raw = fs.readFileSync(t.file, "utf8");
    assert.ok(!raw.includes("cHJpdmF0ZQ") && !raw.includes(ACCOUNT_KEY), "keys must not be stored in the clear");
    const entry = JSON.parse(raw).tokens[HUB];
    assert.equal(typeof entry.deviceKey, "string");
    assert.equal(typeof entry.accountKey, "string");
    assert.deepEqual(t.make().load(HUB), { token: "tok_device", edge: EDGE, deviceKey: DEVICE_KEY, accountKey: ACCOUNT_KEY });
    // A new sign-in without keys drops the old ones.
    v.save(HUB, "tok_2", null);
    const e2 = JSON.parse(fs.readFileSync(t.file, "utf8")).tokens[HUB];
    assert.ok(!("deviceKey" in e2) && !("accountKey" in e2));
  } finally {
    t.cleanup();
  }
});

test("update changes only the named keys, needs a sign-in, and clear forgets them", () => {
  const t = setup();
  try {
    const v = t.make();
    assert.equal(v.update(HUB, { accountKey: ACCOUNT_KEY }), false, "no sign-in, nothing kept");
    assert.ok(!fs.existsSync(t.file) || !fs.readFileSync(t.file, "utf8").includes(HUB));
    v.save(HUB, "tok", EDGE, { deviceKey: DEVICE_KEY });
    assert.equal(v.update(HUB, { accountKey: ACCOUNT_KEY }), true);
    assert.deepEqual(t.make().load(HUB), { token: "tok", edge: EDGE, deviceKey: DEVICE_KEY, accountKey: ACCOUNT_KEY });
    // null forgets one; the others stay.
    v.update(HUB, { accountKey: null });
    const fresh = t.make().load(HUB);
    assert.equal(fresh.accountKey, null);
    assert.equal(fresh.deviceKey, DEVICE_KEY);
    assert.equal(fresh.token, "tok");
    assert.ok(!("accountKey" in JSON.parse(fs.readFileSync(t.file, "utf8")).tokens[HUB]));
    v.update(HUB, { accountKey: ACCOUNT_KEY });
    v.clear(HUB);
    assert.equal(t.make().load(HUB), null);
    assert.ok(!fs.readFileSync(t.file, "utf8").includes("accountKey"));
  } finally {
    t.cleanup();
  }
});

test("an undecryptable key is dropped, the sign-in stays", () => {
  const t = setup();
  try {
    const c = testCipher();
    fs.writeFileSync(
      t.file,
      JSON.stringify({
        version: 1,
        tokens: { [HUB]: { data: c.encrypt("tok").toString("base64"), accountKey: Buffer.from("garbage").toString("base64"), savedAt: "x" } },
      }),
    );
    assert.deepEqual(t.make().load(HUB), { token: "tok", edge: null, deviceKey: null, accountKey: null });
  } finally {
    t.cleanup();
  }
});

test("without OS encryption: keys in memory only", () => {
  const t = setup(testCipher(false));
  try {
    const v = t.make();
    v.save(HUB, "tok_mem", null);
    assert.equal(v.update(HUB, { accountKey: ACCOUNT_KEY }), true);
    assert.equal(v.load(HUB).accountKey, ACCOUNT_KEY);
    assert.ok(!fs.readFileSync(t.file, "utf8").includes(ACCOUNT_KEY));
    assert.equal(t.make().load(HUB), null);
  } finally {
    t.cleanup();
  }
});
