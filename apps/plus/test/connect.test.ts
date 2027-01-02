import { describe, expect, it } from "vitest";
import { cancelUrl, connectBody, parseConnect, validPublicKey } from "../src/lib/connect";
import { isServerPath, returnPath, safeNext, withNext } from "../src/lib/next";

const challenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM";
const point = new Uint8Array(65);
point[0] = 4;
point.fill(9, 1);
const b64 = btoa(String.fromCharCode(...point));
const b64url = b64.replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");

function q(over: Record<string, string | null> = {}): string {
  const base: Record<string, string> = { client: "ios", device: "Alex’s iPhone", redirect_uri: "postern://plus-callback", code_challenge: challenge, public_key: b64url, state: "st4te", lang: "de" };
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries({ ...base, ...over })) if (v !== null) p.set(k, v);
  return `?${p}`;
}

describe("app connect parameters", () => {
  it("accepts a complete request", () => {
    const r = parseConnect(q());
    expect(r.ok).toBe(true);
    if (!r.ok) return;
    expect(r.params).toMatchObject({ client: "ios", device: "Alex’s iPhone", redirectUri: "postern://plus-callback", state: "st4te", lang: "de" });
    expect(connectBody(r.params)).toEqual({ client: "ios", device: "Alex’s iPhone", redirectUri: "postern://plus-callback", codeChallenge: challenge, publicKey: b64url, state: "st4te" });
  });

  it("accepts the device key in base64 too, and none at all", () => {
    expect(validPublicKey(b64)).toBe(true);
    expect(validPublicKey(b64url)).toBe(true);
    expect(validPublicKey(btoa("short"))).toBe(false);
    expect(parseConnect(q({ public_key: null })).ok).toBe(true);
  });

  it("never redirects to a web page", () => {
    for (const uri of ["https://evil.example/cb", "javascript:alert(1)", "", null]) {
      const r = parseConnect(q({ redirect_uri: uri }));
      expect(r).toEqual({ ok: false, problem: "redirect_uri", cancelUrl: null });
    }
  });

  it("tells the app about a bad request through its own redirect", () => {
    const r = parseConnect(q({ code_challenge: "short" }));
    expect(r).toMatchObject({ ok: false, problem: "code_challenge" });
    if (r.ok) return;
    expect(r.cancelUrl).toBe("postern://plus-callback?error=invalid_request&state=st4te");
    expect(parseConnect(q({ client: "toaster" }))).toMatchObject({ ok: false, problem: "client" });
    expect(parseConnect(q({ public_key: "!!!" }))).toMatchObject({ ok: false, problem: "public_key" });
    expect(parseConnect(q({ state: null }))).toMatchObject({ ok: false, problem: "state", cancelUrl: null });
  });

  it("cancels with access_denied and the state", () => {
    expect(cancelUrl("postern://plus-callback", "a b&c")).toBe("postern://plus-callback?error=access_denied&state=a+b%26c");
    expect(cancelUrl("postern://plus-callback?x=1", "s")).toBe("postern://plus-callback?x=1&error=access_denied&state=s");
  });

  it("strips control characters from the device name", () => {
    const r = parseConnect(q({ device: "Mac\u0000\u0007 mini\n" }));
    expect(r.ok && r.params.device).toBe("Mac mini");
  });
});

describe("next and return paths", () => {
  it("only follows paths on this site", () => {
    expect(safeNext("/app/connect?x=1")).toBe("/app/connect?x=1");
    for (const bad of ["//evil.example", "https://evil.example", "/\\evil.example", "javascript:alert(1)", "/a\u0000b"]) expect(safeNext(bad)).toBe("/");
    for (const bad of ["/.//evil.example", "/a/..//evil.example", "/./\\evil.example"]) expect(safeNext(bad)).toBe("/");
    expect(isServerPath("/oauth/authorize?client_id=x")).toBe(true);
    expect(isServerPath("/app/connect")).toBe(false);
    expect(withNext("/signin", "/plan")).toBe("/signin?next=%2Fplan");
    expect(withNext("/signin", "/")).toBe("/signin");
    expect(returnPath("/billing?checkout=success", "https://plus.posternmail.app", "/billing")).toBe("/billing?checkout=success");
    expect(returnPath("https://evil.example/billing", "https://plus.posternmail.app", "/billing")).toBe("/billing");
  });
});
