import { createElement, forwardRef } from "react";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fakeHub, offline, type FakeHub } from "./compose-helpers";

/**
 * The composer drawn to a string: no browser, no effects, the editor replaced by a stub.
 * It checks what a window shows for a given session state (fields, warnings, minimized),
 * and that drawing it does not throw. Behaviour over time is covered in compose-session and
 * compose-store.
 */
const env = vi.hoisted(() => ({ hub: null as unknown as { mc: unknown }, sendShortcut: "mod+enter" }));

vi.mock("sonner", () => ({ toast: Object.assign(vi.fn(), { error: vi.fn(), dismiss: vi.fn(), getToasts: vi.fn(() => []) }) }));
vi.mock("../src/app/session", () => ({ useMC: () => env.hub.mc }));
vi.mock("../src/app/hooks", () => ({
  useCollection: (name: string) => new Map((env.hub.mc as { store: { list: (n: string) => Array<{ id: string }> } }).store.list(name).map((e) => [e.id, e])),
  useSorted: (name: string) => (env.hub.mc as { store: { list: (n: string) => unknown[] } }).store.list(name),
  useSettings: () => ({ undoSendSeconds: 10, sendShortcut: env.sendShortcut, aiEnabled: false }),
  useDateFormat: () => ({ future: () => "tomorrow at 08:00" }),
  useHasCapability: () => false,
  useMyEmails: () => [],
  useSingleton: () => null,
}));
vi.mock("../src/app/ui", async (orig) => ({ ...(await orig<typeof import("../src/app/ui")>()), useMailRoute: () => ({ threadId: null, openThread: vi.fn(), closeThread: vi.fn() }) }));
vi.mock("../src/features/mailboxes/extras", () => ({
  useAskForExtra: () => vi.fn(),
  identityLabel: (i: { name: string; email: string }) => (i.name ? `${i.name} <${i.email}>` : i.email),
  allowCloudLabel: () => "",
}));
vi.mock("../src/lib/sanitize", () => ({ sanitizeHtml: (html: string) => html }));
vi.mock("../src/features/compose/Editor", () => ({
  MailEditor: forwardRef((props: { initialHTML: string }, _ref) => createElement("div", { className: "editor", "data-initial": props.initialHTML })),
  FormatBar: () => createElement("div", { className: "format-bar" }),
}));

import { ComposerView } from "../src/features/compose/Composer";
import { RecipientField } from "../src/features/compose/Recipients";
import { AUTOSAVE_MS } from "../src/features/compose/session";
import { bindComposeClient, compose, openCompose, resetComposeForTests, sessionByKey, setLocalDrafts, updateCompose } from "../src/features/compose/store";
import { TooltipProvider } from "../src/components/ui";

let hub: FakeHub;

const draw = (key: string, inline = false) => {
  const win = compose.get().windows.find((w) => w.key === key)!;
  return renderToString(createElement(TooltipProvider, null, createElement(ComposerView, { win, inline })));
};

beforeEach(() => {
  vi.useFakeTimers();
  resetComposeForTests();
  hub = fakeHub();
  env.hub = hub;
  env.sendShortcut = "mod+enter";
  hub.addIdentity({ id: "idn_1", email: "me@example.com", name: "Me", isDefault: true, signatureHtml: "<p>Kind regards</p>" });
  setLocalDrafts(hub.local);
  bindComposeClient(hub.mc);
});
afterEach(() => {
  vi.useRealTimers();
});

describe("composer window, drawn", () => {
  it("shows a new message with its fields, the signature and Send", () => {
    const html = draw(openCompose({}));
    expect(html).toContain('role="dialog"');
    expect(html).toContain('aria-label="New message"');
    // Inside the dock's live region: typing must not be read out.
    expect(html).toContain('aria-live="off"');
    expect(html).toContain('aria-label="To"');
    expect(html).toContain('placeholder="Subject"');
    expect(html).toContain("Me &lt;me@example.com&gt;");
    expect(html).toContain("Kind regards");
    expect(html).toContain("Send");
    expect(html).not.toContain("Not saved");
  });

  it("draws the window again from the same text after it was taken off screen (W-001, W-002)", () => {
    const key = openCompose({});
    const s = sessionByKey(key)!;
    draw(key);
    s.setBody("<p>Everything I typed</p>");
    s.setRecipients("to", [{ email: "ada@example.com", name: "Ada" }]);
    s.setSubject("Dinner");
    // Minimized: the window stays in the page, hidden, with a bar to bring it back.
    updateCompose(key, { minimized: true });
    const min = draw(key);
    expect(min).toContain("composer-min");
    expect(min).toMatch(/<div hidden=""[^>]*class="composer composer-float"/);
    expect(min).toContain("Everything I typed");
    // Full screen is a different place on the page, i.e. a new mount: same content.
    updateCompose(key, { minimized: false, full: true });
    const full = draw(key);
    expect(full).toContain("composer-full");
    expect(full).toContain('aria-modal="true"');
    expect(full).toContain('data-initial="&lt;p&gt;Everything I typed&lt;/p&gt;"');
    expect(full).toContain("Ada");
    expect(full).toContain('value="Dinner"');
    expect(full).toContain('aria-label="Dinner"');
  });

  it("says clearly when the message is not saved, and offers to try again (W-003)", async () => {
    hub.failWith("create", offline());
    const key = openCompose({});
    const s = sessionByKey(key)!;
    s.setBody("<p>Text</p>");
    await vi.advanceTimersByTimeAsync(AUTOSAVE_MS + 10);
    const html = draw(key);
    expect(html).toContain("Not saved yet.");
    expect(html).toContain("Can&#x27;t connect right now.");
    expect(html).toContain("Your text is kept on this device");
    expect(html).toContain("Try again");
    expect(html).toContain("composer-save is-error");
    // Minimized, the bar carries the warning too.
    updateCompose(key, { minimized: true });
    expect(draw(key)).toContain("composer-min has-problem");
    hub.heal();
    await s.retrySave();
    updateCompose(key, { minimized: false });
    const ok = draw(key);
    expect(ok).not.toContain("Not saved");
    expect(ok).toContain("Saved");
  });

  it("opens a reply at once, shows that the original is still loading, and hides the subject inline (W-013)", () => {
    hub.addMessage({ id: "msg_1", subject: "Plans" });
    const release = hub.hold("prefill");
    const key = openCompose({ prefill: { mode: "reply", messageId: "msg_1" }, threadId: "thr_1" });
    const html = draw(key, true);
    expect(html).toContain("composer-inline");
    expect(html).toContain("Ada");
    expect(html).toContain("Loading the message you are answering");
    expect(html).not.toContain('placeholder="Subject"');
    expect(html).not.toContain("composer-bar");
    release();
  });

  it("shows the Send key that is set in Settings (W-044)", () => {
    const key = openCompose({});
    const keys = (html: string) => /class="send-keys">(.*?)<\/button>/.exec(html)![1]!.match(/<kbd[^>]*>[^<]*<\/kbd>/g)!.map((k) => k.replace(/<[^>]+>/g, ""));
    // Modifier (⌘ or Ctrl, by platform) plus Enter …
    const withModifier = keys(draw(key));
    expect(withModifier).toHaveLength(2);
    expect(withModifier[1]).toBe("↵");
    // … or Enter alone when "Send with Enter" is chosen.
    env.sendShortcut = "enter";
    expect(keys(draw(key))).toEqual(["↵"]);
  });

  it("shows a message brought back after a reload as such", () => {
    hub.failWith("create", offline());
    const first = sessionByKey(openCompose({}))!;
    first.setBody("<p>Before</p>");
    first.persistLocalNow();
    const copy = hub.local.list("usr_1")[0]!;
    first.dispose({ keepLocal: true });
    resetComposeForTests();
    setLocalDrafts(hub.local);
    bindComposeClient(hub.mc);
    compose.set({ windows: [] });
    const key = openCompose({ draftId: copy.id });
    // Not on the server, but kept here: it opens from the copy instead of failing.
    const html = draw(key);
    expect(html).toContain("Picked up where you left off");
    expect(html).toContain("Before");
  });
});

describe("recipient field, drawn", () => {
  it("marks an entry that is not an address and shows the complaint under the field (W-016, W-064)", () => {
    const html = renderToString(
      createElement(RecipientField, {
        name: "to",
        label: "To",
        value: [{ email: "ada@example.com", name: "Ada" }, { email: "anna" }],
        onChange: () => undefined,
        error: "“anna” is not an email address. Fix or remove it.",
      }),
    );
    expect(html).toContain("rcpt is-invalid");
    expect(html).toContain("rcpt-chip is-invalid");
    expect(html).toContain('role="alert"');
    expect(html).toContain("“anna” is not an email address.");
    expect(html).toContain('aria-invalid="true"');
    // One tab stop: the remove buttons are reached with the arrow keys.
    expect(html.match(/tabindex="-1"/g)).toHaveLength(2);
    expect(html).not.toContain('role="listbox"');
  });
});
