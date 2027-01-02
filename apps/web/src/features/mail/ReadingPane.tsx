import { displayName, formatAddress, htmlToText, isFreemailDomain, siteDomainOf } from "@postern/core";
import type { Address, ID, Message, MessageBody, ThreadSummary } from "@postern/protocol";
import {
  AlarmClock,
  Archive,
  ArrowLeft,
  Ban,
  Bell,
  BellOff,
  BellRing,
  ChevronDown,
  ChevronUp,
  Code,
  Copy,
  CornerUpLeft,
  Crown,
  Download,
  ExternalLink,
  FileDown,
  FolderInput,
  Forward,
  Inbox,
  Languages,
  Lock,
  Mail,
  MoreHorizontal,
  Pin,
  Printer,
  Reply,
  ReplyAll,
  ShieldAlert,
  ShieldCheck,
  ShieldQuestion,
  Sparkles,
  Star,
  Tag as TagIcon,
  TextQuote,
  Trash2,
  TriangleAlert,
  UserRound,
  WandSparkles,
  X,
} from "lucide-react";
import { memo, useCallback, useEffect, useMemo, useRef, useState, useLayoutEffect } from "react";
import { desktop } from "../../app/client";
import { useCollection, useDateFormat, useHasCapability, useListSelect, useMyEmails, useSettings, useShortcutKeys, useSingleton, useThread, useThreadMessages } from "../../app/hooks";
import { toast } from "sonner";
import { useMC } from "../../app/session";
import { ui, useMailRoute, viewPath } from "../../app/ui";
import { useConfirm } from "../../components/confirm";
import { cx, Dialog, IconButton, Keys, Menu, MenuContent, MenuItem, MenuSep, MenuTrigger, Spinner } from "../../components/ui";
import { copyWithToast } from "../../lib/clipboard";
import { errorText } from "../../lib/errors";
import { formatCount, plural, t } from "../../lib/i18n";
import { useResolvedTheme } from "../../lib/theme";
import { ComposerView } from "../compose/LazyComposer";
import { compose, openCompose } from "../compose/store";
import { useThreadActions } from "./actions";
import { useReadingHead } from "./readingHead";
import { useCleanUp } from "./cleanUp";
import { AttachmentList } from "./Attachments";
import { refocusMail } from "./focus";
import { InviteCard } from "./InviteCard";
import { ColorSubmenu } from "./colorMenu";
import { FlagSubmenu } from "./flagMenu";
import { tagChipStyle } from "./ThreadRow";
import { QuickStepsToolbar } from "./QuickSteps";
import { neighbours, positionOf, replyBelongsTo, viewTotal } from "./listModel";
import { openRow, openRowKey, rowSummary, rowThreadId } from "./rows";
import { MailBody, TextBody } from "./MailBody";
import { printable, snapshot } from "./printReady";
import { direct as canDragOut, downloadEml, dragMessageOut, MessageDetails, printMail, SignatureBadge, translateMessage, TranslationBar, useAiReady, useScreeningReady, checkWithAi, type Translation } from "./MessageTools";
import { readingZoom } from "./readingZoom";
import { privacyText, SenderAvatar, useReportPhishing } from "./safety";
import { RiskBanner, RiskMark, riskName, SenderAddress } from "./risk";
import { PersonCardBody, PersonTrigger } from "./PersonCard";
import { ReactButton, ReactionChips, ReadReceiptBanner } from "./Reactions";

export function ReadingPane({ threadId }: { threadId: ID | null }) {
  if (!threadId) return <ReadingPlaceholder />;
  return <ThreadView key={threadId} threadId={threadId} />;
}

function Tip2({ keys, label }: { keys?: string; label: string }) {
  if (!keys) return null;
  return (
    <div>
      <dt>
        <Keys keys={keys} />
      </dt>
      <dd>{label}</dd>
    </div>
  );
}

function ReadingPlaceholder() {
  const next = useShortcutKeys("nav.next");
  const archive = useShortcutKeys("thread.archive");
  const palette = useShortcutKeys("app.palette");
  const help = useShortcutKeys("app.help");
  return (
    <section className="reading-pane reading-empty" aria-label={t("Reading pane")}>
      <div className="reading-empty-inner">
        <p className="reading-empty-title display">{t("Pick a conversation")}</p>
        <dl className="reading-tips">
          <Tip2 keys={next} label={t("Move through the list")} />
          <Tip2 keys={archive} label={t("Archive")} />
          <Tip2 keys={palette} label={t("Do anything")} />
          <Tip2 keys={help} label={t("All shortcuts")} />
        </dl>
      </div>
    </section>
  );
}

/** "me" after "to": another word than for a sender in German ("an mich", "ich"). */
const meAsRecipient = () => t("to me").replace(t("to {names}", { names: "" }), "");

/** "to Ana, Ben +2", each name opening the person card. */
function RecipientsLinks({ m, me }: { m: Message; me: string[] }) {
  const all = [...m.to, ...m.cc];
  if (!all.length) return <>{t("to undisclosed recipients")}</>;
  const opts = { me, meLabel: meAsRecipient() };
  const shown = all.slice(0, 3);
  const names = shown.map((a, i) => (
    <span key={a.email}>
      {i > 0 && ", "}
      {me.includes(a.email.toLowerCase()) ? displayName(a, opts) : <PersonTrigger address={a}>{displayName(a, opts)}</PersonTrigger>}
    </span>
  ));
  const [before, after] = t("to {names}", { names: "\u0000" }).split("\u0000");
  return (
    <>
      {before}
      {names}
      {all.length > 3 ? ` +${all.length - 3}` : ""}
      {after}
    </>
  );
}

function recipientsLine(m: Message, me: string[]): string {
  const opts = { me, meLabel: meAsRecipient() };
  const all = [...m.to, ...m.cc];
  if (!all.length) return t("to undisclosed recipients");
  const names = all.slice(0, 3).map((a) => displayName(a, opts));
  return t("to {names}", { names: names.join(", ") + (all.length > 3 ? ` +${all.length - 3}` : "") });
}

function ScreenerBanner({ thread }: { thread: ThreadSummary }) {
  const actions = useThreadActions();
  const sender = thread.participants[0] ?? thread.lastFrom;
  return (
    <div className="banner screener-banner">
      <Mail aria-hidden />
      <div className="banner-body">
        <strong>{t("{name} is writing to you for the first time.", { name: sender.name ?? sender.email })}</strong> {t("Let their mail into your Inbox?")}
        <div className="banner-actions">
          <button type="button" className="btn btn-sm btn-primary" onClick={() => actions.screen(sender.email, "allow", [thread.id])}>
            {t("Allow")}
          </button>
          <button type="button" className="btn btn-sm" onClick={() => actions.screen(sender.email, "block", [thread.id])}>
            {t("Screen out")}
          </button>
        </div>
      </div>
    </div>
  );
}

/**
 * A message's body: the copy on this device first (memory, then saved), then the server's. A
 * newer copy (the first one, a refreshed one, images allowed) replaces it as it arrives.
 */
function useBody(messageId: ID, enabled: boolean, /** Probably fake mail: nothing remote is fetched. */ held = false) {
  const mc = useMC();
  const [asked, setRemote] = useState<"load" | undefined>(undefined);
  const remote = held ? ("block" as const) : asked;
  const [body, setBody] = useState<MessageBody | undefined>(() => mc.peekBody(messageId, held ? "block" : undefined));
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const [loadingImages, setLoadingImages] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    const ctrl = new AbortController();
    const got = (b: MessageBody) => {
      setBody(b);
      setError(null);
      if (remote) setLoadingImages(false);
    };
    const now = mc.peekBody(messageId, remote);
    if (now) got(now);
    const off = mc.subscribeBody(messageId, remote, got);
    mc.getBody(messageId, remote, ctrl.signal)
      .then(got)
      .catch((e: unknown) => {
        if (ctrl.signal.aborted) return;
        setError(e);
        setLoadingImages(false);
      });
    return () => {
      ctrl.abort();
      off();
    };
  }, [messageId, remote, enabled, attempt, mc]);
  return {
    body,
    error,
    retry: () => {
      setError(null);
      setAttempt((a) => a + 1);
    },
    loadingImages,
    loadImages: () => {
      setLoadingImages(true);
      setRemote("load");
    },
  };
}

function printConversation() {
  printMail();
}

/** The message as plain text (`?format=text`), for "Show as plain text". */
function useTextBody(messageId: ID, enabled: boolean, html: MessageBody | undefined) {
  const mc = useMC();
  const [state, setState] = useState<{ body?: MessageBody; error?: unknown } | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    if (!enabled) return;
    const ctrl = new AbortController();
    setState(null);
    mc.api.messages
      .textBody(messageId, ctrl.signal)
      .then((body) => setState({ body }))
      .catch((error: unknown) => !ctrl.signal.aborted && setState({ error }));
    return () => ctrl.abort();
  }, [enabled, messageId, mc, attempt]);
  // An older Hub answers with the usual body: its text part, else the HTML's text.
  let text = state?.body?.text;
  if (state?.body && !text && state.body.html) text = htmlToText(state.body.html);
  if (state?.error && html?.text) text = html.text;
  return { text, quoteLine: state?.body?.text ? state.body.quoteLine : undefined, error: text === undefined ? state?.error : undefined, loading: !state, retry: () => setAttempt((a) => a + 1) };
}

interface CardProps {
  m: Message;
  thread: ThreadSummary;
  expanded: boolean;
  isLast: boolean;
  /** Every message id of the conversation, in order, and this one's place (for "Mark as unread from here"). */
  allIds: readonly ID[];
  index: number;
  onToggle: (id: ID) => void;
}

const MessageCard = memo(function MessageCard({ m, expanded, onToggle, thread, isLast, allIds, index }: CardProps) {
  const fmt = useDateFormat();
  const me = useMyEmails();
  const actions = useThreadActions();
  const theme = useResolvedTheme();
  const contacts = useCollection("contact");
  const mailboxes = useCollection("mailbox");
  const kReply = useShortcutKeys("thread.reply");
  const kReplyAll = useShortcutKeys("thread.replyAll");
  const kForward = useShortcutKeys("thread.forward");
  const scamCheck = useHasCapability("scamCheck");
  const risk = scamCheck && !me.includes(m.from.email.toLowerCase()) ? m.risk : undefined;
  const held = risk === "dangerous";
  const { body, error, retry, loadImages, loadingImages } = useBody(m.id, expanded, held);
  const mc = useMC();
  const aiReady = useAiReady();
  const screeningReady = useScreeningReady();
  const zoom = readingZoom.useStore((s) => s.zoom);
  // Session only: the next time the message opens formatted again.
  const [plain, setPlain] = useState(false);
  const textBody = useTextBody(m.id, expanded && plain, body);
  const [translation, setTranslation] = useState<Translation | null>(null);
  const translate = () => {
    setTranslation({ status: "loading" });
    void translateMessage(mc, m.id).then(setTranslation);
  };
  const canReact = useHasCapability("reactions");
  const [sourceOpen, setSourceOpen] = useState(false);
  const [aboutOpen, setAboutOpen] = useState(false);
  const [showQuote, setShowQuote] = useState(false);
  const [hasQuote, setHasQuote] = useState(false);
  const fromMe = me.includes(m.from.email.toLowerCase());
  // "Always load from amazon.de": offered for company domains, never for gmail.com and the like.
  const site = siteDomainOf(m.from.email);
  const senderDomain = site && site.includes(".") && !isFreemailDomain(site) ? site : null;
  const sender = m.from.email.toLowerCase();
  const contact = useMemo(() => {
    for (const c of contacts.values()) if (c.emails.some((e) => e.toLowerCase() === sender)) return c;
    return undefined;
  }, [contacts, sender]);
  const vip = contact?.vip ?? (thread.isVip && !fromMe && thread.participants.length === 1);
  const mailbox = mailboxes.get(m.mailboxId);
  const name = fromMe ? (m.from.name ?? t("me")) : m.from.name || m.from.email || t("Unknown sender");
  const reply = (mode: "reply" | "replyAll" | "forward") => openCompose({ prefill: { mode, messageId: m.id }, threadId: thread.id });
  const toggle = () => onToggle(m.id);
  const [reportPhishing, reportDialog] = useReportPhishing();
  const privacy = body ? privacyText(body) : null;
  // When the sender stays in view, the tracker line stays with them.
  const headStays = useReadingHead() === "sender";
  const privacyLine = privacy && (
    <div className="msg-privacy">
      <ShieldCheck aria-hidden /> <span>{privacy}</span>
    </div>
  );

  if (!expanded) {
    return (
      <button type="button" className="msg msg-collapsed" onClick={toggle} aria-expanded={false} aria-label={[t("Message from {name}, {when}. Show it", { name, when: fmt.full(m.date) }), risk ? riskName(risk) : null].filter(Boolean).join(" ")}>
        <SenderAvatar m={m} size={26} />
        {risk && <RiskMark risk={risk} />}
        <span className="msg-c-from">{fromMe ? t("me") : name}</span>
        <span className="msg-c-snippet">{m.snippet}</span>
        <time className="msg-c-date tabular" dateTime={m.date}>
          {fmt.list(m.date)}
        </time>
      </button>
    );
  }

  // Every received message: the address with the part that says who owns it in bold.
  const address = fromMe ? m.from.email : <SenderAddress email={m.from.email} senderDomain={m.senderDomain} />;
  const who = (
    <>
      <SenderAvatar m={m} size={34} />
      <span className="msg-who">
        <span className={cx("msg-from", !fromMe && !contact && !!m.senderDomain && "is-unknown")}>
          {isLast && !fromMe ? (
            <PersonTrigger address={m.from} className="msg-name">
              {m.from.name || !m.from.email ? name : address}
            </PersonTrigger>
          ) : (
            <span className="msg-name">{m.from.name || !m.from.email ? name : address}</span>
          )}
          {vip && <Crown className="msg-vip" role="img" aria-label={t("VIP")} />}
          {m.from.name && <span className="msg-email">{address}</span>}
        </span>
        <span className="msg-to">
          <span className="msg-to-names">{isLast ? <RecipientsLinks m={m} me={me} /> : recipientsLine(m, me)}</span>
          {mailbox && (
            <span className="msg-via" style={{ "--dot": mailbox.color } as React.CSSProperties}>
              <span className="dot" /> {mailbox.email}
            </span>
          )}
        </span>
      </span>
    </>
  );

  return (
    <article className={cx("msg", !m.seen && "is-unread")} aria-label={t("Message from {name}", { name })} data-msg-id={m.id}>
      {/* What stays in view while the message scrolls (Settings, Appearance, "Above the message"). */}
      <div className="msg-stick">
      {/* Dragged out of the window, the message becomes an .eml file. */}
      <header
        className="msg-head"
        // Dragging the header out saves the message as .eml (Chromium); only where the browser
        // can fetch the file itself, so the header text stays selectable everywhere else.
        draggable={canDragOut(mc) || undefined}
        onDragStart={(e) => dragMessageOut(e, mc, m)}
      >
        {isLast ? (
          <div className="msg-head-main">{who}</div>
        ) : (
          <button type="button" className="msg-head-main msg-head-toggle" onClick={toggle} aria-expanded aria-label={t("Message from {name}. Hide it", { name })}>
            {who}
          </button>
        )}
        <div className="msg-side">
          {body?.signature && <SignatureBadge sig={body.signature} />}
          <time className="msg-date tabular" dateTime={m.date}>
            {fmt.full(m.date)}
          </time>
          <MessageDetails m={m} date={fmt.full(m.date)} />
          {canReact && !fromMe && !m.listUnsubscribe && <ReactButton m={m} gmail={mailbox?.provider === "gmail"} />}
          <IconButton size="sm" label={isLast ? t("Reply") : t("Reply to this message")} keys={isLast ? kReply : undefined} onClick={() => reply("reply")}>
            <Reply />
          </IconButton>
          <Menu>
            <MenuTrigger asChild>
              <IconButton size="sm" label={t("More actions for this message")}>
                <MoreHorizontal />
              </IconButton>
            </MenuTrigger>
            <MenuContent align="end">
              <MenuItem icon={<Reply />} right={isLast && kReply ? <Keys keys={kReply} /> : undefined} onSelect={() => reply("reply")}>
                {t("Reply")}
              </MenuItem>
              <MenuItem icon={<ReplyAll />} right={isLast && kReplyAll ? <Keys keys={kReplyAll} /> : undefined} onSelect={() => reply("replyAll")}>
                {t("Reply all")}
              </MenuItem>
              <MenuItem icon={<Forward />} right={isLast && kForward ? <Keys keys={kForward} /> : undefined} onSelect={() => reply("forward")}>
                {t("Forward")}
              </MenuItem>
              <MenuSep />
              <MenuItem icon={<Mail />} onSelect={() => actions.markUnreadFrom(allIds.slice(index), thread.id)}>
                {isLast ? t("Mark as unread") : t("Mark as unread from here")}
              </MenuItem>
              <MenuItem icon={<Copy />} onSelect={() => void copyWithToast(formatAddress(m.from), t("Address copied"))}>
                {t("Copy sender address")}
              </MenuItem>
              {!fromMe && (
                <MenuItem icon={<UserRound />} onSelect={() => setAboutOpen(true)}>
                  {t("About {name}", { name })}
                </MenuItem>
              )}
              {!fromMe && (
                <MenuItem icon={<Crown />} onSelect={() => actions.vip(m.from.email, !vip)}>
                  {vip ? t("Remove from VIPs") : t("Mark sender as VIP")}
                </MenuItem>
              )}
              <MenuSep />
              {plain ? (
                <MenuItem icon={<TextQuote />} onSelect={() => setPlain(false)}>
                  {t("Show formatted")}
                </MenuItem>
              ) : (
                <MenuItem icon={<TextQuote />} onSelect={() => setPlain(true)}>
                  {t("Show as plain text")}
                </MenuItem>
              )}
              {aiReady && (
                <MenuItem icon={<Languages />} onSelect={translation ? () => setTranslation(null) : translate}>
                  {translation ? t("Show original") : t("Translate")}
                </MenuItem>
              )}
              {screeningReady && !fromMe && (
                <MenuItem icon={<ShieldQuestion />} onSelect={() => void checkWithAi(mc, m.id)}>
                  {t("Check with AI")}
                </MenuItem>
              )}
              <MenuItem icon={<Code />} onSelect={() => setSourceOpen(true)}>
                {t("View source")}
              </MenuItem>
              <MenuItem icon={<Download />} onSelect={() => void downloadEml(mc, m)}>
                {t("Download .eml")}
              </MenuItem>
              <MenuSep />
              <MenuItem icon={<Printer />} onSelect={() => printMail({ messageId: m.id })}>
                {t("Print this message")}
              </MenuItem>
              <MenuItem icon={<FileDown />} onSelect={() => printMail({ messageId: m.id, pdf: true })}>
                {t("Save as PDF")}
              </MenuItem>
              <MenuItem icon={<Printer />} onSelect={printConversation}>
                {t("Print conversation")}
              </MenuItem>
              <MenuSep />
              <MenuItem icon={<Trash2 />} onSelect={() => actions.trashMessage(m.id, thread.id)}>
                {t("Move this message to Trash")}
              </MenuItem>
              {!fromMe && (
                <MenuItem icon={<ShieldAlert />} danger onSelect={() => reportPhishing([thread.id], [m.mailboxId])}>
                  {t("Report phishing…")}
                </MenuItem>
              )}
              {!fromMe && (
                <MenuItem icon={<Ban />} danger onSelect={() => actions.block(m.from.email)}>
                  {t("Block {email}", { email: m.from.email })}
                </MenuItem>
              )}
            </MenuContent>
          </Menu>
        </div>
      </header>
      {headStays && privacyLine}
      </div>

      {risk && (
        <RiskBanner
          m={m}
          risk={risk}
          onSpam={mc.store.get("folder", m.folderIds[0] ?? "")?.role === "spam" ? undefined : () => actions.spam([thread.id], true)}
          onSafe={() => actions.markSafe([thread.id])}
        />
      )}

      {!risk && !m.markedSafe && m.warnings.some((w) => w.kind !== "first_time_sender") && (
        <div className="banner banner-danger msg-warning" role="alert">
          <TriangleAlert aria-hidden />
          <div className="banner-body">
            <strong>{t("Be careful with this message.")}</strong>
            {/* Every kind but the first-time notice is a danger, known or not (newer Hubs add kinds; the Hub words them). */}
            <ul className="warn-list">
              {m.warnings
                .filter((w) => w.kind !== "first_time_sender")
                .map((w, i) => (
                  <li key={i}>{w.message?.trim() || t("Something about this message doesn't look right.")}</li>
                ))}
            </ul>
            {!fromMe && (
              <div className="banner-actions">
                <button type="button" className="btn btn-sm" onClick={() => reportPhishing([thread.id], [m.mailboxId])}>
                  <ShieldAlert aria-hidden /> {t("Report phishing…")}
                </button>
              </div>
            )}
          </div>
        </div>
      )}

      {!headStays && privacyLine}

      {m.invite && <InviteCard invite={m.invite} messageId={m.id} />}

      {!fromMe && <ReadReceiptBanner m={m} body={body} />}

      {body?.remoteContent === "blocked" && !held && (
        <div className="banner remote-banner">
          <ShieldAlert aria-hidden />
          <div className="banner-body">
            {t("Images are hidden so the sender can't see when you read this.")}
            <div className="banner-actions">
              <button type="button" className="btn btn-sm" onClick={loadImages} disabled={loadingImages} aria-busy={loadingImages}>
                {loadingImages && <Spinner size={12} />} {loadingImages ? t("Loading images…") : t("Load images")}
              </button>
              {!fromMe && m.from.email && (
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  disabled={loadingImages}
                  onClick={() => {
                    actions.allowImages(m.from.email);
                    loadImages();
                  }}
                >
                  {t("Always load images from {sender}", { sender: m.from.email })}
                </button>
              )}
              {!fromMe && senderDomain && (
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  disabled={loadingImages}
                  onClick={() => {
                    actions.allowImagesFromDomain(senderDomain);
                    loadImages();
                  }}
                >
                  {t("Always load from {domain}", { domain: senderDomain })}
                </button>
              )}
            </div>
          </div>
        </div>
      )}

      {translation && <TranslationBar tr={translation} onOriginal={() => setTranslation(null)} onRetry={translate} />}
      {plain && !translation && (
        <div className="view-bar" role="status">
          <TextQuote aria-hidden />
          <span className="view-bar-text">{t("Plain text")}</span>
          <button type="button" className="link-btn" onClick={() => setPlain(false)}>
            {t("Show formatted")}
          </button>
        </div>
      )}

      <div className="msg-body" style={zoom !== 1 ? ({ zoom } as React.CSSProperties) : undefined}>
        {translation?.status === "done" ? (
          <TextBody text={translation.text ?? ""} held={held} />
        ) : plain ? (
          textBody.text !== undefined ? (
            <TextBody text={textBody.text} quoteLine={textBody.quoteLine} held={held} />
          ) : textBody.error ? (
            <div className="msg-error" role="alert">
              <p>{t("Couldn't load this message. {reason}", { reason: errorText(textBody.error) })}</p>
              <button type="button" className="btn btn-sm" onClick={textBody.retry}>
                {t("Try again")}
              </button>
            </div>
          ) : (
            <div className="msg-loading" aria-busy="true" aria-label={t("Loading the message")}>
              <div className="skeleton" style={{ width: "72%", height: 12 }} />
              <div className="skeleton" style={{ width: "54%", height: 12 }} />
            </div>
          )
        ) : null}
        {!translation?.text && !plain && !body && !error && (
          <div className="msg-loading" aria-busy="true" aria-label={t("Loading the message")}>
            <div className="skeleton" style={{ width: "72%", height: 12 }} />
            <div className="skeleton" style={{ width: "88%", height: 12 }} />
            <div className="skeleton" style={{ width: "54%", height: 12 }} />
          </div>
        )}
        {!translation?.text && !plain && error && !body ? (
          <div className="msg-error" role="alert">
            <p>{m.bodyState === "unavailable" ? t("This message's content isn't available from your mail provider.") : t("Couldn't load this message. {reason}", { reason: errorText(error) })}</p>
            {m.bodyState !== "unavailable" && (
              <button type="button" className="btn btn-sm" onClick={retry}>
                {t("Try again")}
              </button>
            )}
          </div>
        ) : null}
        {body?.encrypted && <EncryptedNotice kind={body.encrypted} />}
          {translation?.status === "done" || plain ? null : body?.html ? (
          <MailBody html={body.html} dark={theme === "dark"} title={m.subject || t("Message")} showQuote={showQuote} held={held} onQuote={setHasQuote} />
        ) : body?.text ? (
          <TextBody text={body.text} quoteLine={body.quoteLine} held={held} />
        ) : null}
        {!plain && translation?.status !== "done" && body?.html && hasQuote && (
          <button type="button" className="quote-toggle msg-quote-toggle" onClick={() => setShowQuote((s) => !s)} aria-expanded={showQuote}>
            <MoreHorizontal aria-hidden />
            <span className="sr-only">{showQuote ? t("Hide quoted text") : t("Show quoted text")}</span>
          </button>
        )}
      </div>

      <ReactionChips m={m} me={me} />
      <AttachmentList attachments={m.attachments} hasInvite={!!m.invite} messageId={m.id} subject={m.subject} />
      <SourceDialog open={sourceOpen} onOpenChange={setSourceOpen} messageId={m.id} />
      {reportDialog}
      <Dialog open={aboutOpen} onOpenChange={setAboutOpen} title={name}>
        {aboutOpen && <PersonCardBody address={m.from} onDone={() => setAboutOpen(false)} />}
      </Dialog>
    </article>
  );
});

function SourceDialog({ open, onOpenChange, messageId }: { open: boolean; onOpenChange: (o: boolean) => void; messageId: ID }) {
  const mc = useMC();
  const [state, setState] = useState<{ raw?: string; error?: unknown } | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    if (!open) return;
    setState(null);
    const ctrl = new AbortController();
    mc.api.messages
      .raw(messageId)
      .then((raw) => !ctrl.signal.aborted && setState({ raw }))
      .catch((error: unknown) => !ctrl.signal.aborted && setState({ error }));
    return () => ctrl.abort();
  }, [open, messageId, mc, attempt]);
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t("Message source")} wide>
      {state === null ? (
        <Spinner label={t("Loading the source")} />
      ) : state.error ? (
        <div className="msg-error" role="alert">
          <p>{t("Couldn't load the source. {reason}", { reason: errorText(state.error) })}</p>
          <button type="button" className="btn btn-sm" onClick={() => setAttempt((a) => a + 1)}>
            {t("Try again")}
          </button>
        </div>
      ) : (
        <pre className="source-pre">{state.raw}</pre>
      )}
    </Dialog>
  );
}

function AiSummary({ threadId }: { threadId: ID }) {
  const mc = useMC();
  const [state, setState] = useState<{ status: "idle" | "loading" | "done" | "error"; text?: string; error?: unknown }>({ status: "idle" });
  const run = () => {
    setState({ status: "loading" });
    mc.api.ai
      .summarize(threadId)
      .then((r) => setState({ status: "done", text: r.summary }))
      .catch((error: unknown) => setState({ status: "error", error }));
  };
  if (state.status === "idle")
    return (
      <button type="button" className="btn btn-sm btn-ghost ai-btn" onClick={run}>
        <Sparkles aria-hidden /> {t("Summarize")}
      </button>
    );
  return (
    <div className={cx("ai-summary", state.status === "error" && "is-error")} aria-live="polite">
      <Sparkles aria-hidden />
      <div>
        {state.status === "loading" ? (
          <Spinner size={14} label={t("Summarizing")} />
        ) : state.status === "error" ? (
          <>
            {t("Couldn't summarize this conversation. {reason}", { reason: errorText(state.error) })}{" "}
            <button type="button" className="link-btn" onClick={run}>
              {t("Try again")}
            </button>
          </>
        ) : (
          state.text
        )}
      </div>
      <IconButton size="sm" label={t("Dismiss summary")} onClick={() => setState({ status: "idle" })}>
        <X />
      </IconButton>
    </div>
  );
}

const isDone = (s: { loaded: boolean; nextCursor: string | null }) => s.loaded && !s.nextCursor;

function ThreadToolbar({ thread }: { thread: ThreadSummary }) {
  const mc = useMC();
  const actions = useThreadActions();
  const canCleanUp = useHasCapability("threadCleanup");
  const route = useMailRoute();
  const folders = useCollection("folder");
  const counts = useSingleton("counts");
  const [confirm, confirmDialog] = useConfirm();
  const [reportPhishing, reportDialog] = useReportPhishing();
  const [cleanUp, cleanUpDialog] = useCleanUp();
  const k = {
    back: useShortcutKeys("nav.back"),
    archive: useShortcutKeys("thread.archive"),
    trash: useShortcutKeys("thread.trash"),
    snooze: useShortcutKeys("thread.snooze"),
    move: useShortcutKeys("thread.move"),
    tag: useShortcutKeys("thread.tag"),
    star: useShortcutKeys("thread.star"),
    unread: useShortcutKeys("thread.unread"),
    pin: useShortcutKeys("thread.pin"),
    followUp: useShortcutKeys("thread.followUp"),
    mute: useShortcutKeys("thread.mute"),
    spam: useShortcutKeys("thread.spam"),
    prev: useShortcutKeys("nav.prev"),
    next: useShortcutKeys("nav.next"),
  };
  // Message lists (conversations off): the toolbar acts on the message whose row opened this.
  const focusedId = ui.useStore((s) => s.focusedId);
  const rowKey = openRowKey(mc.store, thread.id, focusedId) ?? thread.id;
  const ids = [rowKey];
  const roles = thread.folderIds.map((f) => folders.get(f)?.role ?? "");
  const inTrash = roles.includes("trash") || route.view === "trash";
  const inSpam = roles.includes("spam") || route.view === "spam";
  const listIds = ui.useStore((s) => s.listIds);
  const complete = useListSelect(route.query, isDone);
  const idx = listIds.indexOf(rowKey);
  const total = viewTotal({ view: route.view, split: route.split, mailbox: route.mailbox, counts, loaded: listIds.length, complete, narrowed: !!route.query.filter || route.query.unit === "message" });
  const pos = positionOf(idx, listIds.length, total, complete);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const goTo = (id: ID | undefined) => {
    if (!id) return;
    openRow(mc.store, route, id, true);
  };
  const older = () => {
    if (idx < 0) return;
    if (idx < listIds.length - 1) return goTo(listIds[idx + 1]);
    if (complete) return;
    // The last loaded one: load the next page, then go on.
    setLoadingOlder(true);
    const q = route.query;
    void mc.cache.loadMore(q).finally(() => {
      setLoadingOlder(false);
      const now = mc.cache.getState(q).ids;
      goTo(now[now.indexOf(rowKey) + 1]);
    });
  };
  const snoozed = !!thread.snoozedUntil && Date.parse(thread.snoozedUntil) > Date.now();
  const deleteForever = () =>
    confirm({
      title: t("Delete this conversation forever?"),
      description: t("It is removed from your mail provider too. This can't be undone."),
      confirmLabel: t("Delete forever"),
      run: () => actions.deleteForever(ids),
    });
  return (
    <div className="reading-toolbar drag-region" role="toolbar" aria-label={t("Conversation actions")}>
      <IconButton className="reading-back" label={t("Back to list")} keys={k.back} onClick={() => route.closeThread()}>
        <ArrowLeft />
      </IconButton>
      {(route.view === "search" ? (rowSummary(mc.store, rowKey)?.inInbox ?? thread.inInbox) : thread.inInbox) ? (
        <IconButton label={t("Archive")} keys={k.archive} onClick={() => actions.archive(ids)}>
          <Archive />
        </IconButton>
      ) : (
        <IconButton label={t("Move to Inbox")} onClick={() => actions.moveToInbox(ids)}>
          <Inbox />
        </IconButton>
      )}
      {inTrash || inSpam ? (
        <IconButton label={t("Delete forever")} onClick={deleteForever}>
          <Trash2 />
        </IconButton>
      ) : (
        <IconButton label={t("Move to Trash")} keys={k.trash} onClick={() => actions.trash(ids)}>
          <Trash2 />
        </IconButton>
      )}
      <IconButton label={snoozed ? t("Change snooze") : t("Snooze")} keys={k.snooze} active={snoozed} onClick={() => ui.set({ picker: { kind: "snooze", threadIds: ids } })}>
        <AlarmClock />
      </IconButton>
      <IconButton label={t("Move to folder")} keys={k.move} onClick={() => ui.set({ picker: { kind: "move", threadIds: ids } })}>
        <FolderInput />
      </IconButton>
      <IconButton label={t("Tag")} keys={k.tag} onClick={() => ui.set({ picker: { kind: "tag", threadIds: ids } })}>
        <TagIcon />
      </IconButton>
      <IconButton label={thread.flagged ? t("Remove star") : t("Star")} keys={k.star} active={thread.flagged} aria-pressed={thread.flagged} onClick={() => actions.star(ids)}>
        <Star />
      </IconButton>
      <Menu>
        <MenuTrigger asChild>
          <IconButton label={t("More actions")}>
            <MoreHorizontal />
          </IconButton>
        </MenuTrigger>
        <MenuContent align="start">
          <MenuItem icon={<Mail />} right={k.unread ? <Keys keys={k.unread} /> : undefined} onSelect={() => actions.markRead(ids, false)}>
            {t("Mark as unread")}
          </MenuItem>
          <FlagSubmenu ids={ids} actions={actions} />
          <ColorSubmenu ids={ids} actions={actions} />
          <MenuItem icon={<Pin />} right={k.pin ? <Keys keys={k.pin} /> : undefined} onSelect={() => actions.pin(ids)}>
            {thread.pinned ? t("Unpin") : t("Pin to the top of the Inbox")}
          </MenuItem>
          <MenuItem icon={<BellRing />} right={k.followUp ? <Keys keys={k.followUp} /> : undefined} onSelect={() => ui.set({ picker: { kind: "followUp", threadIds: ids } })}>
            {thread.followUpAt ? t("Change follow-up…") : t("Set a follow-up…")}
          </MenuItem>
          {!thread.muted && (
            <MenuItem icon={thread.notifyReplies ? <BellOff /> : <Bell />} onSelect={() => actions.notifyReplies(ids, !thread.notifyReplies)}>
              {thread.notifyReplies ? t("Stop notifying") : t("Notify me about replies")}
            </MenuItem>
          )}
          <MenuItem icon={<BellOff />} right={k.mute ? <Keys keys={k.mute} /> : undefined} onSelect={() => actions.mute(ids)}>
            {thread.muted ? t("Unmute") : t("Mute conversation")}
          </MenuItem>
          {canCleanUp && thread.messageCount >= 3 && !inTrash && (
            <MenuItem icon={<WandSparkles />} onSelect={() => void cleanUp(thread.id)}>
              {t("Clean up conversation")}
            </MenuItem>
          )}
          <MenuSep />
          {!inSpam && (
            <MenuItem icon={<ShieldAlert />} onSelect={() => reportPhishing(ids, thread.mailboxIds)}>
              {t("Report phishing…")}
            </MenuItem>
          )}
          {inSpam ? (
            <MenuItem icon={<Inbox />} onSelect={() => actions.spam(ids, false)}>
              {t("Not spam")}
            </MenuItem>
          ) : (
            <MenuItem icon={<ShieldAlert />} right={k.spam ? <Keys keys={k.spam} /> : undefined} onSelect={() => actions.spam(ids, true)}>
              {t("Report spam")}
            </MenuItem>
          )}
          {(inTrash || inSpam) && (
            <MenuItem icon={<Trash2 />} danger onSelect={deleteForever}>
              {t("Delete forever…")}
            </MenuItem>
          )}
          <MenuSep />
          <MenuItem icon={<Printer />} onSelect={printConversation}>
            {t("Print conversation")}
          </MenuItem>
          {desktop && (
            <MenuItem icon={<ExternalLink />} onSelect={() => window.open(new URL(viewPath(route.view, { threadId: thread.id, q: route.q, mailbox: route.mailbox, split: route.split }), location.href).href, "_blank")}>
              {t("Open in new window")}
            </MenuItem>
          )}
        </MenuContent>
      </Menu>
      <QuickStepsToolbar threadIds={ids} />
      <span className="grow" />
      {pos && (
        <span className="reading-pos tabular" aria-label={t("Conversation {at} of {of}", { at: formatCount(pos.at), of: pos.more ? `${formatCount(pos.of)}+` : formatCount(pos.of) })}>
          {t("{at} of {of}", { at: formatCount(pos.at), of: pos.more ? `${formatCount(pos.of)}+` : formatCount(pos.of) })}
        </span>
      )}
      <IconButton label={t("Newer")} keys={k.prev} disabled={idx <= 0} onClick={() => goTo(listIds[idx - 1])}>
        <ChevronUp />
      </IconButton>
      <IconButton label={t("Older")} keys={k.next} disabled={idx < 0 || (idx >= listIds.length - 1 && complete) || loadingOlder} aria-busy={loadingOlder} onClick={older}>
        {loadingOlder ? <Spinner size={14} /> : <ChevronDown />}
      </IconButton>
      {confirmDialog}
      {reportDialog}
      {cleanUpDialog}
    </div>
  );
}

/** Mail this app can't decrypt: one sentence says so and what can open it. */
function EncryptedNotice({ kind }: { kind: "smime" | "pgp" }) {
  return (
    <div className="banner msg-encrypted" role="note">
      <Lock aria-hidden />
      <div className="banner-body">
        {kind === "smime"
          ? t("This message is encrypted and Postern can't open it. Open it with a mail program that has your certificate, such as Apple Mail or Outlook.")
          : t("This message is encrypted and Postern can't open it. Open it with a program that has your PGP key, such as Thunderbird.")}
      </div>
    </div>
  );
}

/** The conversation's subject: at most three lines; a longer one opens with a click. */
function ThreadSubject({ subject }: { subject: string }) {
  const ref = useRef<HTMLHeadingElement>(null);
  const [openFor, setOpenFor] = useState<string | null>(null);
  const [cut, setCut] = useState(false);
  const open = openFor === subject;
  useEffect(() => {
    const el = ref.current;
    if (!el || open) return;
    const measure = () => setCut(el.scrollHeight > el.clientHeight + 2);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    return () => watch.disconnect();
  }, [subject, open]);
  const can = cut || open;
  const toggle = () => setOpenFor(open ? null : subject);
  return (
    <h1
      ref={ref}
      className={cx("thread-subject display", !open && "is-clamped", can && "can-open")}
      dir="auto"
      title={cut && !open ? subject : undefined}
      tabIndex={can ? 0 : undefined}
      aria-expanded={can ? open : undefined}
      onClick={can ? toggle : undefined}
      onKeyDown={
        can
          ? (e) => {
              if (e.key !== "Enter" && e.key !== " ") return;
              e.preventDefault();
              e.stopPropagation();
              toggle();
            }
          : undefined
      }
    >
      {subject}
    </h1>
  );
}

const NO_MESSAGES: readonly Message[] = [];
const visibleCache = new WeakMap<readonly Message[], readonly Message[]>();
/**
 * Prints once the messages to print have drawn: no body still loading, images and fonts in, and
 * the sandboxed frames sized (they measure themselves on the next frames). Gives up waiting after
 * 10 seconds and prints what is there. `only`: print just that message.
 */
function printWhenReady(only: ID | null, pdf: boolean): () => void {
  let stopped = false;
  const started = Date.now();
  const body = document.body;
  const target = () => (only ? document.querySelector<HTMLElement>(`.reading-pane .msg[data-msg-id="${CSS.escape(only)}"]`) : document.querySelector<HTMLElement>(".reading-pane .msgs"));
  const ready = () => {
    const root = target();
    if (!root) return false;
    // Every body fetched and every frame loaded with its pictures (printReady), then the rest.
    if (!printable(snapshot(root)) || root.querySelector('[aria-busy="true"]')) return false;
    for (const img of root.querySelectorAll("img")) if (!img.complete) return false;
    for (const host of root.querySelectorAll(".mail-inline")) {
      for (const img of host.shadowRoot?.querySelectorAll("img") ?? []) if (!img.complete) return false;
    }
    return true;
  };
  const cleanup = () => {
    body.classList.remove("is-printing", "is-printing-one");
    document.querySelector(".msg.is-print-target")?.classList.remove("is-print-target");
    window.removeEventListener("afterprint", cleanup);
  };
  if (pdf) toast(t("Choose “Save as PDF” as the printer."), { id: "print-pdf", duration: 6000 });
  cleanup();
  const tick = () => {
    if (stopped) return;
    if (!ready() && Date.now() - started < 10_000) {
      setTimeout(tick, 100);
      return;
    }
    body.classList.add("is-printing");
    if (only) {
      body.classList.add("is-printing-one");
      target()?.classList.add("is-print-target");
    }
    // Two frames for the frames to take their measured height, then fonts.
    requestAnimationFrame(() =>
      requestAnimationFrame(() => {
        void (document.fonts?.ready ?? Promise.resolve()).then(() => {
          if (stopped) return;
          // The print classes only act on paper (@media print): left until afterprint.
          window.addEventListener("afterprint", cleanup);
          window.print();
        });
      }),
    );
  };
  setTimeout(tick, 50);
  return () => {
    stopped = true;
  };
}

/** The messages a conversation shows: reaction mails appear as reactions on their message instead. */
function visibleMessages(list: readonly Message[] | undefined): readonly Message[] {
  if (!list) return NO_MESSAGES;
  let out = visibleCache.get(list);
  if (!out) {
    const shown = list.filter((m) => !m.isReaction);
    out = shown.length ? shown : list;
    visibleCache.set(list, out);
  }
  return out;
}

const NO_IDS: readonly ID[] = [];
const idCache = new WeakMap<readonly Message[], readonly ID[]>();
/** The ids of a message list, the same array for the same list (the store keeps the list's identity). */
function messageIds(list: readonly Message[] | undefined): readonly ID[] {
  if (!list) return NO_IDS;
  let ids = idCache.get(list);
  if (!ids) {
    ids = list.map((m) => m.id);
    idCache.set(list, ids);
  }
  return ids;
}

type Rendered = { kind: "msg"; m: Message; i: number } | { kind: "more"; n: number };

function ThreadView({ threadId }: { threadId: ID }) {
  const mc = useMC();
  const settings = useSettings();
  const route = useMailRoute();
  const thread = useThread(threadId);
  const messages = useThreadMessages(threadId);
  const fmt = useDateFormat();
  const actions = useThreadActions();
  const tags = useCollection("tag");
  const mailboxes = useCollection("mailbox");
  const drafts = useCollection("draft");
  const aiAvailable = useHasCapability("ai") && settings.aiEnabled;
  const kReply = useShortcutKeys(settings.defaultReply === "replyAll" ? "thread.replyAll" : "thread.reply");
  const [status, setStatus] = useState<"loading" | "ready" | "error" | "gone">(messages ? "ready" : "loading");
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const [expanded, setExpanded] = useState<Set<ID> | null>(null);
  const [showAll, setShowAll] = useState(false);
  const markedRef = useRef(false);
  const headMode = useReadingHead();
  const [stickRef, stickHeight] = useStickyHeight();
  const windows = compose.useStore((s) => s.windows);
  const inlineComposers = windows.filter((w) => w.threadId === threadId && !w.full);
  const listIds = ui.useStore((s) => s.listIds);

  // What is on this device shows at once; the request only brings it up to date.
  useEffect(() => {
    const ctrl = new AbortController();
    mc.loadThread(threadId, ctrl.signal)
      .then(() => {
        setStatus("ready");
        setError(null);
      })
      .catch((e: unknown) => {
        if (ctrl.signal.aborted) return;
        if (mc.store.threadMessages(threadId)) {
          setStatus("ready");
          return;
        }
        const code = (e as { code?: string; status?: number } | null)?.code;
        const httpStatus = (e as { status?: number } | null)?.status;
        setError(e);
        setStatus(code === "not_found" || httpStatus === 404 ? "gone" : "error");
      });
    return () => ctrl.abort();
  }, [threadId, mc, attempt]);

  // Messages that arrive by another way (restored, prefetched, the change feed) end the wait too.
  useEffect(() => {
    if (messages && status === "loading") setStatus("ready");
  }, [messages, status]);

  // The conversations next to this one are fetched ahead: J / K open them without waiting.
  useEffect(() => {
    const key = openRowKey(mc.store, threadId) ?? threadId;
    for (const id of neighbours(listIds, key)) {
      const tid = rowThreadId(mc.store, id);
      if (tid !== threadId) mc.prefetchThread(tid);
    }
  }, [listIds, threadId, mc]);

  // Mark as read per settings (once per open). Depends on "is it unread", not on the summary
  // object, which is replaced by every refresh and would restart the 2 s wait.
  const unread = (thread?.unreadCount ?? 0) > 0;
  // Opened from a message row (conversations off): that message, not the whole conversation.
  const openMessageId = ui.useStore((s) => s.openMessageId);
  const ownMessage = openMessageId && messages?.some((m) => m.id === openMessageId) ? openMessageId : null;
  // Opened from Sent: the conversation opens at the user's own message, not at a later reply.
  const sentMessageId = route.view === "sent" && !ownMessage ? thread?.sentMessageId : undefined;
  const sentMessage = sentMessageId && messages?.some((m) => m.id === sentMessageId) ? sentMessageId : null;
  const openAt = ownMessage ?? sentMessage;
  useEffect(() => {
    if (status !== "ready" || !unread || markedRef.current) return;
    if (settings.markReadOnOpen === "never") return;
    const doMark = () => {
      markedRef.current = true;
      if (ownMessage) {
        if (mc.store.get("message", ownMessage)?.seen === false) mc.commands.markMessagesRead([ownMessage], true);
        const row = mc.store.get("messageRow", ownMessage);
        if (row && row.unreadCount > 0) mc.store.upsert("messageRow", { ...row, unreadCount: 0 });
      } else mc.commands.markRead([threadId], true);
    };
    if (settings.markReadOnOpen === "immediately") doMark();
    else {
      const timer = setTimeout(doMark, 2000);
      return () => clearTimeout(timer);
    }
  }, [status, unread, settings.markReadOnOpen, mc, threadId, ownMessage]);

  // Initial expansion: the last message, anything unread, and the message a message row opened.
  // Conversations off on a Hub without message lists: every message open, as before.
  const listPower = useHasCapability("listPower");
  const openAll = !settings.conversationView && !listPower;
  useEffect(() => {
    if (!messages || expanded) return;
    const s = new Set<ID>();
    messages.forEach((m, i) => {
      if ((i === messages.length - 1 && !sentMessage) || !m.seen || m.id === openAt || openAll) s.add(m.id);
    });
    setExpanded(s);
  }, [messages, expanded, openAt, sentMessage, openAll]);

  // A message to open at (a message list row, or Sent): unfold it and bring it into view.
  useEffect(() => {
    if (!openAt) return;
    const all = mc.store.threadMessages(threadId) ?? [];
    const index = all.findIndex((m) => m.id === openAt);
    if (index < 0) return;
    setExpanded((prev) => (prev && !prev.has(openAt) ? new Set([...prev, openAt]) : prev));
    // An older message may sit in the "N earlier messages" fold.
    if (index < all.length - 1) setShowAll(true);
    const timer = setTimeout(() => {
      const cards = document.querySelectorAll<HTMLElement>(".reading-pane .msgs > :not(.msg-more)");
      cards[index]?.scrollIntoView({ block: "start", behavior: "smooth" });
    }, 80);
    return () => clearTimeout(timer);
  }, [openAt, mc, threadId]);

  // Printing shows every message (or the one asked for), once its body is there.
  useEffect(() => {
    let cancel: (() => void) | null = null;
    const onPrint = (e: Event) => {
      const opts = ((e as CustomEvent<{ messageId?: ID; pdf?: boolean } | null>).detail ?? {}) as { messageId?: ID; pdf?: boolean };
      const all = mc.store.threadMessages(threadId) ?? [];
      const only = opts.messageId;
      setExpanded((prev) => (only ? new Set([...(prev ?? []), only]) : new Set(all.map((m) => m.id))));
      if (!only) setShowAll(true);
      cancel?.();
      cancel = printWhenReady(only ?? null, !!opts.pdf);
    };
    window.addEventListener("mc:print-conversation", onPrint);
    return () => {
      window.removeEventListener("mc:print-conversation", onPrint);
      cancel?.();
    };
  }, [mc, threadId]);

  const toggle = useCallback(
    (id: ID) =>
      setExpanded((prev) => {
        const next = new Set(prev ?? []);
        if (next.has(id)) next.delete(id);
        else next.add(id);
        return next;
      }),
    [],
  );

  if (status === "gone" || (!thread && status !== "loading" && !messages)) {
    return (
      <section className="reading-pane" aria-label={t("Conversation")}>
        <div className="reading-toolbar">
          <IconButton className="reading-back" label={t("Back to list")} onClick={() => route.closeThread()}>
            <ArrowLeft />
          </IconButton>
        </div>
        <div className="reading-empty reading-gone">
          <div className="reading-empty-inner">
            <p className="reading-empty-title display">{t("This conversation is gone")}</p>
            <p className="muted">{t("It may have been deleted or moved on another device.")}</p>
            <button
              type="button"
              className="btn"
              autoFocus
              onClick={() => {
                route.closeThread();
                refocusMail();
              }}
            >
              {t("Close")}
            </button>
          </div>
        </div>
      </section>
    );
  }

  const exp = expanded ?? new Set<ID>();
  const list = visibleMessages(messages);
  const ids = messageIds(list);

  // Long runs of read messages fold into "N earlier messages".
  const rendered: Rendered[] = [];
  let run: Array<{ m: Message; i: number }> = [];
  const flush = () => {
    if (run.length >= 3 && !showAll) {
      rendered.push({ kind: "msg", ...run[0]! });
      rendered.push({ kind: "more", n: run.length - 1 });
    } else for (const r of run) rendered.push({ kind: "msg", ...r });
    run = [];
  };
  list.forEach((m, i) => {
    if (!exp.has(m.id) && i !== list.length - 1) run.push({ m, i });
    else {
      flush();
      rendered.push({ kind: "msg", m, i });
    }
  });
  flush();

  const threadDraft = [...drafts.values()].find((d) => d.threadId === threadId);
  const last = list[list.length - 1];
  const unsub = [...list].reverse().find((m) => m.listUnsubscribe)?.listUnsubscribe;
  const reply = (mode: "reply" | "replyAll" | "forward") => {
    if (threadDraft && mode !== "forward") openCompose({ draftId: threadDraft.id, threadId });
    else if (last) openCompose({ prefill: { mode, messageId: last.id }, threadId });
  };
  const snoozed = !!thread?.snoozedUntil && Date.parse(thread.snoozedUntil) > Date.now();

  return (
    <section className="reading-pane" aria-label={thread?.subject || t("Conversation")}>
      {thread && <ThreadToolbar thread={thread} />}
      <div className="reading-scroll" tabIndex={-1} data-focus-home data-head={headMode} style={{ "--stick-head": headMode === "scroll" ? "0px" : `${stickHeight}px` } as React.CSSProperties}>
        <div className="reading-inner">
          <header ref={stickRef} className="thread-head">
            <ThreadSubject subject={thread ? thread.subject || t("(no subject)") : list[0]?.subject || " "} />
            <div className="thread-chips">
              {thread?.mailboxIds.map((id) => {
                const mb = mailboxes.get(id);
                return mb ? (
                  <span key={id} className="chip mb-chip" style={{ "--dot": mb.color } as React.CSSProperties}>
                    <span className="chip-dot" /> {mb.email}
                  </span>
                ) : null;
              })}
              {thread?.tagIds.map((id) => {
                const tag = tags.get(id);
                return tag ? (
                  <span key={id} className="chip tag-chip" style={tagChipStyle(tag.color)}>
                    {tag.name}
                    <button type="button" className="chip-x" onClick={() => actions.tag([threadId], id, false)} aria-label={t("Remove the tag {tag}", { tag: tag.name })}>
                      <X aria-hidden />
                    </button>
                  </span>
                ) : null;
              })}
              {snoozed && (
                <span className="chip chip-info">
                  <AlarmClock aria-hidden /> {t("Snoozed until {when}", { when: fmt.future(thread!.snoozedUntil!) })}
                  <button type="button" className="chip-x chip-x-text" onClick={() => actions.unsnooze([threadId])}>
                    {t("Unsnooze")}
                  </button>
                </span>
              )}
              {thread?.followUpAt && (
                <span className="chip chip-info">
                  <BellRing aria-hidden /> {t("Follow-up {when}", { when: fmt.future(thread.followUpAt) })}
                  <button type="button" className="chip-x" onClick={() => actions.followUp([threadId], null)} aria-label={t("Remove the follow-up")}>
                    <X aria-hidden />
                  </button>
                </span>
              )}
              {thread?.muted && (
                <span className="chip">
                  <BellOff aria-hidden /> {t("Muted")}
                </span>
              )}
              {unsub && thread?.risk !== "dangerous" && <UnsubscribeButton threadId={threadId} sender={thread?.lastFrom} inInbox={!!thread?.inInbox} />}
            </div>
            {aiAvailable && headMode === "scroll" && <AiSummary threadId={threadId} />}
          </header>
          {/* A summary can be long: it scrolls away, whatever stays above it. */}
          {aiAvailable && headMode !== "scroll" && (
            <div className="thread-after">
              <AiSummary threadId={threadId} />
            </div>
          )}

          {thread?.screened && <ScreenerBanner thread={thread} />}

          {status === "loading" && !messages && (
            <div className="msg" aria-busy="true" aria-label={t("Loading the conversation")}>
              <div className="msg-loading">
                <div className="skeleton" style={{ width: "40%", height: 13 }} />
                <div className="skeleton" style={{ width: "86%", height: 12 }} />
                <div className="skeleton" style={{ width: "78%", height: 12 }} />
              </div>
            </div>
          )}
          {status === "error" && (
            <div className="banner banner-danger" role="alert">
              <TriangleAlert aria-hidden />
              <div className="banner-body">
                {t("Couldn't open this conversation. {reason}", { reason: errorText(error) })}
                <div className="banner-actions">
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => {
                      setStatus("loading");
                      setAttempt((a) => a + 1);
                    }}
                  >
                    {t("Try again")}
                  </button>
                </div>
              </div>
            </div>
          )}

          <div className="msgs">
            {rendered.map((r) =>
              r.kind === "more" ? (
                <button key="more" type="button" className="msg-more" onClick={() => setShowAll(true)}>
                  <span>{plural(r.n, "{n} earlier message", "{n} earlier messages")}</span>
                </button>
              ) : thread ? (
                <MessageCard key={r.m.id} m={r.m} thread={thread} expanded={exp.has(r.m.id) || (r.i === list.length - 1 && !sentMessage)} isLast={r.i === list.length - 1} allIds={ids} index={r.i} onToggle={toggle} />
              ) : null,
            )}
          </div>

          <SendingReplies threadId={threadId} subject={thread?.subject ?? ""} />

          {inlineComposers.map((w) => (
            <ComposerView key={w.key} win={w} inline />
          ))}

          {status === "ready" && inlineComposers.length === 0 && last && (
            <div className="reply-bar">
              <button type="button" className="reply-bar-btn" onClick={() => reply(settings.defaultReply)}>
                <CornerUpLeft aria-hidden />
                <span>{threadDraft ? t("Continue your draft…") : settings.defaultReply === "replyAll" ? t("Reply all…") : t("Reply…")}</span>
                {kReply && <Keys keys={kReply} />}
              </button>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => reply(settings.defaultReply === "replyAll" ? "reply" : "replyAll")} aria-label={settings.defaultReply === "replyAll" ? t("Reply") : t("Reply all")}>
                {settings.defaultReply === "replyAll" ? <Reply aria-hidden /> : <ReplyAll aria-hidden />} <span className="btn-label">{settings.defaultReply === "replyAll" ? t("Reply") : t("Reply all")}</span>
              </button>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => reply("forward")} aria-label={t("Forward")}>
                <Forward aria-hidden /> <span className="btn-label">{t("Forward")}</span>
              </button>
            </div>
          )}
        </div>
      </div>
    </section>
  );
}

/** The conversation's head, measured: a message's own header stays right under it. */
function useStickyHeight(): [(el: HTMLElement | null) => void, number] {
  const [el, setEl] = useState<HTMLElement | null>(null);
  const [height, setHeight] = useState(0);
  useLayoutEffect(() => {
    if (!el || typeof ResizeObserver === "undefined") return;
    const measure = () => setHeight(el.offsetHeight);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  return [setEl, height];
}

/**
 * Replies on their way (inside the undo-send window, or being sent): shown under the
 * conversation at once, instead of appearing only once the Hub delivers them.
 */
function SendingReplies({ threadId, subject }: { threadId: ID; subject: string }) {
  const outbox = useCollection("outbox");
  const drafts = useCollection("draft");
  const items = useMemo(() => [...outbox.values()].filter((o) => (o.status === "sending" || (o.status === "scheduled" && o.isUndoWindow)) && replyBelongsTo(o, threadId, subject, drafts)), [outbox, drafts, threadId, subject]);
  if (!items.length) return null;
  return (
    <div className="sending-list" aria-live="polite">
      {items.map((o) => (
        <div key={o.id} className="msg msg-sending">
          <Spinner size={12} />
          <span className="msg-sending-text">{t("Sending your reply to {names}…", { names: o.to.map((a) => displayName(a)).join(", ") || t("no recipients") })}</span>
        </div>
      ))}
    </div>
  );
}

/** Archiving comes along only when chosen, and only for mail in the Inbox: mail in Trash or Archive stays there. */
function UnsubscribeButton({ threadId, sender, inInbox }: { threadId: ID; sender?: Address; inInbox: boolean }) {
  const [open, setOpen] = useState(false);
  const actions = useThreadActions();
  const run = (archive: boolean) => {
    setOpen(false);
    // Archived only once the unsubscribe worked: a failure leaves the conversation where it is.
    void actions.unsubscribe(threadId).then((ok) => ok && archive && actions.archive([threadId]));
  };
  return (
    <>
      <button type="button" className="chip chip-action" onClick={() => setOpen(true)}>
        {t("Unsubscribe")}
      </button>
      <Dialog
        open={open}
        onOpenChange={setOpen}
        title={t("Unsubscribe from {name}?", { name: sender?.name ?? sender?.email ?? t("this list") })}
        description={t("The sender is asked to stop sending to you.")}
        footer={
          <>
            <button type="button" className="btn" onClick={() => setOpen(false)}>
              {t("Cancel")}
            </button>
            <button type="button" className={inInbox ? "btn" : "btn btn-primary"} onClick={() => run(false)}>
              {inInbox ? t("Unsubscribe only") : t("Unsubscribe")}
            </button>
            {inInbox && (
              <button type="button" className="btn btn-primary" onClick={() => run(true)}>
                {t("Unsubscribe and archive")}
              </button>
            )}
          </>
        }
      />
    </>
  );
}
