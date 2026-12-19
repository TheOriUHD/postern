// Unit tests for the Postern+ sign-in rules in src/main/plus-policy.ts, and a check that they
// answer exactly like the reference every app follows (packages/core/src/plus.ts). Both import
// other modules, so each is bundled with esbuild first (Node can't resolve their imports as is).
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";
import * as esbuild from "esbuild";

const here = path.dirname(fileURLToPath(import.meta.url));
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "postern-plus-policy-"));
process.on("exit", () => fs.rmSync(tmp, { recursive: true, force: true }));

async function load(entry, name) {
  const out = path.join(tmp, `${name}.mjs`);
  await esbuild.build({ entryPoints: [entry], bundle: true, format: "esm", platform: "node", outfile: out, logLevel: "silent" });
  return import(pathToFileURL(out).href);
}

const desk = await load(path.join(here, "../src/main/plus-policy.ts"), "desktop");
const core = await load(path.join(here, "../../../packages/core/src/plus.ts"), "core");

const P = "https://plus.posternmail.app";
const HUB = "https://abcdefghij.hub.posternmail.app";
const cb = (q) => `postern://plus-callback?${q}`;
const edge = Buffer.from(JSON.stringify({ "CF-Access-Client-Id": "id" })).toString("base64url");

test("the connect URL carries the contract's parameters, client=desktop", () => {
  const u = new URL(desk.plusConnectUrl({ portal: P, deviceName: "Postern on linux-box", codeChallenge: "c".repeat(43), state: "s1", publicKey: "BAAA_-", lang: "de" }));
  assert.equal(u.origin + u.pathname, `${P}/app/connect`);
  assert.equal(u.searchParams.get("client"), "desktop");
  assert.equal(u.searchParams.get("device"), "Postern on linux-box");
  assert.equal(u.searchParams.get("redirect_uri"), "postern://plus-callback");
  assert.equal(u.searchParams.get("code_challenge"), "c".repeat(43));
  assert.equal(u.searchParams.get("code_challenge_method"), "S256");
  assert.equal(u.searchParams.get("public_key"), "BAAA_-");
  assert.equal(u.searchParams.get("state"), "s1");
  assert.equal(u.searchParams.get("lang"), "de");
  assert.ok(u.search.includes("redirect_uri=postern%3A%2F%2Fplus-callback"));
  // The same URL as the reference builds for the same request.
  const same = { portal: P, deviceName: "x y", codeChallenge: "C", state: "S", publicKey: "K", lang: "en" };
  assert.equal(desk.plusConnectUrl(same), core.plusConnectUrl({ ...same, client: "desktop" }));
});

test("the portal: POSTERN_PLUS_URL when safe, else the default", () => {
  for (const v of ["", undefined, "http://evil.example", "not a url", "http://localhost:8790/", "https://plus.staging.example/x", "http://dev.test:8790"]) {
    assert.equal(desk.plusPortalUrl(v), core.plusPortalUrl(v), String(v));
  }
  assert.equal(desk.plusPortalUrl("http://localhost:8790/"), "http://localhost:8790");
  assert.equal(desk.plusPortalUrl("http://evil.example"), P);
});

const hubs = [
  HUB,
  `${HUB}/`,
  "https://ABCDEFGHIJ.hub.posternmail.app",
  "http://abcdefghij.hub.posternmail.app",
  "https://abcdefghij.hub.posternmail.app:8443",
  `${HUB}/x`,
  `${HUB}?x=1`,
  "https://u:p@abcdefghij.hub.posternmail.app",
  "https://evil.example",
  "https://hub.posternmail.app",
  "https://a.b.hub.posternmail.app",
  "https://x.hub.posternmail.app.evil.example",
  "https://localhost:9000",
  "",
  "::",
  "http://localhost:9101",
  "http://127.0.0.1:9101",
];

test("only this portal's Hubs are accepted, as the reference decides", () => {
  for (const portal of [P, "http://localhost:8790"]) {
    for (const h of hubs) assert.equal(desk.allowedPlusHub(h, portal), core.allowedPlusHub(h, portal), `${h} via ${portal}`);
  }
  assert.equal(desk.allowedPlusHub(HUB, P), HUB);
  assert.equal(desk.allowedPlusHub("http://localhost:9101", "http://localhost:8790"), "http://localhost:9101");
  assert.equal(desk.allowedPlusHub(HUB, "http://localhost:8790"), null);
});

test("callback parsing: state first, then error, code and Hub", () => {
  const cases = [
    cb(`hub=${encodeURIComponent(HUB)}&code=C&state=S&edge=${edge}`),
    cb(`hub=${encodeURIComponent(HUB)}&code=C&state=S`),
    cb(`hub=${encodeURIComponent(HUB)}&code=C&state=T`),
    cb(`hub=${encodeURIComponent(HUB)}&code=C`),
    cb("error=access_denied&state=S"),
    cb("error=access_denied&state=T"),
    cb("error=server_error&error_description=Nope&state=S"),
    cb(`hub=${encodeURIComponent(HUB)}&state=S`),
    cb("hub=https%3A%2F%2Fevil.example&code=C&state=S"),
    cb("code=C&state=S"),
    "postern://auth?code=C&state=S",
    "POSTERN://plus-callback?code=C&state=S",
  ];
  for (const url of cases) assert.deepEqual(desk.parsePlusCallback(url, "S", P), core.parsePlusCallback(url, "S", P), url);
  assert.deepEqual(desk.parsePlusCallback(cases[0], "S", P), { kind: "code", hub: HUB, code: "C", edgeHeaders: { "CF-Access-Client-Id": "id" } });
  assert.deepEqual(desk.parsePlusCallback(cases[2], "S", P), { kind: "stateMismatch" });
  assert.deepEqual(desk.parsePlusCallback(cases[4], "S", P), { kind: "denied" });
  // A denial with someone else's state is a mismatch, not a denial.
  assert.deepEqual(desk.parsePlusCallback(cases[5], "S", P), { kind: "stateMismatch" });
  assert.deepEqual(desk.parsePlusCallback(cases[8], "S", P), { kind: "badHub" });
  // Without a sign-in waiting there is no state to match.
  assert.deepEqual(desk.parsePlusCallback(cases[1], "", P), { kind: "stateMismatch" });
});

test("only plus-callback links are taken, never the Hub sign-in window's postern://auth", () => {
  assert.equal(desk.isPlusCallback("postern://plus-callback?a=1"), true);
  assert.equal(desk.isPlusCallback("postern://plus-callback"), true);
  assert.equal(desk.isPlusCallback("postern://plus-callbackx"), false);
  assert.equal(desk.isPlusCallback("postern://auth?code=x"), false);
  assert.equal(desk.isPlusCallback("mailto:a@b.c"), false);
  const link = cb("code=C&state=S");
  assert.equal(desk.plusCallbackFromArgv(["/opt/Postern/postern", "--no-sandbox", link]), link);
  assert.equal(desk.plusCallbackFromArgv(["/opt/Postern/postern", "mailto:a@b.c", "postern://auth?code=x"]), undefined);
});

test("the portal's language follows the system", () => {
  assert.equal(desk.plusLangFor(["de-DE", "en-US"]), "de");
  assert.equal(desk.plusLangFor(["de_AT"]), "de");
  assert.equal(desk.plusLangFor(["en-GB", "de-DE"]), "en");
  assert.equal(desk.plusLangFor(["fr-FR"]), "en");
  assert.equal(desk.plusLangFor([]), "en");
});

test("every failure has the agreed words", () => {
  assert.deepEqual(desk.plusFailureMessage("denied"), { title: "Sign-in cancelled", detail: "You didn't allow Postern on this device. Sign in again whenever you like." });
  assert.equal(desk.plusFailureMessage("stateMismatch").detail, "The answer from the browser didn't match this request. Try again.");
  assert.equal(desk.plusFailureMessage("badHub").detail, "The sign-in pointed to an unknown Hub. Try again.");
  assert.equal(desk.plusFailureMessage("expired").detail, "This sign-in has expired. Start again from the app.");
  assert.deepEqual(desk.plusFailureMessage("offline"), { title: "Couldn't reach Postern+", detail: "Check your internet connection and try again." });
  assert.equal(desk.plusFailureMessage("timeout").detail, "The browser didn't answer in time. Try again.");
  assert.deepEqual(desk.plusFailureMessage("other", "Nope"), { title: "Sign-in didn't finish", detail: "Nope" });
  for (const k of ["stateMismatch", "badHub", "expired", "timeout", "other"]) assert.equal(desk.plusFailureMessage(k).title, "Sign-in didn't finish");
  assert.equal(desk.PLUS_SIGN_IN_TIMEOUT_MS, 15 * 60 * 1000);
});

test("a callback's failure", () => {
  assert.equal(desk.plusCallbackFailure({ kind: "code", hub: HUB, code: "C", edgeHeaders: null }), null);
  assert.deepEqual(desk.plusCallbackFailure({ kind: "denied" }), { kind: "denied" });
  assert.deepEqual(desk.plusCallbackFailure({ kind: "stateMismatch" }), { kind: "stateMismatch" });
  assert.deepEqual(desk.plusCallbackFailure({ kind: "badHub" }), { kind: "badHub" });
  assert.deepEqual(desk.plusCallbackFailure({ kind: "invalid", message: "Nope" }), { kind: "other", message: "Nope" });
  assert.equal(desk.plusCallbackFailure({ kind: "invalid" }).kind, "other");
});
