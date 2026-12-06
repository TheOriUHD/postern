// Unit tests for src/main/update-feed.ts: the manifest, the signature check before download, the verified and
// resumable download, and the two Linux install paths (Node strips the types).
import assert from "node:assert/strict";
import { createHash, generateKeyPairSync, createPublicKey, sign } from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { after, test } from "node:test";
import {
  UPDATE_PUBLIC_KEY,
  compareVersions,
  debInstallCommand,
  download,
  feedBase,
  installKind,
  isSigned,
  linuxTarget,
  parseManifest,
  pickUpdate,
  replaceAppImage,
  signedMessage,
} from "../src/main/update-feed.ts";

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "postern-update-test-"));
after(() => fs.rmSync(tmp, { recursive: true, force: true }));

const { privateKey, publicKey: pub } = generateKeyPairSync("ed25519");
const publicKey = pub.export({ format: "der", type: "spki" }).subarray(12).toString("base64");
const sha512 = (buf) => createHash("sha512").update(buf).digest("base64");
const sigOf = (name, hash, key = privateKey) => sign(null, signedMessage(name, hash), key).toString("base64");

const payload = Buffer.from("new AppImage ".repeat(5000));
const NAME = "Postern-0.9.1-x86_64.AppImage";

function manifest(overrides = {}) {
  return {
    schema: 1,
    version: "0.9.1",
    notes: "https://postern.theoriginuhd.de/changelog/#0.9.1",
    files: {
      "linux-x64-appimage": { file: `0.9.1/${NAME}`, size: payload.length, sha512: sha512(payload), sig: sigOf(NAME, sha512(payload)) },
      "hub-image": { image: "ghcr.io/theoriuhd/postern-hub", tag: "0.9.1" },
    },
    ...overrides,
  };
}
const opts = { current: "0.9.0", channel: "stable", target: "linux-x64-appimage", base: "https://feed.example", publicKey };

test("the built-in public key is the repository's", () => {
  const file = new URL("../../../deploy/updates/update-signing.pub", import.meta.url);
  assert.equal(UPDATE_PUBLIC_KEY, fs.readFileSync(file, "utf8").trim());
});

test("the feed address defaults to the Worker and POSTERN_UPDATE_FEED overrides it", () => {
  assert.equal(feedBase({}), "https://postern-updates.theoriginuhd.de");
  assert.equal(feedBase({ POSTERN_UPDATE_FEED: "http://127.0.0.1:8787/" }), "http://127.0.0.1:8787");
  assert.equal(feedBase({ POSTERN_UPDATE_FEED: "file:///etc" }), "https://postern-updates.theoriginuhd.de");
});

test("signature check: right key, file name and hash only", () => {
  const h = sha512(payload);
  assert.equal(isSigned(publicKey, NAME, h, sigOf(NAME, h)), true);
  assert.equal(isSigned(publicKey, NAME, h, `${sigOf(NAME, h)}\n`), true);
  assert.equal(isSigned(publicKey, "Other.AppImage", h, sigOf(NAME, h)), false);
  assert.equal(isSigned(publicKey, NAME, sha512("x"), sigOf(NAME, h)), false);
  assert.equal(isSigned(UPDATE_PUBLIC_KEY, NAME, h, sigOf(NAME, h)), false);
  assert.equal(isSigned(publicKey, `0.9.1/${NAME}`, h, sigOf(NAME, h)), false);
  assert.equal(isSigned(publicKey, NAME, h, "not base64 at all"), false);
  // Atelier's prefix, same key: refused.
  const atelier = sign(null, Buffer.from(`atelier-update:v1\n${NAME}\n${h}`), privateKey).toString("base64");
  assert.equal(isSigned(publicKey, NAME, h, atelier), false);
});

test("versions and targets", () => {
  assert.ok(compareVersions("0.9.1", "0.9.0") > 0);
  assert.ok(compareVersions("0.10.0", "0.9.9") > 0);
  assert.ok(compareVersions("0.9.0", "0.9.0-beta.3") > 0);
  assert.ok(compareVersions("0.9.0-beta.11", "0.9.0-beta.3") > 0);
  assert.equal(compareVersions("0.9.0", "0.9.0"), 0);
  assert.equal(compareVersions("junk", "0.9.0"), 0);
  assert.equal(linuxTarget("x64", "appimage"), "linux-x64-appimage");
  assert.equal(linuxTarget("arm64", "deb"), "linux-arm64-deb");
  assert.equal(linuxTarget("ia32", "deb"), null);
  assert.equal(parseManifest("{"), null);
  assert.equal(parseManifest(JSON.stringify({ ...manifest(), schema: 2 })), null);
  assert.equal(parseManifest(JSON.stringify(manifest())).version, "0.9.1");
});

test("pickUpdate offers a newer, signed file for this target only", () => {
  const pick = pickUpdate(manifest(), opts);
  assert.ok("update" in pick);
  assert.equal(pick.update.version, "0.9.1");
  assert.equal(pick.update.url, `https://feed.example/stable/0.9.1/${NAME}`);
  assert.equal(pick.update.notes, "https://postern.theoriginuhd.de/changelog/#0.9.1");
  assert.deepEqual(pickUpdate(manifest(), { ...opts, current: "0.9.1" }), { none: "up-to-date" });
  assert.deepEqual(pickUpdate(manifest(), { ...opts, current: "1.0.0" }), { none: "up-to-date" });
  assert.deepEqual(pickUpdate(manifest(), { ...opts, target: "linux-arm64-deb" }), { none: "no-file" });
  assert.deepEqual(pickUpdate(manifest({ version: "0.9.1-beta.1" }), opts), { none: "prerelease" });
  assert.ok("update" in pickUpdate(manifest({ version: "0.9.1-beta.1" }), { ...opts, channel: "beta" }));
});

test("pickUpdate refuses unsigned, wrongly signed and odd entries before any download", () => {
  const m = manifest();
  m.files["linux-x64-appimage"].sig = sigOf(NAME, m.files["linux-x64-appimage"].sha512, generateKeyPairSync("ed25519").privateKey);
  assert.match(pickUpdate(m, opts).error, /not signed with Postern's key/);
  const swapped = manifest();
  swapped.files["linux-x64-appimage"].sha512 = sha512("something else");
  assert.match(pickUpdate(swapped, opts).error, /not signed/);
  const escape = manifest();
  escape.files["linux-x64-appimage"].file = `../${NAME}`;
  assert.match(pickUpdate(escape, opts).error, /unusable file/);
  const nosig = manifest();
  delete nosig.files["linux-x64-appimage"].sig;
  assert.deepEqual(pickUpdate(nosig, opts), { none: "no-file" });
});

// A tiny feed server with byte ranges, and a switch to serve something else than what was signed.
let served = payload;
let requests = [];
const server = http.createServer((req, res) => {
  requests.push({ url: req.url, range: req.headers.range ?? null });
  const m = /^bytes=(\d+)-$/.exec(req.headers.range ?? "");
  if (m) {
    const start = Number(m[1]);
    res.writeHead(206, { "content-range": `bytes ${start}-${served.length - 1}/${served.length}`, "content-length": served.length - start });
    res.end(served.subarray(start));
  } else {
    res.writeHead(200, { "content-length": served.length });
    res.end(served);
  }
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
after(() => server.close());
const base = `http://127.0.0.1:${server.address().port}`;
const fetchImpl = (url, init) => fetch(url, init);

test("download: whole, verified, and kept when already there", async () => {
  served = payload;
  requests = [];
  const pick = pickUpdate(manifest(), { ...opts, base });
  const dir = path.join(tmp, "dl1");
  const file = await download(pick.update, dir, fetchImpl);
  assert.deepEqual(fs.readFileSync(file), payload);
  assert.equal(fs.existsSync(`${file}.part`), false);
  assert.equal(requests.length, 1);
  await download(pick.update, dir, fetchImpl);
  assert.equal(requests.length, 1, "a verified download is not fetched again");
});

test("download: resumes an interrupted download with a byte range", async () => {
  served = payload;
  requests = [];
  const pick = pickUpdate(manifest(), { ...opts, base });
  const dir = path.join(tmp, "dl2");
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, `${NAME}.part`), payload.subarray(0, 1000));
  const file = await download(pick.update, dir, fetchImpl);
  assert.deepEqual(fs.readFileSync(file), payload);
  assert.equal(requests[0].range, "bytes=1000-");
});

test("download: a file that isn't the signed one is thrown away", async () => {
  const pick = pickUpdate(manifest(), { ...opts, base });
  const dir = path.join(tmp, "dl3");
  served = Buffer.from(payload);
  served[10] ^= 0xff; // same size, other bytes
  await assert.rejects(download(pick.update, dir, fetchImpl), /doesn't match the signed size and checksum/);
  assert.deepEqual(fs.readdirSync(dir), []);
  served = Buffer.concat([payload, Buffer.from("more")]);
  await assert.rejects(download(pick.update, dir, fetchImpl), /bigger than the feed says/);
  served = payload;
});

test("installKind: AppImage by APPIMAGE, .deb by dpkg's list and /opt", () => {
  const exists = (set) => (p) => set.includes(p);
  assert.equal(installKind({ env: { APPIMAGE: "/home/a/Postern.AppImage" }, execPath: "/tmp/.mount_x/postern", exists: exists(["/home/a/Postern.AppImage"]) }), "appimage");
  assert.equal(installKind({ env: { APPIMAGE: "relative.AppImage" }, execPath: "/tmp/x", exists: () => true }), null);
  assert.equal(installKind({ env: {}, execPath: "/opt/Postern/postern", exists: exists(["/var/lib/dpkg/info/postern.list"]) }), "deb");
  assert.equal(installKind({ env: {}, execPath: "/opt/Postern/postern", exists: exists([]) }), null);
  assert.equal(installKind({ env: {}, execPath: "/home/a/postern-unpacked/postern", exists: () => true }), null);
});

test("replaceAppImage swaps the file in place, executable", () => {
  const dir = path.join(tmp, "apps");
  fs.mkdirSync(dir);
  const current = path.join(dir, "Postern.AppImage");
  fs.writeFileSync(current, "old");
  const fresh = path.join(tmp, "fresh.AppImage");
  fs.writeFileSync(fresh, "new");
  replaceAppImage(fresh, current);
  assert.equal(fs.readFileSync(current, "utf8"), "new");
  assert.equal(fs.statSync(current).mode & 0o777, 0o755);
  assert.deepEqual(fs.readdirSync(dir), ["Postern.AppImage"]);
});

test("the .deb is installed through pkexec, or directly as root", () => {
  assert.deepEqual(debInstallCommand("/u/Postern.deb", { uid: 1000, hasAptGet: true }), { cmd: "pkexec", args: ["apt-get", "install", "-y", "/u/Postern.deb"] });
  assert.deepEqual(debInstallCommand("/u/Postern.deb", { uid: 1000, hasAptGet: false }), { cmd: "pkexec", args: ["dpkg", "-i", "/u/Postern.deb"] });
  assert.deepEqual(debInstallCommand("/u/Postern.deb", { uid: 0, hasAptGet: true }), { cmd: "apt-get", args: ["install", "-y", "/u/Postern.deb"] });
});

test("a key made from the built-in public key parses", () => {
  const der = Buffer.concat([Buffer.from("302a300506032b6570032100", "hex"), Buffer.from(UPDATE_PUBLIC_KEY, "base64")]);
  assert.equal(createPublicKey({ key: der, format: "der", type: "spki" }).asymmetricKeyType, "ed25519");
});
