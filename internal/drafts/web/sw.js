"use strict";
// Shows what waits as a notification on this device, and opens it on the page.
// It keeps nothing, answers nothing and decides nothing.

const VERSION = "PAGE_VERSION";
const ITEM = /^[dv]-[A-Za-z0-9_.-]{1,110}$/, TOKEN = /^[A-Z2-7]{20,40}$/;
const words = (text, most) => (typeof text === "string" ? text.slice(0, most) : "");

// Only these fields are read, whatever else a push says.
function read(data) {
  let said = {};
  try { said = data.json() || {}; } catch { /* shown without words below */ }
  return { id: ITEM.test(said.id) ? said.id : "", token: TOKEN.test(said.token) ? said.token : "", title: words(said.title, 200) || "Something is waiting for you", body: words(said.body, 400) };
}

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("push", (e) => {
  const { id, token, title, body } = read(e.data);
  e.waitUntil(self.registration.showNotification(title, { body, tag: id || token || "desk", renotify: true, icon: "/icon-192.png", data: { id, token } }).then(() => shown(token)));
});

// Signed out, this is refused; then opening the notification counts instead.
const shown = (token) => token && fetch("/api/push/seen", { method: "POST", headers: { "Content-Type": "application/json", "X-Page": VERSION }, body: JSON.stringify({ token, opened: false }) }).catch(() => {});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const { id = "", token = "" } = e.notification.data || {};
  e.waitUntil((async () => {
    const pages = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    const page = pages.find((c) => new URL(c.url).pathname === "/");
    if (page) {
      try {
        const there = await page.focus();
        there.postMessage({ open: id, token });
        return;
      } catch { /* it cannot be brought forward: a new one opens */ }
    }
    await self.clients.openWindow("/#" + id + (token && "~" + token));
  })());
});

// The page says which of the notifications shown are about something settled.
self.addEventListener("message", (e) => {
  const settled = Array.isArray(e.data?.settled) ? e.data.settled : [];
  e.waitUntil(self.registration.getNotifications().then((all) => all.filter((n) => settled.includes(n.tag)).forEach((n) => n.close())));
});
