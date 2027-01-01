import { checkRecipients, domainOf, htmlToText, plainSignature, type RecipientCheck } from "@postern/core";
import type { Address, ID, Identity, Template } from "@postern/protocol";
import type { Editor } from "@tiptap/react";
import { Archive, BellRing, Building2, Check, ChevronDown, EyeOff, Info, Link2, MailCheck, Users, Clock, FileText, Maximize2, Minimize2, Minus, MoreHorizontal, Paperclip, Pencil, PenLine, Send, ShieldCheck, ShieldOff, Sparkles, Trash2, TriangleAlert, Type, X } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { toast } from "sonner";
import { useCollection, useDateFormat, useHasCapability, useMyEmails, useSettings, useSingleton, useSorted } from "../../app/hooks";
import { ui, useMailRoute } from "../../app/ui";
import { useMC } from "../../app/session";
import { cx, Dialog, IconButton, Keys, Menu, MenuContent, MenuItem, MenuLabel, MenuSep, MenuSub, MenuSubContent, MenuSubTrigger, MenuTrigger, Popover, Spinner, Tip } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { formatCount, t } from "../../lib/i18n";
import { sanitizeHtml } from "../../lib/sanitize";
import { cancelQueuedSend, closeAndKeep, discardCompose, sendCompose, sendProblem, type SendProblem } from "./actions";
import { quoteInner } from "./draftHtml";
import { forgotAttachment } from "./checks";
import { FormatBar, MailEditor, type EditorHandle } from "./Editor";
import { hasFormatting, toPlainText } from "./composeHtml";
import { RecipientField, type RecipientHandle } from "./Recipients";
import { useShownSignature } from "./signaturePictures";
import { identitySignatures, signatureChoices } from "./signatures";
import { useSignatureLibrary } from "./useSignatureLibrary";
import { certificateFor, useCertificates } from "./certificates";
import { bodyHasContent, type ComposeSession, type EditorPort, type SessionView } from "./session";
import { dropCompose, sessionFor, setComposeNotifier, updateCompose, type ComposeWindow } from "./store";
import { WhenPicker } from "./WhenPicker";
import { afterRemoval } from "../mail/listModel";
import { identityLabel, useAskForExtra } from "../mailboxes/extras";
import { BigFilesDialog, cloudLinkHtml, cloudOffer, splitBySize } from "./cloudLink";
import { fillTemplateFor, placeCaretAtMark, recipientForTemplate } from "./templateInsert";

const DEFAULT_MAX_UPLOAD = 25 * 1024 * 1024;

// A file that could not be attached is said once, wherever the window is at that moment.
setComposeNotifier((n) => {
  if (n.kind === "uploadFailed") toast.error(t("Couldn't attach {name}", { name: n.name }), { description: n.message });
  if (n.kind === "alreadySent") {
    const i = n.item;
    toast(i.status === "sent" ? t("This message was already sent.") : i.status === "scheduled" && !i.isUndoWindow ? t("This message is scheduled to be sent.") : t("This message is being sent."), { id: `send:${i.draftId}` });
  }
});


function titleOf(v: SessionView, s: ComposeSession): string {
  const f = v.fields;
  return f.subject || (f.replyMode === "forward" ? t("Forward") : s.isReply ? t("Reply") : t("New message"));
}

/**
 * One composer window. Everything it shows comes from its session (see session.ts), which
 * outlives this component: being minimized, moved between the conversation, the dock and full
 * screen, or unmounted with the mail screen changes nothing about the message.
 */
export function ComposerView({ win, inline }: { win: ComposeWindow; inline?: boolean }) {
  const mc = useMC();
  const session = sessionFor(win, mc);
  const v = useSyncExternalStore(session.subscribe, session.getView, session.getView);
  const minimized = win.minimized && !inline;
  const shell = cx("composer", inline ? "composer-inline" : win.full ? "composer-full" : "composer-float");

  if (v.status === "ready") return <ComposerForm win={win} inline={inline} session={session} v={v} />;

  const close = () => dropCompose(win.key);
  if (minimized)
    return (
      <div className="composer-min">
        <button type="button" className="composer-min-open" onClick={() => updateCompose(win.key, { minimized: false })}>
          <span className="composer-min-title">{titleOf(v, session)}</span>
        </button>
        <IconButton size="sm" label={t("Close")} onClick={close}>
          <X />
        </IconButton>
      </div>
    );
  if (v.status === "failed")
    return (
      <div className={shell} role="dialog" aria-label={t("Message")} aria-live="off">
        <div className="composer-error" role="alert">
          <TriangleAlert aria-hidden />
          <span className="composer-error-text">{v.loadError}</span>
          <button type="button" className="btn btn-sm" onClick={() => session.retryLoad()}>
            {t("Try again")}
          </button>
          <button type="button" className="btn btn-sm btn-ghost" onClick={close}>
            {t("Close")}
          </button>
        </div>
      </div>
    );
  return (
    <div className={cx(shell, "is-loading")} role="dialog" aria-label={t("Message")} aria-live="off">
      <Spinner label={t("Opening the message")} />
      <button type="button" className="btn btn-sm btn-ghost composer-loading-close" onClick={close}>
        {t("Cancel")}
      </button>
    </div>
  );
}

interface SendCheck {
  title: string;
  body: React.ReactNode;
  /** The confirm button ("Send anyway" when not set). */
  okLabel?: string;
}

const BCC_WARNING = () => t("You were Bcc'd on this message. Replying to all lets everyone know you got it.");

/** "Send this message?" with who it goes to (Settings → Confirm before sending). */
function sendSummary(f: { to: Address[]; cc: Address[]; bcc: Address[] }, r: RecipientCheck): SendCheck {
  const lines: string[] = [t("To: {n}", { n: formatCount(f.to.length) })];
  if (f.cc.length) lines.push(t("Cc: {n}", { n: formatCount(f.cc.length) }));
  if (f.bcc.length) lines.push(t("Bcc: {n}", { n: formatCount(f.bcc.length) }));
  if (r.external.length && r.organisation) lines.push(externalText(r.external.length, r.organisation));
  if (r.replyAllMany) lines.push(t("You're replying to {n} people", { n: formatCount(r.replyAllMany) }));
  if (r.wasBcc) lines.push(BCC_WARNING());
  return {
    title: t("Send this message?"),
    body: (
      <ul className="send-summary">
        {lines.map((l) => (
          <li key={l}>{l}</li>
        ))}
      </ul>
    ),
    okLabel: t("Send"),
  };
}

function externalText(n: number, domain: string): string {
  return n === 1 ? t("{n} recipient is outside {domain}", { n: formatCount(n), domain }) : t("{n} recipients are outside {domain}", { n: formatCount(n), domain });
}

/** The lines above the recipient fields. */
function RecipientNotes({ rc }: { rc: RecipientCheck }) {
  const notes: Array<{ key: string; warn?: boolean; icon: React.ReactNode; text: string }> = [];
  if (rc.external.length && rc.organisation) notes.push({ key: "ext", warn: true, icon: <Building2 aria-hidden />, text: externalText(rc.external.length, rc.organisation) });
  if (rc.replyAllMany) notes.push({ key: "many", icon: <Users aria-hidden />, text: t("You're replying to {n} people", { n: formatCount(rc.replyAllMany) }) });
  if (rc.wasBcc) notes.push({ key: "bcc", warn: true, icon: <EyeOff aria-hidden />, text: BCC_WARNING() });
  if (rc.suggestBcc) notes.push({ key: "hint", icon: <Info aria-hidden />, text: t("Consider Bcc so recipients don't see each other's addresses") });
  if (!notes.length) return null;
  return (
    <div className="rcpt-notes" aria-live="polite">
      {notes.map((n) => (
        <div key={n.key} className={cx("rcpt-note", n.warn && "is-warn")}>
          {n.icon}
          <span>{n.text}</span>
        </div>
      ))}
    </div>
  );
}

function ComposerForm({ win, inline, session, v }: { win: ComposeWindow; inline?: boolean; session: ComposeSession; v: SessionView }) {
  const mc = useMC();
  const settings = useSettings();
  const fmt = useDateFormat();
  const identities = useSorted("identity");
  const mailboxes = useCollection("mailbox");
  const templates = useSorted("template");
  const library = useSorted("signature");
  const hasSignatureLibrary = useHasCapability("signatureLibrary");
  useSignatureLibrary();
  const contacts = useCollection("contact");
  const aiAvailable = useHasCapability("ai") && settings.aiEnabled;
  const hub = useSingleton("hub");
  const route = useMailRoute();
  const askForExtra = useAskForExtra();
  const canArchiveCap = useHasCapability("sendAndArchive");
  const readReceiptsCap = useHasCapability("readReceipts");
  const templateFilesCap = useHasCapability("templateAttachments");
  const cloudLinksCap = useHasCapability("cloudLinks");
  const certificates = useCertificates();

  const rootRef = useRef<HTMLDivElement>(null);
  const editorRef = useRef<EditorHandle | null>(null);
  const [editor, setEditor] = useState<Editor | null>(null);
  const bindEditor = useCallback((h: EditorHandle | null) => {
    editorRef.current = h;
    setEditor(h?.editor ?? null);
  }, []);
  const toRef = useRef<RecipientHandle>(null);
  const ccRef = useRef<RecipientHandle>(null);
  const bccRef = useRef<RecipientHandle>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  const [confirm, setConfirm] = useState<null | SendCheck & { onOk: () => void }>(null);
  /** Mod-K while the format bar was hidden: it opens in the link field. */
  const [problem, setProblem] = useState<SendProblem | null>(null);
  const [closing, setClosing] = useState(false);
  const [dragOver, setDragOver] = useState(false);
  const [sendLaterOpen, setSendLaterOpen] = useState(false);
  const [remindOpen, setRemindOpen] = useState(false);
  const [aiBusy, setAiBusy] = useState(false);
  const [archiveLater, setArchiveLater] = useState(() => !!settings.sendAndArchive);
  const [bigFiles, setBigFiles] = useState<File[] | null>(null);

  const fields = v.fields;
  const minimized = win.minimized && !inline;
  const isReply = session.isReply;
  const isForward = fields.replyMode === "forward";
  const title = titleOf(v, session);
  const identity = identities.find((i) => i.id === fields.identityId);
  const mb = identity ? mailboxes.get(identity.mailboxId) : undefined;
  const busy = v.phase !== "editing";
  // Shown only where signing means something: the sender has a certificate, or this draft asks to be signed.
  const certificate = certificateFor(certificates, identity?.email);
  const showSign = (!!certificate && !certificate.expired) || fields.sign === true;
  const signed = fields.sign ?? certificate?.signByDefault ?? false;
  const myEmails = useMyEmails();

  // Who it goes to: people outside the organisation, Reply all to many, Bcc hints (Settings → Reading & sending).
  const checkFor = (f: typeof fields): RecipientCheck => {
    const id = identities.find((i) => i.id === f.identityId);
    const original = f.replyMode === "replyAll" && f.inReplyToMessageId ? mc.store.get("message", f.inReplyToMessageId) : undefined;
    return checkRecipients({
      from: id?.email ?? "",
      to: f.to,
      cc: f.cc,
      bcc: f.bcc,
      warnExternal: settings.warnExternalRecipients === true,
      replyAll: f.replyMode === "replyAll",
      original: original ? { to: original.to, cc: original.cc } : undefined,
      myEmails,
    });
  };
  const rc = checkFor(fields);
  const externalKey = rc.external.join(",");
  const external = useMemo(() => new Set(externalKey ? externalKey.split(",") : []), [externalKey]);
  // Send and archive: replies and forwards, when the setting is on and the Hub can do it.
  const canSendArchive = canArchiveCap && !!settings.sendAndArchive && !!(fields.inReplyToMessageId || fields.forwardOfMessageId);
  const maxUpload = hub?.maxUploadBytes ?? DEFAULT_MAX_UPLOAD;
  const cloud = cloudOffer(mb, cloudLinksCap);

  // What this window starts from, decided once per time it is put on screen.
  const [start] = useState(() => {
    const first = session.mounts === 0;
    const shown = !(win.minimized && !inline);
    const restore = shown && !first && session.focusRestore && Date.now() - session.focusRestore.at < 1500 ? session.focusRestore.target : null;
    const wantsFocus = first && win.focusTick > 0 && shown;
    // New message or forward without anyone to send to: start in "To". Otherwise in the text.
    const toFirst = !fields.to.length && !fields.cc.length && (!session.isReply || fields.replyMode === "forward");
    return {
      html: session.body,
      selection: session.selection,
      epoch: v.bodyEpoch,
      restore,
      focusTo: wantsFocus && toFirst,
      focusEditor: (wantsFocus && !toFirst ? (bodyHasContent(session.body) ? "end" : "start") : restore === "editor") as boolean | "start" | "end",
    };
  });

  // ── life on screen
  useEffect(() => {
    session.mounts++;
    const port: EditorPort = {
      insertImage: (src, alt) => editorRef.current?.insertImage(src, alt),
      replaceImageSrc: (from, to) => editorRef.current?.replaceImageSrc(from, to),
      appendHTML: (html) => editorRef.current?.appendHTML(html),
    };
    session.attachEditor(port);
    if (start.restore && start.restore !== "editor") rootRef.current?.querySelector<HTMLElement>(`[data-focus-key="${start.restore}"]`)?.focus();
    session.focusRestore = null;
    return () => {
      session.detachEditor(port);
      // Taken off screen for whatever reason: what is unsaved goes out now, not "in 1.2 s".
      void session.flush();
    };
  }, [session, start]);

  // Remember where the focus was, so the window has it again when it is drawn somewhere else.
  useLayoutEffect(() => {
    const root = rootRef.current;
    return () => {
      const active = document.activeElement as HTMLElement | null;
      if (!root || !active || !root.contains(active)) {
        session.focusRestore = null;
        return;
      }
      // A field keeps the focus; from anywhere else in the window (a button, the text) it goes to the text.
      const key = active.closest<HTMLElement>("[data-focus-key]")?.dataset.focusKey ?? "editor";
      session.focusRestore = { target: key, at: Date.now() };
    };
  }, [session]);

  // The text was replaced from outside the editor (another device, a picture finished loading).
  const epoch = useRef(start.epoch);
  useEffect(() => {
    if (v.bodyEpoch === epoch.current) return;
    epoch.current = v.bodyEpoch;
    editorRef.current?.setHTML(session.body);
  }, [v.bodyEpoch, session]);

  // Minimized: save now, and keep the keyboard on the bar that brings the window back.
  // Brought back: the caret is where it was.
  const minOpenRef = useRef<HTMLButtonElement>(null);
  const wasMinimized = useRef(minimized);
  useEffect(() => {
    if (wasMinimized.current === minimized) return;
    wasMinimized.current = minimized;
    if (minimized) {
      void session.flush();
      const active = document.activeElement;
      if (!active || active === document.body) minOpenRef.current?.focus();
    } else editorRef.current?.focus();
  }, [minimized, session]);

  // Mailboxes can arrive after the window (first start): take the default sender then.
  useEffect(() => {
    if (!fields.identityId && identities.length) session.adoptDefaultIdentity();
  }, [fields.identityId, identities.length, session]);

  // Asked to come forward again (R on a reply that is already open): keep the caret where it is.
  const lastTick = useRef(win.focusTick);
  useEffect(() => {
    if (win.focusTick === lastTick.current) return;
    lastTick.current = win.focusTick;
    editorRef.current?.focus();
  }, [win.focusTick]);

  // ── templates, AI
  /** Placeholders filled from the first recipient, the sender, the clock and the app language. */
  const fillTemplate = (tpl: Template) => {
    const f = session.view.fields;
    return fillTemplateFor(tpl, { to: recipientForTemplate(f.to[0], contacts.values()), identity: identities.find((i) => i.id === f.identityId) });
  };

  const insertTemplate = (tpl: Template, viaShortcut = false) => {
    const filled = fillTemplate(tpl);
    if (!viaShortcut) {
      editorRef.current?.insertHTML(filled.html);
      placeCaretAtMark(editorRef.current?.editor);
    }
    if (filled.subject && !session.view.fields.subject) session.setSubject(filled.subject);
    // The template's files: fresh copies for this message.
    if (templateFilesCap && tpl.attachments?.length) {
      mc.api.templates.use(tpl.id).then(
        (r) => session.addAttachments(r.attachments),
        (e: unknown) => toast.error(t("The template's files weren't added. {reason}", { reason: errorText(e) })),
      );
    }
  };

  // ── files: too large ones can go as a link
  const addFiles = (files: File[], inlinePictures: boolean) => {
    if (!files.length) return;
    const { fit, big } = cloud ? splitBySize(files, session.view.fields.attachments, maxUpload) : { fit: files, big: [] };
    if (fit.length) void session.upload(fit, inlinePictures);
    if (big.length) setBigFiles(big);
  };

  const shareFilesAsLinks = (files: File[]) => {
    if (!mb) return;
    for (const file of files) void session.shareAsLink(mb.id, { file }, cloudLinkHtml);
  };

  const aiDraft = async () => {
    if (!win.threadId || aiBusy) return;
    setAiBusy(true);
    try {
      const r = await mc.api.ai.draft(win.threadId);
      editorRef.current?.insertHTML(r.html);
    } catch (e) {
      toast.error(t("Couldn't write a draft"), { description: errorText(e) });
    } finally {
      setAiBusy(false);
    }
  };

  // ── send
  const changeRecipients = (kind: "to" | "cc" | "bcc", list: Address[]) => {
    // Editing a field answers the complaint shown under it.
    setProblem(null);
    session.setRecipients(kind, list);
  };

  const commitRecipients = () => {
    toRef.current?.commit();
    ccRef.current?.commit();
    bccRef.current?.commit();
  };

  /** Send and archive with the conversation open beside the composer: move on like archiving does. */
  const leaveThread = () => {
    const open = route.threadId;
    if (!open || open !== win.threadId) return;
    const target = afterRemoval(ui.get().listIds, open, [open], settings.afterArchive);
    if (target) {
      ui.set({ focusedId: target });
      route.openThread(target, true);
    } else route.closeThread();
  };

  const doSend = (opts: { sendAt?: Date; archive?: boolean }) =>
    void sendCompose(session, { mc, undoSeconds: settings.undoSendSeconds, sendAt: opts.sendAt, archive: opts.archive, formatWhen: (d) => fmt.future(d), onSent: opts.archive ? leaveThread : undefined });

  const send = (opts: { sendAt?: Date; archive?: boolean } = {}) => {
    if (session.view.phase !== "editing" || session.view.sendQueued) return;
    // Text still sitting in a recipient field counts: it becomes a recipient, or an error.
    commitRecipients();
    const now = session.view;
    const stop = sendProblem(now.fields, now.quoteState);
    if (stop) {
      setProblem(stop);
      if (stop.field === "cc" || stop.field === "bcc") session.setShowCc(true);
      if (stop.field === "quote") session.setShowQuote(true);
      // After this render, so a field that was just revealed can take the focus.
      setTimeout(() => (stop.field === "to" ? toRef : stop.field === "cc" ? ccRef : stop.field === "bcc" ? bccRef : null)?.current?.focus(), 0);
      return;
    }
    setProblem(null);
    const f = now.fields;
    const checks: SendCheck[] = [];
    if (forgotAttachment(session.body, f.attachments, !!f.includeOriginalAttachments, now.uploads)) checks.push({ title: t("Forgot an attachment?"), body: t("Your message mentions an attachment, but nothing is attached.") });
    if (!f.subject.trim()) checks.push({ title: t("Send without a subject?"), body: t("Messages without a subject are easy to miss.") });
    // Every warning is shown, one after another; "Confirm before sending" gathers the recipient ones in its summary.
    const r = checkFor(f);
    if (settings.confirmBeforeSend) checks.push(sendSummary(f, r));
    else {
      if (r.replyAllMany) checks.push({ title: t("Reply to {n} people?", { n: formatCount(r.replyAllMany) }), body: t("Everyone on this conversation gets your reply.") });
      if (r.wasBcc) checks.push({ title: t("Reply to everyone?"), body: BCC_WARNING() });
    }
    const run = (i: number) => {
      const c = checks[i];
      if (!c) {
        doSend(opts);
        return;
      }
      setConfirm({ ...c, onOk: () => run(i + 1) });
    };
    run(0);
  };

  // ── close, discard
  const close = async () => {
    if (closing || busy) return;
    commitRecipients();
    setClosing(true);
    const closed = await closeAndKeep(session, mc);
    if (closed) return;
    // Not saved: the window stays, opened up, and says why.
    setClosing(false);
    if (win.minimized) updateCompose(win.key, { minimized: false });
  };

  const discard = () => discardCompose(session, mc);

  // ── signature, quote
  const signatureHtml = useShownSignature(
    mc,
    useMemo(() => (v.signature && !v.signatureRemoved ? sanitizeHtml(v.signature) : ""), [v.signature, v.signatureRemoved]),
  );
  const quoteText = useMemo(() => (v.showQuote && v.quote ? (v.plainText ? v.quote : htmlToText(quoteInner(v.quote))) : ""), [v.showQuote, v.quote, v.plainText]);

  const removeSignature = () => {
    session.removeSignature();
    toast(t("Signature left off this message"), { id: `sig:${session.key}`, duration: 6000, action: { label: t("Undo"), onClick: () => session.restoreSignature() } });
  };

  const editSignature = () => {
    const html = session.takeSignature();
    if (html) editorRef.current?.appendHTML(html);
    editorRef.current?.focusEnd();
  };

  const removeQuote = () => {
    const previous = session.removeQuote();
    toast(t("Quoted text removed"), { id: `quote:${session.key}`, duration: 6000, action: { label: t("Undo"), onClick: () => session.restoreQuote(previous) } });
  };

  const editQuote = () => {
    const ed = editorRef.current;
    if (!ed) return;
    const { html, previous } = session.takeQuote();
    ed.appendHTML(html);
    const after = ed.getHTML();
    toast(t("The quoted text is now part of your message"), {
      id: `quote:${session.key}`,
      duration: 6000,
      action: {
        label: t("Undo"),
        onClick: () => {
          // Only while nothing was typed since: otherwise Undo would take that typing with it.
          if (editorRef.current?.getHTML() !== after) {
            toast(t("You have typed since. The quoted text stays in your message."), { id: `quote:${session.key}` });
            return;
          }
          editorRef.current?.editor?.commands.undo();
          session.restoreQuote(previous);
        },
      },
    });
  };

  // ── plain text
  const switchPlainText = (on: boolean) => {
    if (!on) {
      session.setPlainText(false);
      return;
    }
    const doc = editor?.getJSON();
    const go = () => session.setPlainText(true, doc ? toPlainText(doc) : htmlToText(session.body));
    if (doc && hasFormatting(doc)) setConfirm({ title: t("Make this message plain text?"), body: t("Formatting, pictures and links will be removed."), okLabel: t("Make plain text"), onOk: go });
    else go();
  };

  // ── keyboard
  const onKeyDown = (e: React.KeyboardEvent) => {
    // Menus, popovers and dialogs opened from here are drawn elsewhere but still report their
    // keys here; and a key the editor or a field has already dealt with is not dealt with twice.
    if (e.defaultPrevented || !rootRef.current?.contains(e.target as Node)) return;
    if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
      e.preventDefault();
      e.stopPropagation();
      send({ archive: e.shiftKey && canSendArchive });
    } else if (e.key === "Escape" && !inline) {
      e.preventDefault();
      e.stopPropagation();
      if (win.full) updateCompose(win.key, { full: false });
      else void close();
    } else if (e.key === "Tab" && win.full && !inline) {
      // Full screen covers the app: Tab stays inside the window.
      const items = [...rootRef.current.querySelectorAll<HTMLElement>('button:not([disabled]):not([tabindex="-1"]), input:not([disabled]):not([type="file"]):not([hidden]), [contenteditable="true"], [tabindex="0"]')].filter((el) => el.offsetParent !== null);
      if (!items.length) return;
      const first = items[0]!;
      const last = items[items.length - 1]!;
      const active = document.activeElement;
      if (e.shiftKey && (active === first || active?.contains(first))) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && (active === last || last.contains(active))) {
        e.preventDefault();
        first.focus();
      }
    } else if (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey) {
      // A letter pressed while a button of this window has the focus is not a mail shortcut:
      // "e" on the Send button must not archive the conversation behind it.
      e.stopPropagation();
    }
  };

  const wrongIdentity = v.smartFrom && v.smartFrom !== fields.identityId && v.userPickedFrom && !isReply ? identities.find((i) => i.id === v.smartFrom) : undefined;
  const byMailbox = useMemo(() => {
    const groups = new Map<ID, Identity[]>();
    for (const i of identities) groups.set(i.mailboxId, [...(groups.get(i.mailboxId) ?? []), i]);
    return groups;
  }, [identities]);

  const saveLabel = closing || v.save === "saving" ? t("Saving…") : v.save === "saved" ? t("Saved") : v.save === "error" ? t("Not saved") : "";
  const sendKeys = settings.sendShortcut === "enter" ? "enter" : "mod+enter";
  const showSaveProblem = v.save === "error" && !v.conflict && !v.sendError;
  const fileAttachments = fields.attachments.filter((a) => !a.contentId);
  // Bottom-posting: the signature shows (and goes) under the quoted text.
  const sigBelow = v.signatureBelow && !!v.quote;
  const sigPreview = signatureHtml ? (

            <div className="sig-preview" role="group" aria-label={t("Signature")}>
              <span className="sig-dash" aria-hidden>
                —
              </span>
              {v.plainText ? <pre className="sig-plain">{plainSignature(v.signature).replace(/^-- \n/, "")}</pre> : <div className="sig-html" dangerouslySetInnerHTML={{ __html: signatureHtml }} />}
              <span className="sig-actions">
                {!v.plainText && (
                  <IconButton size="sm" label={t("Edit the signature for this message")} onClick={editSignature} tipSide="top">
                    <Pencil />
                  </IconButton>
                )}
                <IconButton size="sm" label={t("Leave the signature off this message")} onClick={removeSignature} tipSide="top">
                  <X />
                </IconButton>
              </span>
            </div>
  ) : null;
  // The whole library, the one assigned to this kind of message first (an older Hub: the sender's own).
  const sigChoices = !identity ? [] : hasSignatureLibrary ? signatureChoices(library, identity, v.fields.replyMode ? "reply" : "new") : identitySignatures(identity);
  // Which of the sender's signatures this message has: "" none, "custom" one changed for it.
  const currentSig = v.signatureRemoved || !v.signature ? "" : (sigChoices.find((s) => s.html === v.signature)?.id ?? "custom");

  return (
    <>
      {minimized && (
        <div className={cx("composer-min", v.save === "error" && "has-problem")}>
          <button ref={minOpenRef} type="button" className="composer-min-open" onClick={() => updateCompose(win.key, { minimized: false })} aria-label={t("Open “{title}”", { title })}>
            <span className="composer-min-title">{title}</span>
            {v.save === "error" && <span className="composer-min-state">{t("Not saved")}</span>}
          </button>
          <IconButton size="sm" label={t("Close and keep as draft")} onClick={() => void close()}>
            <X />
          </IconButton>
        </div>
      )}
      <div
        ref={rootRef}
        // Kept mounted while minimized: the editor, its undo history and the caret stay as they are.
        hidden={minimized}
        className={cx("composer", inline ? "composer-inline" : win.full ? "composer-full" : "composer-float", dragOver && "is-drag")}
        role="dialog"
        aria-label={title}
        aria-modal={win.full && !inline ? true : undefined}
        // The dock announces changes politely; a message being typed must not be read out.
        aria-live="off"
        onKeyDown={onKeyDown}
        onDragOver={(e) => {
          if (e.dataTransfer.types.includes("Files")) {
            e.preventDefault();
            setDragOver(true);
          }
        }}
        onDragLeave={(e) => {
          if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node)) setDragOver(false);
        }}
        onDrop={(e) => {
          e.preventDefault();
          setDragOver(false);
          addFiles([...e.dataTransfer.files], false);
        }}
      >
        {!inline && (
          <div className="composer-bar">
            <span className="composer-title">{title}</span>
            <span className={cx("composer-save", v.save === "error" && "is-error")} role="status">
              {saveLabel}
            </span>
            <IconButton size="sm" className="composer-bar-wide" label={t("Minimize")} onClick={() => updateCompose(win.key, { minimized: true, full: false })}>
              <Minus />
            </IconButton>
            <IconButton size="sm" className="composer-bar-wide" label={win.full ? t("Exit full screen") : t("Full screen")} onClick={() => updateCompose(win.key, { full: !win.full })}>
              {win.full ? <Minimize2 /> : <Maximize2 />}
            </IconButton>
            <IconButton size="sm" label={t("Close and keep as draft")} keys="esc" onClick={() => void close()} disabled={busy}>
              <X />
            </IconButton>
          </div>
        )}

        {v.conflict && (
          <div className="banner banner-warn composer-banner" role="alert">
            <TriangleAlert aria-hidden />
            <div className="banner-body">
              {t("This draft was changed on another device. Which version do you want to keep?")}
              <div className="banner-actions">
                <button type="button" className="btn btn-sm" onClick={() => void session.resolveConflict("mine")}>
                  {t("Keep mine")}
                </button>
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => void session.resolveConflict("theirs")}>
                  {t("Use the other version")}
                </button>
              </div>
            </div>
          </div>
        )}
        {v.sendError && !v.conflict && (
          <div className="banner banner-danger composer-banner" role="alert">
            <TriangleAlert aria-hidden />
            <div className="banner-body">
              <strong>{t("Not sent.")}</strong> {v.sendError} {t("Your message is still here.")}
              <div className="banner-actions">
                <button type="button" className="btn btn-sm" onClick={() => send()}>
                  {t("Send again")}
                </button>
              </div>
            </div>
          </div>
        )}
        {showSaveProblem && (
          <div className="banner banner-warn composer-banner" role="alert">
            <TriangleAlert aria-hidden />
            <div className="banner-body">
              <strong>{t("Not saved yet.")}</strong> {v.saveError}{" "}
              {session.unprotected ? t("Keep this window open: your text is only here until it can be saved.") : t("Your text is kept on this device, and saving is tried again by itself.")}
              <div className="banner-actions">
                <button type="button" className="btn btn-sm" onClick={() => void session.retrySave()}>
                  {t("Try again")}
                </button>
              </div>
            </div>
          </div>
        )}
        {v.restored && !showSaveProblem && !v.conflict && (
          <div className="banner composer-banner" role="status">
            <PenLine aria-hidden />
            <div className="banner-body">
              {t("Picked up where you left off: this message was still open when Postern was last closed.")}
              <div className="banner-actions">
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => session.dismissRestored()}>
                  {t("OK")}
                </button>
              </div>
            </div>
          </div>
        )}

        <div className="composer-fields">
          <div className="rcpt from-row">
            <span className="rcpt-label">{t("From")}</span>
            <Menu>
              <MenuTrigger asChild>
                <button type="button" className="from-btn" aria-label={t("Send from {address}", { address: identity?.email ?? t("no address chosen") })} data-focus-key="from">
                  {mb && <span className="dot" style={{ "--dot": mb.color } as React.CSSProperties} />}
                  <span className="from-name">{identity ? identityLabel(identity) : t("Choose an address")}</span>
                  <ChevronDown aria-hidden />
                </button>
              </MenuTrigger>
              <MenuContent>
                {[...byMailbox.values()].flat().map((i) => (
                  <MenuItem key={i.id} icon={<span className="dot" style={{ "--dot": mailboxes.get(i.mailboxId)?.color ?? "var(--muted)" } as React.CSSProperties} />} onSelect={() => session.switchIdentity(i.id)} right={v.smartFrom === i.id ? t("suggested") : undefined}>
                    {identityLabel(i)}
                  </MenuItem>
                ))}
              </MenuContent>
            </Menu>
            {!v.showCc && (
              <button type="button" className="link-btn rcpt-toggle" onClick={() => session.setShowCc(true)}>
                {t("Cc/Bcc")}
              </button>
            )}
          </div>
          {wrongIdentity && (
            <div className="from-warn">
              <TriangleAlert aria-hidden />
              {t("You usually write to {domain} from {email}.", { domain: domainOf(fields.to[0]?.email ?? ""), email: wrongIdentity.email })}
              <button type="button" className="link-btn" onClick={() => session.switchIdentity(wrongIdentity.id)}>
                {t("Switch")}
              </button>
            </div>
          )}
          <RecipientNotes rc={rc} />
          <RecipientField ref={toRef} name="to" label={t("To")} value={fields.to} onChange={(list) => changeRecipients("to", list)} autoFocus={start.focusTo} error={problem?.field === "to" ? problem.message : null} external={external} organisation={rc.organisation} />
          {v.showCc && (
            <>
              <RecipientField ref={ccRef} name="cc" label={t("Cc")} value={fields.cc} onChange={(list) => changeRecipients("cc", list)} error={problem?.field === "cc" ? problem.message : null} external={external} organisation={rc.organisation} />
              <RecipientField ref={bccRef} name="bcc" label={t("Bcc")} value={fields.bcc} onChange={(list) => changeRecipients("bcc", list)} error={problem?.field === "bcc" ? problem.message : null} external={external} organisation={rc.organisation} />
            </>
          )}
          {(!isReply || isForward || !inline) && (
            <input className="subject-input" data-focus-key="subject" value={fields.subject} onChange={(e) => session.setSubject(e.target.value)} placeholder={t("Subject")} aria-label={t("Subject")} />
          )}
        </div>

        <div className="composer-body">
          {v.plainText ? (
            <textarea
              className="plain-editor"
              data-focus-key="editor"
              defaultValue={session.plainBody}
              key={`plain-${v.bodyEpoch}`}
              onChange={(e) => session.setPlainBody(e.target.value)}
              onKeyDown={(e) => {
                if (settings.sendShortcut === "enter" && e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  send();
                }
              }}
              placeholder={t("Write your message…")}
              aria-label={t("Message body")}
              autoFocus={!!start.focusEditor}
              spellCheck
            />
          ) : (
          <MailEditor
            ref={bindEditor}
            composeFont={identity?.composeFont}
            composeFontSize={identity?.composeFontSize}
            initialHTML={start.html}
            initialSelection={start.selection}
            onSelection={(sel) => {
              session.selection = sel;
            }}
            onChange={(html) => session.setBody(html)}
            onSend={(o) => send({ archive: !!o?.shift && canSendArchive })}
            onFiles={(files, inl) => addFiles(files, inl)}
            templates={templates}
            onTemplate={(tpl) => insertTemplate(tpl, true)}
            fillTemplate={(tpl) => fillTemplate(tpl).html}
            autoFocus={start.focusEditor}
            sendOnEnter={settings.sendShortcut === "enter"}
          />
          )}
          {!sigBelow && sigPreview}
          {v.quoteState === "loading" && (
            <div className="quote-status" role="status">
              <Spinner size={12} />
              {isForward ? t("Loading the message you are forwarding…") : t("Loading the message you are answering…")}
            </div>
          )}
          {v.quoteState === "failed" && (
            <div className={cx("quote-status", "is-error", problem?.field === "quote" && "is-blocking")} role="alert">
              <TriangleAlert aria-hidden />
              <span>
                {isForward ? t("The message you are forwarding could not be loaded, so it can't be sent yet.") : t("The message you are answering could not be loaded. Your reply can still go out, without the quoted text.")} {v.quoteError}
              </span>
              <button
                type="button"
                className="link-btn"
                onClick={() => {
                  setProblem(null);
                  session.retryQuote();
                }}
              >
                {t("Try again")}
              </button>
            </div>
          )}
          {v.quoteState === "ready" && v.quote && (
            <div className="quote-wrap">
              <div className="quote-head">
                <button type="button" className="quote-toggle" onClick={() => session.setShowQuote(!v.showQuote)} aria-expanded={v.showQuote} aria-label={v.showQuote ? t("Hide quoted text") : t("Show quoted text")}>
                  <MoreHorizontal aria-hidden />
                </button>
                {v.showQuote && (
                  <span className="quote-actions">
                    {!v.plainText && (
                      <button type="button" className="link-btn" onClick={editQuote}>
                        {t("Edit quoted text")}
                      </button>
                    )}
                    {!isForward && (
                      <button type="button" className="link-btn" onClick={removeQuote}>
                        {t("Remove")}
                      </button>
                    )}
                  </span>
                )}
              </div>
              {v.showQuote && (
                <div className="quote-preview" tabIndex={0} role="group" aria-label={t("Quoted text")}>
                  {quoteText}
                </div>
              )}
            </div>
          )}
          {sigBelow && sigPreview}
          {(fileAttachments.length > 0 || v.uploads.length > 0) && (
            <div className="composer-atts">
              {fileAttachments.map((a) => (
                <span key={a.id} className="att-chip">
                  <Paperclip aria-hidden />
                  <span className="att-chip-name">{a.filename}</span>
                  {cloud === "granted" && mb && (
                    <Tip label={t("Share as link instead")} side="top">
                      <button type="button" aria-label={t("Share {name} as a link instead", { name: a.filename })} onClick={() => void session.shareAsLink(mb.id, { upload: a }, cloudLinkHtml)}>
                        <Link2 aria-hidden />
                      </button>
                    </Tip>
                  )}
                  <button type="button" aria-label={t("Remove {name}", { name: a.filename })} onClick={() => session.removeAttachment(a.id)}>
                    <X aria-hidden />
                  </button>
                </span>
              ))}
              {v.uploads.map((p) => (
                <span key={p.id} className="att-chip is-pending">
                  <Spinner size={12} label={p.link ? t("Uploading to make a link") : t("Uploading")} />
                  <span className="att-chip-name">{p.link ? t("{name} → link", { name: p.name }) : p.name}</span>
                </span>
              ))}
            </div>
          )}
          {fields.includeOriginalAttachments && (
            <div className="hint composer-hint">
              {t("The original attachments will be included.")}{" "}
              <button type="button" className="link-btn" onClick={() => session.dropOriginalAttachments()}>
                {t("Leave them out")}
              </button>
            </div>
          )}
        </div>

        {!v.plainText && (
          <div className="composer-format">
            <FormatBar editor={editor} onPlainText={switchPlainText} />
          </div>
        )}

        <div className="composer-foot">
          <div className="send-group">
            <button type="button" className="btn btn-primary send-btn" onClick={() => send()} disabled={busy || v.sendQueued}>
              {v.sendQueued ? <Spinner size={14} label={t("Waiting for uploads")} /> : <Send aria-hidden />}
              {t("Send")}
              <span className="send-keys">
                <Keys keys={sendKeys} />
              </span>
            </button>
            {canSendArchive && (
              <Tip label={t("Send and archive")} keys="mod+shift+enter" side="top">
                <button type="button" className="btn btn-primary send-archive" aria-label={t("Send and archive")} aria-keyshortcuts="Control+Shift+Enter Meta+Shift+Enter" onClick={() => send({ archive: true })} disabled={busy || v.sendQueued}>
                  <Send aria-hidden />
                  <Archive aria-hidden className="send-archive-box" />
                </button>
              </Tip>
            )}
            <Popover
              open={sendLaterOpen}
              onOpenChange={setSendLaterOpen}
              align="start"
              side="top"
              trigger={
                <button type="button" className="btn btn-primary send-more" aria-label={t("Send later")} disabled={busy || v.sendQueued}>
                  <Clock aria-hidden />
                </button>
              }
            >
              <WhenPicker
                title={t("Send later")}
                onPick={(d) => {
                  setSendLaterOpen(false);
                  send({ sendAt: d, archive: canSendArchive && archiveLater });
                }}
              />
              {canSendArchive && (
                <label className="when-toggle">
                  <input type="checkbox" checked={archiveLater} onChange={(e) => setArchiveLater(e.target.checked)} />
                  {t("Archive after sending")}
                </label>
              )}
            </Popover>
          </div>
          {v.sendQueued && (
            <span className="composer-queued" role="status">
              {t("Sends when the files are uploaded.")}{" "}
              <button type="button" className="link-btn" onClick={() => cancelQueuedSend(session)}>
                {t("Cancel")}
              </button>
            </span>
          )}
          <Popover
            open={remindOpen}
            onOpenChange={setRemindOpen}
            align="start"
            side="top"
            trigger={
              <button type="button" className={cx("btn btn-ghost btn-sm composer-remind", v.followUp && "is-on")} aria-label={v.followUp ? t("Reminder if nobody replies: {when}", { when: v.followUp.label }) : t("Remind me if nobody replies")}>
                <BellRing aria-hidden /> <span className="composer-remind-label">{v.followUp ? v.followUp.label : t("Remind me")}</span>
              </button>
            }
          >
            <WhenPicker
              title={t("Remind me if nobody replies by…")}
              presets="followUp"
              onPick={(d, label) => {
                session.setFollowUp({ at: d.toISOString(), label });
                setRemindOpen(false);
              }}
              onClear={
                v.followUp
                  ? () => {
                      session.setFollowUp(null);
                      setRemindOpen(false);
                    }
                  : undefined
              }
            />
          </Popover>
          {showSign && (
            <Tip label={signed ? t("Recipients can check that this message is really from you") : t("This message is sent without your digital signature")} side="top">
              <button type="button" role="switch" aria-checked={signed} aria-label={t("Signed")} className={cx("btn btn-ghost btn-sm composer-sign", signed && "is-on")} onClick={() => session.setSign(!signed)} disabled={busy}>
                {signed ? <ShieldCheck aria-hidden /> : <ShieldOff aria-hidden />} <span className="composer-sign-label">{signed ? t("Signed") : t("Not signed")}</span>
              </button>
            </Tip>
          )}
          <span className="composer-foot-gap" />
          {inline && (
            <span className={cx("composer-save", v.save === "error" && "is-error")} role="status">
              {saveLabel}
            </span>
          )}
          <Tip label={t("Attach files")} side="top">
            <button type="button" className="icon-btn" aria-label={t("Attach files")} onClick={() => fileRef.current?.click()}>
              <Paperclip aria-hidden />
            </button>
          </Tip>
          <input
            ref={fileRef}
            type="file"
            multiple
            hidden
            tabIndex={-1}
            onChange={(e) => {
              const files = [...(e.target.files ?? [])];
              e.target.value = "";
              addFiles(files, false);
            }}
          />
          {templates.length > 0 && (
            <Menu>
              <MenuTrigger asChild>
                <button type="button" className="icon-btn" aria-label={t("Insert template")}>
                  <FileText aria-hidden />
                </button>
              </MenuTrigger>
              <MenuContent align="end" side="top">
                <MenuLabel>{t("Templates — or type ;shortcut")}</MenuLabel>
                {templates.map((tpl) => (
                  <MenuItem key={tpl.id} onSelect={() => insertTemplate(tpl)} right={tpl.shortcut ? `;${tpl.shortcut}` : undefined}>
                    {tpl.name}
                  </MenuItem>
                ))}
              </MenuContent>
            </Menu>
          )}
          {aiAvailable && win.threadId && (
            <Tip label={t("Draft a reply with AI")} side="top">
              <button type="button" className="icon-btn" aria-label={t("Draft a reply with AI")} onClick={() => void aiDraft()} disabled={aiBusy}>
                {aiBusy ? <Spinner size={14} label={t("Writing a draft")} /> : <Sparkles aria-hidden />}
              </button>
            </Tip>
          )}
          <Menu>
            <MenuTrigger asChild>
              <button type="button" className="icon-btn" aria-label={t("More options")}>
                <MoreHorizontal aria-hidden />
              </button>
            </MenuTrigger>
            <MenuContent align="end" side="top">
              {inline && (
                <MenuItem icon={<Maximize2 />} onSelect={() => updateCompose(win.key, { full: true })}>
                  {t("Open full screen")}
                </MenuItem>
              )}
              {inline && (
                <MenuItem icon={<X />} onSelect={() => void close()}>
                  {t("Close and keep as draft")}
                </MenuItem>
              )}
              {sigChoices.length > 0 && (
                <MenuSub>
                  <MenuSubTrigger icon={<PenLine />}>{t("Signature")}</MenuSubTrigger>
                  <MenuSubContent>
                    <MenuItem right={currentSig === "" ? <Check aria-label={t("Chosen")} /> : undefined} onSelect={() => session.chooseSignature(null)}>
                      {t("No signature")}
                    </MenuItem>
                    {sigChoices.map((s) => (
                      <MenuItem key={s.id} right={currentSig === s.id ? <Check aria-label={t("Chosen")} /> : undefined} onSelect={() => session.chooseSignature(s.html)}>
                        {s.name}
                      </MenuItem>
                    ))}
                  </MenuSubContent>
                </MenuSub>
              )}
              {readReceiptsCap && (
                <MenuItem
                  icon={<MailCheck />}
                  right={fields.requestReadReceipt ? <Check aria-label={t("On")} /> : undefined}
                  onSelect={() => session.setRequestReadReceipt(!fields.requestReadReceipt)}
                >
                  {t("Request read receipt")}
                </MenuItem>
              )}
              {(inline || sigChoices.length > 0 || readReceiptsCap) && <MenuSep />}
              {v.plainText && (
                <MenuItem icon={<Type />} onSelect={() => switchPlainText(false)}>
                  {t("Make rich text")}
                </MenuItem>
              )}
              <MenuItem icon={<Trash2 />} danger onSelect={discard}>
                {t("Discard draft")}
              </MenuItem>
            </MenuContent>
          </Menu>
        </div>

        {dragOver && <div className="drop-hint">{t("Drop files to attach")}</div>}

        {bigFiles && mb && cloud && (
          <BigFilesDialog
            files={bigFiles}
            limit={maxUpload}
            mb={mb}
            offer={cloud}
            onClose={() => setBigFiles(null)}
            onLink={() => {
              shareFilesAsLinks(bigFiles);
              setBigFiles(null);
            }}
            onAllow={() => {
              setBigFiles(null);
              void session.flush().then(() => askForExtra(mb, "cloudFiles"));
            }}
          />
        )}

        <Dialog
          open={!!confirm}
          onOpenChange={(o) => !o && setConfirm(null)}
          title={confirm?.title ?? ""}
          description={confirm?.body}
          footer={
            <>
              <button type="button" className="btn" onClick={() => setConfirm(null)} autoFocus>
                {t("Go back")}
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => {
                  const c = confirm;
                  setConfirm(null);
                  c?.onOk();
                }}
              >
                {confirm?.okLabel ?? t("Send anyway")}
              </button>
            </>
          }
        />
      </div>
    </>
  );
}
