// Unit tests for src/main/zero-access.ts: device keys and sealed boxes must match
// hub/internal/zakeys (Go) and packages/core (WebCrypto) byte for byte.
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  newDeviceKey,
  openAccountKey,
  openSealed,
  parseDeviceKey,
  publicKeyParam,
  PURPOSE_PAIRING,
  PURPOSE_PUSH,
  sealAccountKey,
  sealTo,
  usableAccountKey,
} from "../src/main/zero-access.ts";

// The vector of packages/core/test/zeroaccess.test.ts (from hub/internal/zakeys):
// P-256 private scalar 01 02 … 20, and a box Go sealed to it with the pairing purpose.
const GO_DEVICE = {
  privateKey: Buffer.from(Array.from({ length: 32 }, (_, i) => i + 1)).toString("base64"),
  publicKey: "BFFcPW6545a5BNP+yn9U/c0MwemXvzddylFa0KbDtANfRTa+OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q=",
};
const GO_BOX =
  "AQRRa2Tn/gp+MDQNsGDn19Di/5BzCwh6eeF8tO+IQCtqM5cgxwisCVXHFAHee0cSPTRHUIxdJ4ZJOm2BxGRqht2tPstVZhmWrme629SlweV5hp7Xgd/5OmmppAhTNvJSEhuYPx7wEqLabOp3P2M1nlC3THeg0A1HCSUWxbyJ";

test("opens a box Go sealed, only with the right purpose", () => {
  assert.ok(parseDeviceKey(GO_DEVICE), "the vector's public key belongs to its private key");
  const pt = openSealed(GO_DEVICE, Buffer.from(GO_BOX, "base64"), PURPOSE_PAIRING);
  assert.equal(pt.toString("utf8"), "account-key-0123456789abcdefghij");
  // A 32-byte payload: it is an account key too.
  assert.equal(Buffer.from(openAccountKey(GO_DEVICE, GO_BOX), "base64").toString("utf8"), "account-key-0123456789abcdefghij");
  assert.throws(() => openSealed(GO_DEVICE, Buffer.from(GO_BOX, "base64"), PURPOSE_PUSH));
  // Tampered, truncated, or for another device.
  const bad = Buffer.from(GO_BOX, "base64");
  bad[bad.length - 1] ^= 1;
  assert.throws(() => openSealed(GO_DEVICE, bad, PURPOSE_PAIRING));
  assert.throws(() => openSealed(GO_DEVICE, Buffer.from(GO_BOX, "base64").subarray(0, 90), PURPOSE_PAIRING));
  assert.throws(() => openSealed(newDeviceKey(), Buffer.from(GO_BOX, "base64"), PURPOSE_PAIRING));
});

test("device keys: P-256, uncompressed, persisted and checked", () => {
  const k = newDeviceKey();
  assert.equal(Buffer.from(k.privateKey, "base64").length, 32);
  const pub = Buffer.from(k.publicKey, "base64");
  assert.equal(pub.length, 65);
  assert.equal(pub[0], 4);
  assert.deepEqual(parseDeviceKey(JSON.parse(JSON.stringify(k))), k);
  assert.equal(parseDeviceKey({ privateKey: k.privateKey, publicKey: newDeviceKey().publicKey }), null, "halves of different keys");
  assert.equal(parseDeviceKey(null), null);
  assert.equal(parseDeviceKey({ privateKey: "AAAA", publicKey: k.publicKey }), null);
  // base64url without padding for the app-login URL.
  const param = publicKeyParam(k);
  assert.match(param, /^[A-Za-z0-9_-]+$/);
  assert.deepEqual(Buffer.from(param, "base64url"), pub);
});

test("round-trips its own boxes, in the shared format", () => {
  const k = newDeviceKey();
  const box = sealTo(Buffer.from(k.publicKey, "base64"), Buffer.from("hi"), PURPOSE_PUSH);
  assert.equal(box.length, 1 + 65 + 12 + 2 + 16);
  assert.equal(box[0], 1);
  assert.equal(openSealed(k, box, PURPOSE_PUSH).toString(), "hi");
  assert.throws(() => sealTo(Buffer.alloc(65, 4), Buffer.from("x"), PURPOSE_PUSH), /public key/);
  assert.throws(() => sealTo(Buffer.alloc(33), Buffer.from("x"), PURPOSE_PUSH), /public key/);

  const K = Buffer.alloc(32, 0x42).toString("base64");
  const sealed = sealAccountKey(K, k.publicKey);
  assert.equal(openAccountKey(k, sealed), K);
  assert.throws(() => sealAccountKey("c2hvcnQ=", k.publicKey));
  // A box that holds something other than 32 bytes isn't an account key.
  assert.throws(() => openAccountKey(k, sealTo(Buffer.from(k.publicKey, "base64"), Buffer.from("short"), PURPOSE_PAIRING).toString("base64")), /account key/);
});

// packages/core's sealTo/openSealed, the same steps in WebCrypto (as the web app runs them).
const subtle = globalThis.crypto.subtle;
const P256 = { name: "ECDH", namedCurve: "P-256" };
async function webBoxKey(shared, eph, recipient, purpose) {
  const key = await subtle.importKey("raw", shared, "HKDF", false, ["deriveBits"]);
  const salt = Buffer.concat([eph, recipient]);
  return new Uint8Array(await subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt, info: new TextEncoder().encode(purpose) }, key, 256));
}
async function webSealTo(recipient, plaintext, purpose) {
  const r = await subtle.importKey("raw", recipient, P256, false, []);
  const eph = await subtle.generateKey(P256, true, ["deriveBits"]);
  const ephPub = Buffer.from(await subtle.exportKey("raw", eph.publicKey));
  const shared = await subtle.deriveBits({ name: "ECDH", public: r }, eph.privateKey, 256);
  const aes = await subtle.importKey("raw", await webBoxKey(shared, ephPub, recipient, purpose), "AES-GCM", false, ["encrypt"]);
  const nonce = globalThis.crypto.getRandomValues(new Uint8Array(12));
  const ct = Buffer.from(await subtle.encrypt({ name: "AES-GCM", iv: nonce, additionalData: new TextEncoder().encode(purpose) }, aes, plaintext));
  return Buffer.concat([Buffer.from([1]), ephPub, nonce, ct]);
}
async function webOpen(device, box, purpose) {
  const url = (b) => Buffer.from(b).toString("base64url");
  const pub = Buffer.from(device.publicKey, "base64");
  const priv = await subtle.importKey(
    "jwk",
    { kty: "EC", crv: "P-256", d: url(Buffer.from(device.privateKey, "base64")), x: url(pub.subarray(1, 33)), y: url(pub.subarray(33)) },
    P256,
    false,
    ["deriveBits"],
  );
  const ephPub = box.subarray(1, 66);
  const eph = await subtle.importKey("raw", ephPub, P256, false, []);
  const shared = await subtle.deriveBits({ name: "ECDH", public: eph }, priv, 256);
  const aes = await subtle.importKey("raw", await webBoxKey(shared, ephPub, pub, purpose), "AES-GCM", false, ["decrypt"]);
  return Buffer.from(await subtle.decrypt({ name: "AES-GCM", iv: box.subarray(66, 78), additionalData: new TextEncoder().encode(purpose) }, aes, box.subarray(78)));
}

test("interoperates with the WebCrypto implementation", async () => {
  const k = newDeviceKey();
  const fromWeb = await webSealTo(Buffer.from(k.publicKey, "base64"), Buffer.alloc(32, 5), PURPOSE_PAIRING);
  assert.equal(openAccountKey(k, fromWeb.toString("base64")), Buffer.alloc(32, 5).toString("base64"));
  const toWeb = sealTo(Buffer.from(k.publicKey, "base64"), Buffer.from("from node"), PURPOSE_PUSH);
  assert.equal((await webOpen(k, toWeb, PURPOSE_PUSH)).toString(), "from node");
  assert.equal((await webOpen(GO_DEVICE, Buffer.from(GO_BOX, "base64"), PURPOSE_PAIRING)).toString(), "account-key-0123456789abcdefghij");
});

test("usable account keys are base64 of 32 bytes", () => {
  const k = Buffer.alloc(32, 1).toString("base64");
  assert.equal(usableAccountKey(k), k);
  for (const bad of [null, undefined, 3, "", "abc", Buffer.alloc(31).toString("base64"), Buffer.alloc(33).toString("base64"), k + "!"]) {
    assert.equal(usableAccountKey(bad), null, String(bad));
  }
});
