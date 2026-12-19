import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, NetworkError, onUnauthorized, setFetch } from "../src/lib/api";
import { errorText } from "../src/lib/errors";
import { setLang } from "../src/lib/i18n";

function json(status: number, body: unknown, headers: Record<string, string> = {}): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } });
}

afterEach(() => setLang("en"));

/** The error a request rejects with. */
function fail(p: Promise<unknown>): Promise<ApiError> {
  return p.then(
    () => {
      throw new Error("expected the request to fail");
    },
    (e: ApiError) => e,
  );
}

describe("api client", () => {
  it("sends the CSRF header on every non-GET request and not on GET", async () => {
    const calls: { method: string; headers: Record<string, string> }[] = [];
    setFetch(async (_url, init) => {
      calls.push({ method: init!.method!, headers: init!.headers as Record<string, string> });
      return json(200, {});
    });
    await api.get("/api/session");
    await api.post("/api/signout");
    await api.patch("/api/account", { name: "A" });
    await api.del("/api/account/passkeys/1");
    expect(calls[0]!.headers["X-Postern-Plus"]).toBeUndefined();
    for (const c of calls.slice(1)) expect(c.headers["X-Postern-Plus"]).toBe("1");
    expect(calls[2]!.headers["Content-Type"]).toBe("application/json");
  });

  it("sends the portal language", async () => {
    let lang = "";
    setFetch(async (_u, init) => {
      lang = (init!.headers as Record<string, string>)["Accept-Language"]!;
      return json(200, {});
    });
    setLang("de");
    await api.get("/api/config");
    expect(lang).toBe("de");
  });

  it("maps the service's error format", async () => {
    setFetch(async () => json(400, { error: { code: "code_invalid", message: "Wrong code", details: { attemptsLeft: 2 } } }));
    const e = await fail(api.post("/api/signup/verify", {}));
    expect(e).toBeInstanceOf(ApiError);
    expect(e.code).toBe("code_invalid");
    expect(e.status).toBe(400);
    expect(errorText(e)).toBe("That code isn't right. 2 tries left.");
  });

  it("reads the retry time of a rate limit from details or Retry-After", async () => {
    setFetch(async () => json(429, { error: { code: "rate_limited", message: "slow down", details: { retryAfter: 30 } } }));
    const a = await fail(api.post("/api/signin", {}));
    expect(a.retryAfter).toBe(30);
    expect(errorText(a)).toMatch(/30 seconds/);
    setFetch(async () => new Response("busy", { status: 429, headers: { "Retry-After": "120" } }));
    const b = await fail(api.post("/api/signin", {}));
    expect(b.code).toBe("rate_limited");
    expect(b.retryAfter).toBe(120);
    expect(errorText(b)).toMatch(/2 minutes/);
  });

  it("falls back to the message for unknown codes and translates known ones", async () => {
    setFetch(async () => json(418, { error: { code: "teapot", message: "I'm a teapot" } }));
    expect(errorText(await api.get("/x").catch((x) => x))).toBe("I'm a teapot");
    setFetch(async () => json(402, { error: { code: "card_declined", message: "declined" } }));
    setLang("de");
    const de = errorText(await api.post("/x").catch((x) => x));
    expect(de).not.toBe("declined");
    expect(de).not.toMatch(/card was declined/);
  });

  it("tells listeners about a 401 unless it was expected", async () => {
    const spy = vi.fn();
    const off = onUnauthorized(spy);
    setFetch(async () => json(401, { error: { code: "unauthorized", message: "no" } }));
    await api.get("/api/session", { quiet401: true }).catch(() => undefined);
    expect(spy).not.toHaveBeenCalled();
    await api.get("/api/account").catch(() => undefined);
    expect(spy).toHaveBeenCalledTimes(1);
    off();
  });

  it("turns a failed fetch into a NetworkError with a readable message", async () => {
    setFetch(async () => {
      throw new TypeError("Failed to fetch");
    });
    const e = await fail(api.get("/api/config"));
    expect(e).toBeInstanceOf(NetworkError);
    expect(errorText(e)).not.toMatch(/fetch/i);
  });

  it("returns undefined for 204", async () => {
    setFetch(async () => new Response(null, { status: 204 }));
    expect(await api.del("/api/x")).toBeUndefined();
  });
});
