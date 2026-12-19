/* Postern service worker: offline app shell + Web Push notifications.
 * - Navigations: network first, fall back to the cached shell (index.html).
 * - /assets/* (hashed, immutable): cache first.
 * - /api/*: never cached here (the app keeps its own IndexedDB copy).
 */
const VERSION = "mc-shell-v2";
// This browser's settings the page hands over (features/notify.tsx), kept across updates.
const PREFS = "mc-prefs";
const PREFS_URL = "/__postern-prefs";
const SHELL = ["/", "/index.html", "/theme-boot.js", "/manifest.webmanifest", "/favicon.svg", "/icons/icon-192.png", "/icons/icon.svg"];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(VERSION)
      .then((c) => c.addAll(SHELL).catch(() => undefined))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== VERSION && k !== PREFS).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin || url.pathname.startsWith("/api/")) return;

  if (req.mode === "navigate") {
    event.respondWith(
      fetch(req)
        .then((res) => {
          const copy = res.clone();
          if (res.ok) caches.open(VERSION).then((c) => c.put("/index.html", copy));
          return res;
        })
        .catch(() => caches.match("/index.html").then((r) => r || caches.match("/"))),
    );
    return;
  }

  if (url.pathname.startsWith("/assets/") || SHELL.includes(url.pathname)) {
    event.respondWith(
      caches.match(req).then(
        (hit) =>
          hit ||
          fetch(req).then((res) => {
            if (res.ok) {
              const copy = res.clone();
              caches.open(VERSION).then((c) => c.put(req, copy));
            }
            return res;
          }),
      ),
    );
  }
});

// Only when a push carries no title (the Hub writes its titles in the user's language), and the
// action buttons: the browser's language decides, as the app has no catalog here.
const GERMAN = /^de\b/i.test((self.navigator && self.navigator.language) || "");
const NEW_MAIL = GERMAN ? "Neue E-Mail" : "New mail";
const ACTIONS = GERMAN
  ? [
      { action: "archive", title: "Archivieren" },
      { action: "read", title: "Als gelesen markieren" },
      { action: "reply", title: "Antworten" },
    ]
  : [
      { action: "archive", title: "Archive" },
      { action: "read", title: "Mark as read" },
      { action: "reply", title: "Reply" },
    ];

function readPrefs() {
  return caches
    .open(PREFS)
    .then((c) => c.match(PREFS_URL))
    .then((r) => (r ? r.json() : {}))
    .catch(() => ({}));
}

// The page tells the worker this device's settings: Sound off makes pushes silent.
self.addEventListener("message", (event) => {
  const d = event.data;
  if (!d || d.type !== "prefs" || typeof d.sound !== "boolean") return;
  event.waitUntil(
    caches
      .open(PREFS)
      .then((c) => c.put(PREFS_URL, new Response(JSON.stringify({ sound: d.sound }), { headers: { "Content-Type": "application/json" } })))
      .catch(() => undefined),
  );
});

/** Same order as the page (src/lib/notifyRules.ts notificationTag): one per message; one for the summary. */
function tagOf(n) {
  if (n.count) return "summary";
  return n.messageIdHeader || n.messageId || n.id;
}

self.addEventListener("push", (event) => {
  let data = {};
  try {
    data = event.data ? event.data.json() : {};
  } catch {
    data = { notification: { title: NEW_MAIL, body: event.data ? event.data.text() : "" } };
  }
  const n = data.notification || {};
  const summary = !!n.count && !n.threadId;
  event.waitUntil(
    Promise.all([self.clients.matchAll({ type: "window", includeUncontrolled: true }), readPrefs()]).then(([clients, prefs]) => {
      // A visible tab already shows an in-app toast.
      if (clients.some((c) => c.visibilityState === "visible")) return undefined;
      const options = {
        body: n.body || "",
        // The mailbox's "None" and this device's Sound off are silent. A worker can't play the
        // bundled sounds: the browser's own sound stands in for them.
        silent: prefs.sound === false || n.sound === "none",
        // Same tag as the page's own notification (features/notify.tsx), so the two replace
        // each other instead of showing the same mail twice. Never per conversation: a newer
        // mail must not replace an older one of the same thread.
        tag: tagOf(n),
        renotify: false,
        icon: "/icons/icon-192.png",
        badge: "/icons/icon-192.png",
        data: { threadId: n.threadId, messageIdHeader: n.messageIdHeader, messageId: n.messageId, summary },
      };
      // Archive, Mark as read and Reply for a mail of this Hub (not the summary or reminders).
      if (!summary && n.threadId && (!n.kind || n.kind === "mail")) options.actions = ACTIONS;
      return self.registration.showNotification(n.title || NEW_MAIL, options);
    }),
  );
});

/**
 * Runs a command on the Hub from the worker. The page signs in with a cookie, which a
 * same-origin request from here carries too; the X-MC-Client header is what the Hub asks of
 * every change (CSRF). Resolves true when the Hub took it.
 */
function runCommand(command) {
  const id = self.crypto && self.crypto.randomUUID ? self.crypto.randomUUID() : String(Date.now()) + Math.random().toString(16).slice(2);
  return fetch("/api/v1/commands", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", Accept: "application/json", "X-MC-Client": "web" },
    body: JSON.stringify({ commands: [Object.assign({ id }, command)] }),
  })
    .then((res) => (res.ok ? res.json() : null))
    .then((body) => {
      const r = body && Array.isArray(body.results) ? body.results[0] : null;
      return !!(r ? r.ok : body);
    })
    .catch(() => false);
}

function focusOrOpen(message, target) {
  return self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((clients) => {
    const client = clients.find((c) => new URL(c.url).origin === self.location.origin);
    if (client) {
      client.postMessage(message);
      return client.focus();
    }
    return self.clients.openWindow(target);
  });
}

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const data = event.notification.data || {};
  const threadId = data.threadId;
  const target = threadId ? `/mail/inbox/${encodeURIComponent(threadId)}` : "/mail/inbox";
  const open = () =>
    data.summary || !threadId
      ? focusOrOpen({ type: "open-inbox" }, "/mail/inbox")
      : // The page resolves messageIdHeader to its own thread (GET /threads/lookup) when present.
        focusOrOpen({ type: "open-thread", threadId, messageIdHeader: data.messageIdHeader }, target);
  const action = event.action;
  if ((action === "archive" || action === "read") && threadId) {
    const command =
      action === "archive"
        ? { type: "thread.archive", threadIds: [threadId] }
        : data.messageId
          ? { type: "message.markRead", messageIds: [data.messageId], read: true }
          : { type: "thread.markRead", threadIds: [threadId], read: true };
    // Signed out, locked, or the Hub away: open the conversation instead, so nothing is lost.
    event.waitUntil(runCommand(command).then((ok) => (ok ? undefined : open())));
    return;
  }
  if (action === "reply" && threadId) {
    const reply = data.messageId ? `?reply=${encodeURIComponent(data.messageId)}` : "?reply=";
    event.waitUntil(focusOrOpen({ type: "reply", threadId, messageId: data.messageId }, target + reply));
    return;
  }
  event.waitUntil(open());
});
