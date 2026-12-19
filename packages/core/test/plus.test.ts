import { assert, test } from "vitest";

import { ApiError } from "../src/api";
import {
  DEFAULT_PLUS_PORTAL,
  allowedPlusHub,
  isPlusCallback,
  parsePlusCallback,
  plusConnectUrl,
  plusPortalUrl,
  plusSignInUrl,
  plusStepUp,
} from "../src/plus";
import { encodeEdgeHeaders } from "../src/util/edge";

const P = "https://plus.posternmail.app";

test("portal address falls back to the default", () => {
  assert.equal(plusPortalUrl(""), DEFAULT_PLUS_PORTAL);
  assert.equal(plusPortalUrl(undefined), DEFAULT_PLUS_PORTAL);
  assert.equal(plusPortalUrl("http://evil.example"), DEFAULT_PLUS_PORTAL);
  assert.equal(plusPortalUrl("not a url"), DEFAULT_PLUS_PORTAL);
  assert.equal(plusPortalUrl("http://localhost:8790/"), "http://localhost:8790");
  assert.equal(plusPortalUrl("https://plus.staging.example/x"), "https://plus.staging.example");
});

test("connect URL carries the contract's parameters", () => {
  const u = new URL(
    plusConnectUrl({ portal: P, client: "ios", deviceName: "Anna’s iPhone", codeChallenge: "c".repeat(43), state: "s1", publicKey: "BAAA_-", lang: "de" }),
  );
  assert.equal(u.origin + u.pathname, `${P}/app/connect`);
  assert.equal(u.searchParams.get("client"), "ios");
  assert.equal(u.searchParams.get("device"), "Anna’s iPhone");
  assert.equal(u.searchParams.get("redirect_uri"), "postern://plus-callback");
  assert.equal(u.searchParams.get("code_challenge"), "c".repeat(43));
  assert.equal(u.searchParams.get("code_challenge_method"), "S256");
  assert.equal(u.searchParams.get("public_key"), "BAAA_-");
  assert.equal(u.searchParams.get("state"), "s1");
  assert.equal(u.searchParams.get("lang"), "de");
  assert.include(u.search, "redirect_uri=postern%3A%2F%2Fplus-callback");
  const noKey = new URL(plusConnectUrl({ portal: P, client: "web", deviceName: "x", codeChallenge: "c", state: "s", lang: "en" }));
  assert.isNull(noKey.searchParams.get("public_key"));
});

test("sign-in URL", () => {
  assert.equal(plusSignInUrl(P, "en"), `${P}/signin`);
  assert.equal(plusSignInUrl(P, "de"), `${P}/signin?lang=de`);
});

test("only this portal's Hubs are accepted", () => {
  assert.equal(allowedPlusHub("https://abcdefghij.hub.posternmail.app", P), "https://abcdefghij.hub.posternmail.app");
  assert.equal(allowedPlusHub("https://abcdefghij.hub.posternmail.app/", P), "https://abcdefghij.hub.posternmail.app");
  assert.equal(allowedPlusHub("https://ABCDEFGHIJ.hub.posternmail.app", P), "https://abcdefghij.hub.posternmail.app");
  assert.isNull(allowedPlusHub("http://abcdefghij.hub.posternmail.app", P));
  assert.isNull(allowedPlusHub("https://abcdefghij.hub.posternmail.app:8443", P));
  assert.isNull(allowedPlusHub("https://abcdefghij.hub.posternmail.app/x", P));
  assert.isNull(allowedPlusHub("https://abcdefghij.hub.posternmail.app?x=1", P));
  assert.isNull(allowedPlusHub("https://u:p@abcdefghij.hub.posternmail.app", P));
  assert.isNull(allowedPlusHub("https://evil.example", P));
  assert.isNull(allowedPlusHub("https://hub.posternmail.app", P));
  assert.isNull(allowedPlusHub("https://a.b.hub.posternmail.app", P));
  assert.isNull(allowedPlusHub("https://x.hub.posternmail.app.evil.example", P));
  assert.isNull(allowedPlusHub("https://localhost:9000", P));
  assert.isNull(allowedPlusHub("", P));
  assert.isNull(allowedPlusHub("::", P));
  // A development portal on this computer accepts development Hubs on this computer only.
  assert.equal(allowedPlusHub("http://localhost:9101", "http://localhost:8790"), "http://localhost:9101");
  assert.equal(allowedPlusHub("http://127.0.0.1:9101", "http://localhost:8790"), "http://127.0.0.1:9101");
  assert.isNull(allowedPlusHub("https://abcdefghij.hub.posternmail.app", "http://localhost:8790"));
});

test("callback parsing", () => {
  const hub = "https://abcdefghij.hub.posternmail.app";
  const cb = (q: string) => `postern://plus-callback?${q}`;
  assert.isTrue(isPlusCallback(cb("a=1")));
  assert.isTrue(isPlusCallback("POSTERN://plus-callback"));
  assert.isFalse(isPlusCallback("postern://auth?code=x"));
  assert.isFalse(isPlusCallback("postern://plus-callbackx"));

  const edge = encodeEdgeHeaders({ "CF-Access-Client-Id": "id" });
  assert.deepEqual(parsePlusCallback(cb(`hub=${encodeURIComponent(hub)}&code=C&state=S&edge=${edge}`), "S", P), {
    kind: "code",
    hub,
    code: "C",
    edgeHeaders: { "CF-Access-Client-Id": "id" },
  });
  assert.deepEqual(parsePlusCallback(cb(`hub=${encodeURIComponent(hub)}&code=C&state=S`), "S", P), { kind: "code", hub, code: "C", edgeHeaders: null });
  assert.deepEqual(parsePlusCallback(cb(`hub=${encodeURIComponent(hub)}&code=C&state=T`), "S", P), { kind: "stateMismatch" });
  assert.deepEqual(parsePlusCallback(cb(`hub=${encodeURIComponent(hub)}&code=C`), "S", P), { kind: "stateMismatch" });
  assert.deepEqual(parsePlusCallback(cb(`hub=${encodeURIComponent(hub)}&code=C&state=`), "", P), { kind: "stateMismatch" });
  assert.deepEqual(parsePlusCallback(cb("error=access_denied&state=S"), "S", P), { kind: "denied" });
  assert.deepEqual(parsePlusCallback(cb("error=server_error&error_description=Nope&state=S"), "S", P), { kind: "invalid", message: "Nope" });
  assert.deepEqual(parsePlusCallback(cb(`hub=${encodeURIComponent(hub)}&state=S`), "S", P), { kind: "invalid" });
  assert.deepEqual(parsePlusCallback(cb("hub=https%3A%2F%2Fevil.example&code=C&state=S"), "S", P), { kind: "badHub" });
  assert.deepEqual(parsePlusCallback(cb("code=C&state=S"), "S", P), { kind: "badHub" });
  assert.deepEqual(parsePlusCallback("postern://auth?code=C&state=S", "S", P), { kind: "invalid" });
});

test("step-up errors", () => {
  assert.deepEqual(plusStepUp(new ApiError(403, "reauth_required", "Enter your password", { password: true })), { password: true, message: "Enter your password" });
  assert.deepEqual(plusStepUp(new ApiError(403, "reauth_required", "Sign in again", { password: false })), { password: false, message: "Sign in again" });
  assert.isNull(plusStepUp(new ApiError(403, "forbidden", "No")));
  assert.isNull(plusStepUp(new Error("x")));
});
