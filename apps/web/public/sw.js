/* Postern service worker: offline app shell + Web Push notifications.
 * - Navigations: network first, fall back to the cached shell (index.html).
 * - /assets/* (hashed, immutable): cache first.
 * - /api/*: never cached here (the app keeps its own IndexedDB copy).
 */
const VERSION = "mc-shell-v2";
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

// This device's Settings → Notifications → Sound, sent by the page (features/notify.tsx). Kept in
// its own cache so it outlives the worker; unknown means sound on (the setting's default).
const PREFS = "mc-prefs";
const SOUND_KEY = "/__prefs/sound";

self.addEventListener("message", (event) => {
  const d = event.data;
  if (d && d.type === "device-sound" && typeof d.sound === "boolean") {
    event.waitUntil(caches.open(PREFS).then((c) => c.put(SOUND_KEY, new Response(d.sound ? "1" : "0"))));
  }
});

function soundOn() {
  return caches
    .open(PREFS)
    .then((c) => c.match(SOUND_KEY))
    .then((r) => (r ? r.text() : "1"))
    .then((v) => v !== "0")
    .catch(() => true);
}

self.addEventListener("push", (event) => {
  let data = {};
  try {
    data = event.data ? event.data.json() : {};
  } catch {
    data = { notification: { title: "New mail", body: event.data ? event.data.text() : "" } };
  }
  const n = data.notification || {};
  event.waitUntil(
    Promise.all([self.clients.matchAll({ type: "window", includeUncontrolled: true }), soundOn()]).then(([clients, sound]) => {
      // A visible tab already shows an in-app toast.
      if (clients.some((c) => c.visibilityState === "visible")) return undefined;
      return self.registration.showNotification(n.title || "New mail", {
        body: n.body || "",
        silent: !sound,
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
