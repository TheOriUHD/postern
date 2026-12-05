// Unit tests for the pure helpers in src/main/policy.ts (Node strips the types).
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  badgeLabel,
  clampBadge,
  classifyNetError,
  isAllowedExternal,
  isLocalHost,
  looksLikeHubInfo,
  mailtoFromArgv,
  normalizeHubUrl,
  sameOrigin,
  sanitizeNotification,
} from "../src/main/policy.ts";

test("normalizeHubUrl picks a scheme and keeps only the origin", () => {
  assert.deepEqual(normalizeHubUrl("mail.example.com"), { ok: true, url: "https://mail.example.com", insecure: false, local: false });
  assert.deepEqual(normalizeHubUrl("localhost:8080"), { ok: true, url: "http://localhost:8080", insecure: false, local: true });
  assert.deepEqual(normalizeHubUrl("192.168.1.20:8080/mail?x=1#y"), { ok: true, url: "http://192.168.1.20:8080", insecure: true, local: true });
  assert.deepEqual(normalizeHubUrl("nas:8080"), { ok: true, url: "http://nas:8080", insecure: true, local: true });
  assert.deepEqual(normalizeHubUrl("hub.tail1234.ts.net"), { ok: true, url: "https://hub.tail1234.ts.net", insecure: false, local: true });
  assert.equal(normalizeHubUrl("http://100.101.102.103:8080").ok && normalizeHubUrl("http://100.101.102.103:8080").insecure, false);
  assert.equal(normalizeHubUrl("HTTPS://Mail.Example.com/").ok && normalizeHubUrl("HTTPS://Mail.Example.com/").url, "https://mail.example.com");
  assert.equal(normalizeHubUrl("http://mail.example.com").ok && normalizeHubUrl("http://mail.example.com").insecure, true);
});

test("normalizeHubUrl rejects junk", () => {
  for (const bad of ["", "   ", "a b", "ftp://x.org", "https://user:pw@x.org", "javascript:alert(1)", "http://"]) {
    assert.equal(normalizeHubUrl(bad).ok, false, bad);
  }
});

test("isLocalHost", () => {
  for (const h of ["localhost", "127.0.0.1", "10.0.0.5", "172.20.1.1", "192.168.0.2", "[::1]", "nas", "box.local", "fd12::1"]) assert.ok(isLocalHost(h), h);
  for (const h of ["example.com", "8.8.8.8", "172.32.0.1", "fcbarcelona.com"]) assert.ok(!isLocalHost(h), h);
});

test("classifyNetError", () => {
  assert.equal(classifyNetError("net::ERR_CERT_AUTHORITY_INVALID"), "certificate");
  assert.equal(classifyNetError("TypeError: net::ERR_NAME_NOT_RESOLVED"), "dns");
  assert.equal(classifyNetError("net::ERR_CONNECTION_REFUSED"), "unreachable");
  assert.equal(classifyNetError("TimeoutError: The operation was aborted due to timeout"), "timeout");
  assert.equal(classifyNetError("net::ERR_INTERNET_DISCONNECTED"), "offline");
  assert.equal(classifyNetError(-202), "certificate");
  assert.equal(classifyNetError(-105), "dns");
  assert.equal(classifyNetError(-102), "unreachable");
  assert.equal(classifyNetError(-7), "timeout");
  assert.equal(classifyNetError("Error: net::ERR_UNSAFE_PORT"), "blocked_port");
  assert.equal(classifyNetError(-312), "blocked_port");
  assert.equal(classifyNetError("weird"), "unknown");
});

test("external links: only http, https and mailto", () => {
  for (const u of ["https://x.org", "http://x.org/a", "mailto:a@b.c"]) assert.ok(isAllowedExternal(u), u);
  for (const u of ["file:///etc/passwd", "javascript:alert(1)", "smb://share", "ms-settings:", "x"]) assert.ok(!isAllowedExternal(u), u);
});

test("sameOrigin", () => {
  assert.ok(sameOrigin("https://hub.example.com/mail/inbox", "https://hub.example.com"));
  assert.ok(!sameOrigin("https://hub.example.com.evil.org/", "https://hub.example.com"));
  assert.ok(!sameOrigin("http://hub.example.com/", "https://hub.example.com"));
  assert.ok(!sameOrigin("https://hub.example.com/", null));
});

test("mailtoFromArgv", () => {
  assert.equal(mailtoFromArgv(["/app", "--flag", "mailto:a@b.c?subject=x"]), "mailto:a@b.c?subject=x");
  assert.equal(mailtoFromArgv(["/app", "--flag"]), undefined);
});

test("badges", () => {
  assert.equal(clampBadge(3.7), 3);
  assert.equal(clampBadge(-1), 0);
  assert.equal(clampBadge("5"), 0);
  assert.equal(clampBadge(Infinity), 0);
  assert.equal(badgeLabel(120), "99+");
});

test("sanitizeNotification", () => {
  assert.equal(sanitizeNotification(null), null);
  assert.equal(sanitizeNotification({ id: 1, title: "t", body: "b" }), null);
  const n = sanitizeNotification({ id: "n1", title: "x".repeat(400), body: "b", threadId: "thr_1", silent: true, extra: 1 });
  assert.equal(n.title.length, 256);
  assert.deepEqual({ ...n, title: "" }, { id: "n1", title: "", body: "b", threadId: "thr_1", silent: true });
});

test("looksLikeHubInfo", () => {
  assert.ok(looksLikeHubInfo({ name: "H", version: "1", apiVersion: 1, capabilities: [], setupRequired: false }));
  assert.ok(!looksLikeHubInfo({ name: "H", version: "1" }));
  assert.ok(!looksLikeHubInfo("<html>"));
});
