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

// Only when a push carries no title (the Hub writes its titles in the user's language): the
// browser's language decides, as the app has no catalog here.
const NEW_MAIL = /^de\b/i.test((self.navigator && self.navigator.language) || "") ? "Neue E-Mail" : "New mail";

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

self.addEventListener("push", (event) => {
  let data = {};
  try {
    data = event.data ? event.data.json() : {};
  } catch {
    data = { notification: { title: NEW_MAIL, body: event.data ? event.data.text() : "" } };
  }
  const n = data.notification || {};
  event.waitUntil(
    Promise.all([self.clients.matchAll({ type: "window", includeUncontrolled: true }), readPrefs()]).then(([clients, prefs]) => {
      // A visible tab already shows an in-app toast.
      if (clients.some((c) => c.visibilityState === "visible")) return undefined;
      return self.registration.showNotification(n.title || NEW_MAIL, {
        body: n.body || "",
        silent: prefs.sound === false,
        // Same tag as the page's own notification (features/notify.tsx), so the two replace
        // each other instead of showing the same mail twice.
        tag: n.messageIdHeader || n.threadId || n.id,
        icon: "/icons/icon-192.png",
        badge: "/icons/icon-192.png",
        data: { threadId: n.threadId, messageIdHeader: n.messageIdHeader },
      });
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const data = event.notification.data || {};
  const threadId = data.threadId;
  const target = threadId ? `/mail/inbox/${encodeURIComponent(threadId)}` : "/mail/inbox";
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((clients) => {
      const client = clients.find((c) => new URL(c.url).origin === self.location.origin);
      if (client) {
        // The page resolves messageIdHeader to its own thread (GET /threads/lookup) when present.
        client.postMessage({ type: "open-thread", threadId, messageIdHeader: data.messageIdHeader });
        return client.focus();
      }
      return self.clients.openWindow(target);
    }),
  );
});
