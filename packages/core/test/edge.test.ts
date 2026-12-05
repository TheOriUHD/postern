import { assert, test } from "vitest";

import { ApiClient, ApiError } from "../src/api";
import { decodeEdgeHeaders, encodeEdgeHeaders, isGatewayRedirect, validEdgeHeaders } from "../src/util/edge";

const H = { "CF-Access-Client-Id": "6b58.access", "CF-Access-Client-Secret": "cfast_abc-123" };

test("edge headers round-trip and match the Hub's encoding", () => {
  const enc = encodeEdgeHeaders(H);
  assert.match(enc, /^[A-Za-z0-9_-]+$/);
  assert.deepEqual(decodeEdgeHeaders(enc), H);
  // Same bytes as Go's base64.RawURLEncoding of json.Marshal (sorted keys).
  assert.equal(enc, "eyJDRi1BY2Nlc3MtQ2xpZW50LUlkIjoiNmI1OC5hY2Nlc3MiLCJDRi1BY2Nlc3MtQ2xpZW50LVNlY3JldCI6ImNmYXN0X2FiYy0xMjMifQ");
  assert.equal(encodeEdgeHeaders(null), "");
  assert.equal(decodeEdgeHeaders(""), null);
  assert.equal(decodeEdgeHeaders("%%%"), null);
  assert.equal(decodeEdgeHeaders(encodeEdgeHeaders({ Authorization: "x" })), null);
  assert.equal(validEdgeHeaders({ "Sec-WebSocket-Key": "x" }), false);
  assert.equal(validEdgeHeaders({ "X-A": "line\nbreak" }), false);
});

test("gateway redirects are recognized", () => {
  assert.isTrue(isGatewayRedirect("https://mail.example/api/v1/info", 302, "https://team.cloudflareaccess.com/cdn-cgi/access/login/mail.example"));
  assert.isTrue(isGatewayRedirect("https://mail.example/api/v1/info", 302, "/cdn-cgi/access/login"));
  assert.isFalse(isGatewayRedirect("https://mail.example/api/v1/info", 302, "/mail"));
  assert.isFalse(isGatewayRedirect("https://mail.example/api/v1/info", 200, null));
});

test("ApiClient sends edge headers and reports a gateway block (never unauthorized)", async () => {
  const seen: Record<string, string>[] = [];
  const api = new ApiClient({
    baseUrl: "https://mail.example",
    client: "ios",
    auth: { kind: "bearer", token: "tok" },
    edgeHeaders: H,
    getRetries: 0,
    transport: async (req) => {
      seen.push(req.headers);
      const blocked = req.headers["CF-Access-Client-Secret"] !== H["CF-Access-Client-Secret"];
      return {
        status: 200,
        url: blocked ? "https://team.cloudflareaccess.com/cdn-cgi/access/login/mail.example" : req.url,
        headers: { get: (n: string) => (n.toLowerCase() === "content-type" ? (blocked ? "text/html" : "application/json") : null) },
        json: async () => ({ name: "Hub" }),
        text: async () => "<html>",
        blob: async () => new Blob([]),
      };
    },
  });
  let unauthorized = 0;
  api.events.on("unauthorized", () => unauthorized++);
  const info = await api.info();
  assert.equal(info.name, "Hub");
  assert.equal(seen[0]!["CF-Access-Client-Id"], H["CF-Access-Client-Id"]);
  assert.equal(seen[0]!.Authorization, "Bearer tok");
  api.setEdgeHeaders({ ...H, "CF-Access-Client-Secret": "revoked" });
  const err = await api.info().then(() => null, (e: unknown) => e);
  assert.isTrue(err instanceof ApiError && err.code === "gateway" && err.isNetwork && !err.isTransient, String(err));
  assert.equal(unauthorized, 0);
});
