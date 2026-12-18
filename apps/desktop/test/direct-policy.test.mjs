// Unit tests for the direct mode helpers in src/main/direct-policy.ts (Node strips the types).
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { test } from "node:test";
import {
  appLoginUrl,
  createPkce,
  decodeEdgeHeaders,
  desktopDeviceName,
  edgeHeadersFor,
  engineEnv,
  hubIdFor,
  isAccessLoginUrl,
  isAccessPath,
  isAccessRedirect,
  isAuthRedirect,
  isGatewayRedirect,
  localAuthUrl,
  parseAuthRedirect,
  parseEngineLine,
  pkceChallenge,
  portOf,
  redactEngineLine,
  restartDelay,
  usableEdgeHeaders,
  validEdgeHeaders,
} from "../src/main/direct-policy.ts";

const CF = { "CF-Access-Client-Id": "abc.access", "CF-Access-Client-Secret": "s3cr3t" };
// What the Hub sends (hub/internal/edge.Encode): base64url(JSON) without padding.
const encode = (h) => Buffer.from(JSON.stringify(h)).toString("base64url");

test("PKCE S256: verifier shape and challenge", () => {
  const p = createPkce();
  assert.match(p.verifier, /^[A-Za-z0-9_-]{43}$/);
  assert.match(p.state, /^[A-Za-z0-9_-]{22}$/);
  const expected = createHash("sha256").update(p.verifier).digest("base64url");
  assert.equal(p.challenge, expected);
  assert.notEqual(createPkce().verifier, p.verifier);
  // RFC 7636 appendix B test vector
  assert.equal(pkceChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"), "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM");
});

test("app-login URL carries the PKCE request", () => {
  const u = new URL(appLoginUrl("https://hub.example.com/", { state: "S", challenge: "C", deviceName: "Postern on Ada's Mac" }));
  assert.equal(u.origin + u.pathname, "https://hub.example.com/app-login");
  assert.equal(u.searchParams.get("redirect_uri"), "postern://auth");
  assert.equal(u.searchParams.get("state"), "S");
  assert.equal(u.searchParams.get("code_challenge"), "C");
  assert.equal(u.searchParams.get("code_challenge_method"), "S256");
  assert.equal(u.searchParams.get("client"), "desktop");
  assert.equal(u.searchParams.get("device_name"), "Postern on Ada's Mac");
  assert.equal(u.searchParams.get("device_key"), null, "no device key, no parameter");
  const withKey = new URL(appLoginUrl("https://hub.example.com", { state: "S", challenge: "C", deviceName: "x", deviceKey: "BAb-_x" }));
  assert.equal(withKey.searchParams.get("device_key"), "BAb-_x");
});

test("auth redirect parsing checks the state", () => {
  assert.ok(isAuthRedirect("postern://auth?code=x&state=y"));
  assert.ok(isAuthRedirect("POSTERN://auth?code=x"));
  assert.ok(isAuthRedirect("MAILCLIENT://auth?code=x"), "legacy scheme from before the rename");
  assert.deepEqual(parseAuthRedirect("mailclient://auth?code=abc&state=s1", "s1"), { ok: true, code: "abc" });
  assert.ok(!isAuthRedirect("postern://pair?code=x"));
  assert.ok(!isAuthRedirect("postern://authority"));
  assert.ok(!isAuthRedirect("https://evil.example/postern://auth"));
  assert.deepEqual(parseAuthRedirect("postern://auth?code=abc&state=s1", "s1"), { ok: true, code: "abc" });
  assert.deepEqual(parseAuthRedirect("postern://auth?code=abc&state=s2", "s1"), { ok: false, error: "state_mismatch" });
  assert.deepEqual(parseAuthRedirect("postern://auth?error=access_denied&state=s1", "s1"), { ok: false, error: "access_denied", message: "access_denied" });
  assert.deepEqual(parseAuthRedirect("postern://auth?state=s1", "s1"), { ok: false, error: "invalid" });
  assert.deepEqual(parseAuthRedirect("https://hub/app-login", "s1"), { ok: false, error: "invalid" });
});

test("engine stdout protocol", () => {
  assert.deepEqual(parseEngineLine('{"event":"ready","url":"http://127.0.0.1:52011","token":"t0k"}'), { event: "ready", url: "http://127.0.0.1:52011", token: "t0k" });
  assert.deepEqual(parseEngineLine('  {"event":"ready","url":"http://localhost:9/","token":"t"}\n'), { event: "ready", url: "http://localhost:9", token: "t" });
  assert.deepEqual(parseEngineLine('{"event":"signedOut"}'), { event: "signedOut" });
  // Not loopback, not http, no port, no token, or just a log line: ignored.
  assert.equal(parseEngineLine('{"event":"ready","url":"http://10.0.0.2:5000","token":"t"}'), null);
  assert.equal(parseEngineLine('{"event":"ready","url":"https://127.0.0.1:5000","token":"t"}'), null);
  assert.equal(parseEngineLine('{"event":"ready","url":"http://127.0.0.1","token":"t"}'), null);
  assert.equal(parseEngineLine('{"event":"ready","url":"http://127.0.0.1:1"}'), null);
  assert.equal(parseEngineLine('{"level":"info","msg":"syncing"}'), null);
  assert.equal(parseEngineLine("starting engine"), null);
  assert.equal(parseEngineLine("{not json"), null);
});

test("local auth URL and redaction", () => {
  assert.equal(localAuthUrl("http://127.0.0.1:5000", "a+b/c"), "http://127.0.0.1:5000/api/v1/auth/local?token=a%2Bb%2Fc");
  assert.equal(redactEngineLine('{"event":"ready","url":"http://127.0.0.1:1","token":"secret"}'), '{"event":"ready","url":"http://127.0.0.1:1","token":"…"}');
  assert.equal(portOf("http://127.0.0.1:52011"), 52011);
  assert.equal(portOf("nope"), 0);
});

test("hub ids are stable and filesystem-safe", () => {
  const a = hubIdFor("https://Mail.Example.com/");
  assert.equal(a, hubIdFor("https://mail.example.com"));
  assert.match(a, /^mail\.example\.com-[0-9a-f]{8}$/);
  assert.match(hubIdFor("http://127.0.0.1:8080"), /^127\.0\.0\.1-8080-[0-9a-f]{8}$/);
  assert.notEqual(hubIdFor("http://127.0.0.1:8080"), hubIdFor("http://127.0.0.1:8081"));
  assert.match(hubIdFor("http://[::1]:8080"), /^[A-Za-z0-9._-]+$/);
});

test("restart backoff", () => {
  assert.deepEqual([0, 1, 2, 3, 4, 5, 6].map((n) => restartDelay(n)), [1000, 2000, 4000, 8000, 16000, 30000, 30000]);
  assert.equal(restartDelay(2, 100), 400);
});

test("device names", () => {
  assert.equal(desktopDeviceName("darwin", "Adas-MacBook-Pro.local"), "Postern on Adas-MacBook-Pro");
  assert.equal(desktopDeviceName("win32", ""), "Postern on Windows");
});

test("auth redirect carries the gateway headers (edge)", () => {
  const edge = encode(CF);
  assert.deepEqual(parseAuthRedirect(`postern://auth?code=abc&state=s1&edge=${edge}`, "s1"), { ok: true, code: "abc", edgeHeaders: CF });
  // Padding and surrounding whitespace are tolerated, like the Hub's decoder.
  assert.deepEqual(parseAuthRedirect(`postern://auth?code=abc&state=s1&edge=${edge}%3D%3D`, "s1"), { ok: true, code: "abc", edgeHeaders: CF });
  // Absent, empty or invalid: no headers (the code is still usable).
  for (const bad of ["", "!!!", encode({}), encode({ Cookie: "x=1" }), encode(["a"]), encode({ "X-A": 1 }), Buffer.from("{nope").toString("base64url")]) {
    assert.deepEqual(parseAuthRedirect(`postern://auth?code=abc&state=s1&edge=${bad}`, "s1"), { ok: true, code: "abc" }, bad);
  }
  // State is still checked first; an error still wins.
  assert.deepEqual(parseAuthRedirect(`postern://auth?code=abc&state=s2&edge=${edge}`, "s1"), { ok: false, error: "state_mismatch" });
  assert.deepEqual(parseAuthRedirect(`postern://auth?error=access_denied&state=s1&edge=${edge}`, "s1"), { ok: false, error: "access_denied", message: "access_denied" });
});

test("gateway header validation mirrors the Hub's", () => {
  assert.ok(validEdgeHeaders(CF));
  assert.ok(validEdgeHeaders({}));
  assert.equal(decodeEdgeHeaders(encode(CF))?.["CF-Access-Client-Secret"], "s3cr3t");
  assert.equal(decodeEdgeHeaders(null), null);
  assert.equal(decodeEdgeHeaders(encode({})), null);
  for (const bad of [
    null,
    "x",
    [],
    { Authorization: "Bearer x" },
    { "sec-fetch-mode": "cors" },
    { "Proxy-Authorization": "x" },
    { "Bad Name": "x" },
    { "X-A": "" },
    { "X-A": "line\nbreak" },
    { "X-A": "é" },
    { a: "1", b: "2", c: "3", d: "4", e: "5" },
    { "X-A": "x".repeat(1025) },
  ]) {
    assert.ok(!validEdgeHeaders(bad), JSON.stringify(bad));
  }
  assert.equal(usableEdgeHeaders({}), null);
  assert.equal(usableEdgeHeaders({ Cookie: "a" }), null);
  assert.deepEqual(usableEdgeHeaders(CF), CF);
});

test("Cloudflare Access sign-in pages", () => {
  for (const ok of [
    "https://exampleteam.cloudflareaccess.com/cdn-cgi/access/login/mail.example.com?kid=1&redirect_url=%2Fapp-login",
    "https://my-team.cloudflareaccess.com/cdn-cgi/access/verify-code/mail.example.com",
    "https://TEAM.CloudflareAccess.com/",
  ]) {
    assert.ok(isAccessLoginUrl(ok), ok);
  }
  for (const bad of [
    "http://team.cloudflareaccess.com/cdn-cgi/access/login/x", // never in the clear
    "https://cloudflareaccess.com/", // no team
    "https://team.cloudflareaccess.com.evil.example/", // look-alike
    "https://cloudflareaccess.com.evil.example/",
    "https://teamcloudflareaccess.com/",
    "https://team.cloudflareaccess.co/",
    "https://evil.example/team.cloudflareaccess.com",
    "https://evil.example/?u=https://team.cloudflareaccess.com/",
    "https://a.b.cloudflareaccess.com/", // team domains are one label
    "https://team.cloudflareaccess.com:8443/", // default port only
    "https://-team.cloudflareaccess.com/",
    "wss://team.cloudflareaccess.com/",
    "javascript:alert(1)//.cloudflareaccess.com",
    "not a url",
  ]) {
    assert.ok(!isAccessLoginUrl(bad), bad);
  }
  assert.ok(isAccessPath("https://mail.example.com/cdn-cgi/access/authorized?token=x"));
  assert.ok(!isAccessPath("https://mail.example.com/app-login"));
});

test("gateway redirects", () => {
  const login = "https://exampleteam.cloudflareaccess.com/cdn-cgi/access/login/mail.example.com?kid=1";
  // Cloudflare Access asks for a sign-in.
  assert.ok(isAccessRedirect("https://mail.example.com/api/v1/info", login));
  assert.ok(isAccessRedirect("https://mail.example.com/api/v1/info", "/cdn-cgi/access/login?x=1"));
  // The Hub (or a proxy) moving elsewhere is not Access.
  assert.ok(!isAccessRedirect("http://mail.example.com/api/v1/info", "https://mail.example.com/api/v1/info"));
  assert.ok(!isAccessRedirect("https://mail.example.com/api/v1/info", "https://other.example.com/cdn-cgi/access/login"));
  assert.ok(!isAccessRedirect("https://mail.example.com/api/v1/info", "https://team.cloudflareaccess.com.evil.example/"));
  // core's isGatewayRedirect: any other host, or Access' own paths.
  assert.ok(isGatewayRedirect("https://mail.example.com/api/v1/auth/app-token", 302, login));
  assert.ok(isGatewayRedirect("https://mail.example.com/x", 302, "/cdn-cgi/access/login"));
  assert.ok(!isGatewayRedirect("https://mail.example.com/x", 302, "/y"));
  assert.ok(!isGatewayRedirect("https://mail.example.com/x", 200, login));
  assert.ok(!isGatewayRedirect("https://mail.example.com/x", 302, null));
});

test("gateway headers only go to the Hub's own host, over TLS", () => {
  const hub = "https://mail.example.com";
  assert.deepEqual(edgeHeadersFor("https://mail.example.com/api/v1/info", hub, CF), CF);
  assert.deepEqual(edgeHeadersFor("wss://mail.example.com/api/v1/ws", hub, CF), CF);
  assert.deepEqual(edgeHeadersFor("https://MAIL.example.com:443/x", hub, CF), CF);
  for (const other of [
    "http://mail.example.com/x",
    "ws://mail.example.com/x",
    "https://mail.example.com:8443/x",
    "https://mail.example.com.evil.example/x",
    "https://exampleteam.cloudflareaccess.com/cdn-cgi/access/login/mail.example.com",
    "https://evil.example/https://mail.example.com",
  ]) {
    assert.equal(edgeHeadersFor(other, hub, CF), null, other);
  }
  assert.equal(edgeHeadersFor("http://hub.lan:8080/x", "http://hub.lan:8080", CF), null, "never to a plain-HTTP Hub");
  assert.equal(edgeHeadersFor("https://mail.example.com/x", hub, null), null);
  assert.equal(edgeHeadersFor("https://mail.example.com/x", hub, {}), null);
  assert.equal(edgeHeadersFor("https://mail.example.com/x", null, CF), null);
});

test("engine environment: token and gateway headers, never on argv", () => {
  const env = engineEnv({ PATH: "/bin", POSTERN_HUB_EDGE_HEADERS: '{"X-Stray":"1"}' }, { EXTRA: "1" }, "tok_device", CF);
  assert.equal(env.PATH, "/bin");
  assert.equal(env.EXTRA, "1");
  assert.equal(env.POSTERN_HUB_TOKEN, "tok_device");
  assert.equal(env.POSTERN_LOG_FORMAT, "json");
  assert.deepEqual(JSON.parse(env.POSTERN_HUB_EDGE_HEADERS), CF);
  // No gateway: nothing passed on, not even a stray value from the app's own environment or the dev override.
  for (const none of [null, undefined, {}, { Cookie: "x" }]) {
    const e = engineEnv({ POSTERN_HUB_EDGE_HEADERS: '{"X-Stray":"1"}' }, { POSTERN_HUB_EDGE_HEADERS: '{"X-B":"2"}' }, "t", none);
    assert.ok(!("POSTERN_HUB_EDGE_HEADERS" in e), JSON.stringify(none));
  }
  // Legacy (pre-Postern) names from the app's environment are dropped too: the engine would read them as a fallback.
  const legacy = engineEnv({ MC_HUB_EDGE_HEADERS: '{"X-Stray":"1"}', MC_HUB_TOKEN: "stale" }, undefined, "t", null);
  assert.ok(!("MC_HUB_EDGE_HEADERS" in legacy) && !("MC_HUB_TOKEN" in legacy));
});

test("engine environment: the account key only when it is one, never a stray one", () => {
  const k = Buffer.alloc(32, 9).toString("base64");
  assert.equal(engineEnv({}, undefined, "t", null, k).POSTERN_ACCOUNT_KEY, k);
  for (const bad of [null, undefined, "", "abc", Buffer.alloc(16).toString("base64"), k.slice(0, -1) + "!"]) {
    const e = engineEnv({ POSTERN_ACCOUNT_KEY: "stray" }, undefined, "t", null, bad);
    assert.ok(!("POSTERN_ACCOUNT_KEY" in e), String(bad));
  }
});
