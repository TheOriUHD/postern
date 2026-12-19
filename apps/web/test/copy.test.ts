import { ApiError } from "@postern/core";
import { describe, expect, it } from "vitest";
import { formatLag, mailboxStatusText } from "../src/features/settings/mailboxStatus";
import { SETTINGS_SECTIONS } from "../src/features/settings/sections";
import { errorText, isChunkLoadError, readable } from "../src/lib/errors";
import { englishLocaleFor, formatCount, getLocale, inSentence, plural } from "../src/lib/i18n";
import { notificationSound, notificationTag, notifyChannel, windowTitle } from "../src/lib/notifyRules";
import { SHORTCUTS } from "../src/lib/shortcuts";

describe("error messages", () => {
  it("never shows browser or server internals", () => {
    expect(errorText(new ApiError(0, "network", "Failed to fetch"))).toBe("Can't connect right now. Check your connection and try again.");
    expect(errorText(new ApiError(0, "timeout", "The Hub did not answer in time"))).toMatch(/took too long/);
    expect(errorText(new ApiError(500, "internal", "Request failed (500)"))).toBe("Something went wrong on your Hub. Try again in a moment.");
    expect(errorText(new TypeError("Load failed"))).toBe("Something went wrong. Try again.");
    expect(errorText(new Error("imap: read tcp 10.0.0.2:993: i/o timeout"))).toBe("Something went wrong. Try again.");
    expect(errorText("auth_error")).toBe("Something went wrong. Try again.");
  });

  it("keeps a sentence the Hub wrote for people", () => {
    expect(errorText(new ApiError(409, "conflict", "A tag with this name already exists"))).toBe("A tag with this name already exists.");
    expect(errorText(new ApiError(403, "forbidden", "This account has been disabled."))).toBe("This account has been disabled.");
  });

  it("says what to do when the Hub of a device is away", () => {
    expect(errorText(new ApiError(503, "provider_error", "hub unreachable"))).toMatch(/can't be reached/);
  });

  it("uses the caller's fallback for unreadable messages", () => {
    expect(errorText(new Error("x is not a function"), "The rule wasn't saved.")).toBe("The rule wasn't saved.");
    expect(readable("")).toBeNull();
    expect(readable("password too short")).toBe("Password too short.");
  });

  it("recognises a part of the app that failed to download", () => {
    expect(isChunkLoadError(new TypeError("Failed to fetch dynamically imported module: /assets/Composer-abc.js"))).toBe(true);
    expect(isChunkLoadError(new Error("Cannot read properties of undefined"))).toBe(false);
  });
});

describe("numbers and dates in an English interface", () => {
  it("always formats in English, keeping regional habits where they are English", () => {
    expect(englishLocaleFor("de-DE")).toBe("en-GB");
    expect(englishLocaleFor("fr")).toBe("en-GB");
    expect(englishLocaleFor("es-US")).toBe("en-US");
    expect(englishLocaleFor("en-AU")).toBe("en-AU");
    expect(englishLocaleFor("en")).toBe("en-US");
    expect(englishLocaleFor(undefined)).toBe("en-GB");
    expect(getLocale()).toMatch(/^en-/);
  });

  it("writes counts one way and picks singular or plural", () => {
    expect(formatCount(26012)).toBe("26,012");
    expect(plural(1, "{n} conversation", "{n} conversations")).toBe("1 conversation");
    expect(plural(2, "{n} conversation", "{n} conversations")).toBe("2 conversations");
    expect(plural(1200, "matched {n} time", "matched {n} times")).toBe("matched 1,200 times");
  });

  it("makes a date read well inside a sentence", () => {
    expect(inSentence("Yesterday")).toBe("yesterday");
    expect(inSentence("14:32")).toBe("at 14:32");
    expect(inSentence("2:32 PM")).toBe("at 2:32 PM");
    expect(inSentence("Mon")).toBe("on Mon");
    expect(inSentence("26 Nov")).toBe("on 26 Nov");
    expect(inSentence("Tomorrow, 08:00")).toBe("tomorrow, 08:00");
  });
});

describe("announcing new mail", () => {
  const base = { desktop: false, focused: true, visible: true, enabled: true, permitted: true };

  it("desktop app: a system notification whenever the window is not focused, even when it is on screen", () => {
    expect(notifyChannel({ ...base, desktop: true, focused: false, visible: true })).toBe("system");
    expect(notifyChannel({ ...base, desktop: true, focused: false, visible: false })).toBe("system");
    expect(notifyChannel({ ...base, desktop: true, focused: true })).toBe("toast");
  });

  it("browser: unchanged — a system notification only when the tab is hidden", () => {
    expect(notifyChannel({ ...base, focused: false, visible: true })).toBe("toast");
    expect(notifyChannel({ ...base, focused: false, visible: false })).toBe("system");
    expect(notifyChannel({ ...base, visible: false, permitted: false })).toBe("none");
  });

  it("falls back to the in-app notice when notifications are off for the device", () => {
    expect(notifyChannel({ ...base, desktop: true, focused: false, enabled: false })).toBe("toast");
    expect(notifyChannel({ ...base, desktop: true, focused: false, visible: false, enabled: false })).toBe("none");
  });

  it("tags a notification like the service worker does", () => {
    expect(notificationTag({ id: "n1", messageId: "m1", messageIdHeader: "<a@b>" })).toBe("<a@b>");
    // Per message, never per conversation: a newer mail of the thread doesn't replace the older one.
    expect(notificationTag({ id: "n1", messageId: "m1" })).toBe("m1");
    expect(notificationTag({ id: "n1" })).toBe("n1");
    expect(notificationTag({ id: "n2", count: 12 })).toBe("summary");
  });

  it("plays the mailbox's sound unless this device or the mailbox is silent", () => {
    expect(notificationSound(true, "chime")).toBe("chime");
    expect(notificationSound(false, "chime")).toBe("none");
    expect(notificationSound(true, "none")).toBe("none");
    expect(notificationSound(true, "default")).toBe("system");
    expect(notificationSound(true, undefined)).toBe("system");
  });

  it("puts the unread count and the current place in the window title", () => {
    expect(windowTitle({ unread: 3, place: "Sent" })).toBe("(3) Sent · Postern");
    expect(windowTitle({ unread: 0, place: "Inbox" })).toBe("Inbox · Postern");
    expect(windowTitle({ unread: 26012, place: "Settings", count: formatCount })).toBe("(26,012) Settings · Postern");
    expect(windowTitle({ unread: 0 })).toBe("Postern");
  });
});

describe("mailbox status wording", () => {
  const mb = (status: string, statusMessage?: string) => ({ status, statusMessage, backfill: { progress: 0.42, done: false } }) as Parameters<typeof mailboxStatusText>[0];

  it("is a plain sentence; the provider's wording only appears as details", () => {
    const degraded = mailboxStatusText(mb("degraded", "Sync problem: imap: read tcp: i/o timeout"));
    expect(degraded.text).toBe("Having trouble getting new mail. Trying again automatically.");
    expect(degraded.details).toMatch(/i\/o timeout/);
    expect(mailboxStatusText(mb("auth_error")).text).toMatch(/Reconnect/);
    expect(mailboxStatusText(mb("backfilling")).text).toBe("Downloading mail, 42% done");
    expect(mailboxStatusText(mb("live"))).toEqual({ text: "Up to date", tone: "ok" });
  });

  it("writes how far behind a mailbox is in words", () => {
    expect(formatLag(12)).toBe("under a minute");
    expect(formatLag(300)).toBe("5 minutes");
    expect(formatLag(3600)).toBe("1 hour");
    expect(formatLag(86400)).toBe("1 day");
  });
});

describe("one name per thing", () => {
  const labels = [...SHORTCUTS.map((s) => s.label), ...SETTINGS_SECTIONS.map((s) => s.label)];

  it("uses the agreed names in shortcut and settings labels", () => {
    expect(labels).toContain("Move to Trash");
    expect(labels).toContain("Set a follow-up");
    expect(labels).toContain("Keyboard shortcuts");
    expect(SETTINGS_SECTIONS.filter((s) => s.label === "Keyboard shortcuts")).toHaveLength(1);
  });

  it("has no jargon and no lower-case 'trash'", () => {
    for (const l of labels) {
      expect(l, l).not.toMatch(/\b(engine|direct mode|vault|control plane|pairing)\b/i);
      expect(l, l).not.toMatch(/\btrash\b/);
    }
  });
});
