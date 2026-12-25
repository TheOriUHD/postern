import { formatAddress, type MailClient } from "@postern/core";
import type { Address, AiConfig, ID, Message, MessageHeaders, MessageSignature } from "@postern/protocol";
import { ChevronDown, Languages, Lock, LockOpen, ShieldCheck, ShieldQuestion, ShieldX } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { isDemo } from "../../app/client";
import { useHasCapability, useSettings } from "../../app/hooks";
import { useMC } from "../../app/session";
import { cx, IconButton, Popover, Spinner } from "../../components/ui";
import { downloadBlob, downloadHref, downloadUrlData, safeFileName } from "../../lib/download";
import { errorText } from "../../lib/errors";
import { currentLanguage, t } from "../../lib/i18n";
import { aiLine, SenderAddress } from "./risk";

// ───────────────────────────── signature ──

/** What a signature check says, in words, and how it looks. */
export function signatureLabel(status: MessageSignature["status"]): { label: string; tone: "good" | "bad" | "warn" | "neutral" } {
  switch (status) {
    case "valid":
      return { label: t("Signed"), tone: "good" };
    case "invalid":
      return { label: t("Signature invalid"), tone: "bad" };
    case "untrusted":
      return { label: t("Signature not trusted"), tone: "warn" };
    default:
      return { label: t("Signed, key unknown"), tone: "neutral" };
  }
}

/** "4F2A 9C1B …": a fingerprint in groups of four, colons dropped. */
export function groupFingerprint(id: string): string {
  const hex = id.replace(/[^0-9a-f]/gi, "").toUpperCase();
  return hex.match(/.{1,4}/g)?.join(" ") ?? id;
}

/** Names of standards: the same in every language. */
const KIND_NAME: Record<MessageSignature["kind"], string> = { pgp: "PGP", smime: "S/MIME" };

export function SignatureBadge({ sig }: { sig: MessageSignature }) {
  const { label, tone } = signatureLabel(sig.status);
  const Icon = tone === "good" ? ShieldCheck : tone === "bad" ? ShieldX : ShieldQuestion;
  return (
    <Popover
      align="start"
      className="sig-pop"
      trigger={
        <button type="button" className={cx("sig-badge", `is-${tone}`)} aria-label={t("{status}. Show signature details", { status: label })}>
          <Icon aria-hidden />
          <span>{label}</span>
        </button>
      }
    >
      <div className="details-pop">
        <p className={cx("details-pop-title", `is-${tone}`)}>
          <Icon aria-hidden /> {label}
        </p>
        <dl className="details-grid">
          <dt>{t("Kind")}</dt>
          <dd>{KIND_NAME[sig.kind]}</dd>
          {sig.signer && (
            <>
              <dt>{t("Signed by")}</dt>
              <dd>{sig.signer}</dd>
            </>
          )}
          {sig.keyId && (
            <>
              <dt>{sig.kind === "pgp" ? t("Fingerprint") : t("Certificate")}</dt>
              <dd className="mono">{groupFingerprint(sig.keyId)}</dd>
            </>
          )}
          {sig.detail && (
            <>
              <dt>{t("Details")}</dt>
              <dd>{sig.detail}</dd>
            </>
          )}
        </dl>
      </div>
    </Popover>
  );
}

// ───────────────────────────── where it came from ──

/** pass / fail / softfail … as the result to show next to SPF, DKIM, DMARC. */
export function authVerdict(v: string | undefined): { text: string; tone: "good" | "bad" | "neutral" } {
  const s = (v ?? "").toLowerCase();
  if (!s) return { text: t("Not checked"), tone: "neutral" };
  if (s === "pass") return { text: t("Passed"), tone: "good" };
  if (s === "fail" || s === "permerror" || s === "softfail") return { text: s === "softfail" ? t("Failed (soft)") : t("Failed"), tone: "bad" };
  return { text: s, tone: "neutral" };
}

function List({ list }: { list: Address[] }) {
  return <>{list.map((a) => formatAddress(a)).join(", ")}</>;
}

/**
 * "Show details": who it is from and to, and what the receiving provider found out about where it
 * came from (mailed-by, signed-by, SPF / DKIM / DMARC, TLS), from GET /messages/{id}/headers.
 */
export function MessageDetails({ m, date }: { m: Message; date: string }) {
  const mc = useMC();
  const [open, setOpen] = useState(false);
  const [state, setState] = useState<{ data?: MessageHeaders; error?: unknown } | null>(null);
  useEffect(() => {
    if (!open || state?.data) return;
    const ctrl = new AbortController();
    mc.api.messages
      .headers(m.id, ctrl.signal)
      .then((data) => setState({ data }))
      .catch((error: unknown) => !ctrl.signal.aborted && setState({ error }));
    return () => ctrl.abort();
  }, [open, mc, m.id, state?.data]);
  const o = state?.data?.origin;
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      align="start"
      className="details-popover"
      trigger={
        <IconButton size="sm" className="msg-details-btn" label={t("Show details")} aria-expanded={open}>
          <ChevronDown />
        </IconButton>
      }
    >
      <div className="details-pop">
        <dl className="details-grid">
          <dt>{t("From")}</dt>
          <dd>
            {m.senderDomain ? (
              <>
                {m.from.name && `${m.from.name} · `}
                <SenderAddress email={m.from.email} senderDomain={m.senderDomain} wrap />
              </>
            ) : (
              formatAddress(m.from)
            )}
          </dd>
          {m.replyTo.length > 0 && (
            <>
              <dt>{t("Reply to")}</dt>
              <dd>
                <List list={m.replyTo} />
              </dd>
            </>
          )}
          {m.to.length > 0 && (
            <>
              <dt>{t("To")}</dt>
              <dd>
                <List list={m.to} />
              </dd>
            </>
          )}
          {m.cc.length > 0 && (
            <>
              <dt>{t("Cc")}</dt>
              <dd>
                <List list={m.cc} />
              </dd>
            </>
          )}
          <dt>{t("Date")}</dt>
          <dd>{date}</dd>
          <dt>{t("Subject")}</dt>
          <dd>{m.subject || t("(no subject)")}</dd>
          {m.aiCheck?.verdict === "legit" && (
            <>
              <dt>{t("Security")}</dt>
              <dd>{aiLine(m.aiCheck)}</dd>
            </>
          )}
          {o?.mailedBy && (
            <>
              <dt>{t("Mailed by")}</dt>
              <dd>{o.mailedBy}</dd>
            </>
          )}
          {o?.signedBy && (
            <>
              <dt>{t("Signed by")}</dt>
              <dd>{o.signedBy}</dd>
            </>
          )}
          {o && o.encrypted !== undefined && (
            <>
              <dt>{t("Security")}</dt>
              <dd className="details-sec">
                {o.encrypted ? <Lock aria-hidden /> : <LockOpen aria-hidden />} {o.encrypted ? t("Sent over an encrypted connection (TLS)") : t("Not sent over an encrypted connection")}
              </dd>
            </>
          )}
          {o &&
            (["spf", "dkim", "dmarc"] as const).map((k) => {
              const v = authVerdict(o[k]);
              return (
                <div key={k} className="details-row">
                  <dt>{k.toUpperCase()}</dt>
                  <dd className={cx("auth-verdict", `is-${v.tone}`)}>{v.text}</dd>
                </div>
              );
            })}
        </dl>
        {!state && open && <Spinner size={14} label={t("Checking where it came from")} />}
        {state?.error ? <p className="muted details-note">{t("Couldn't check where it came from. {reason}", { reason: errorText(state.error) })}</p> : null}
      </div>
    </Popover>
  );
}

// ───────────────────────────── saving, printing, dragging ──

/** Whether the browser can fetch Hub files itself (cookie sign-in), so a link or a drag works. */
export function direct(mc: MailClient): boolean {
  return !isDemo && mc.api.authKind === "cookie";
}

export async function downloadEml(mc: MailClient, m: Message): Promise<void> {
  const name = safeFileName(m.subject, "eml");
  try {
    if (direct(mc)) downloadHref(new URL(mc.api.messages.rawUrl(m.id), location.href).href, name);
    else downloadBlob(new Blob([await mc.api.messages.rawBlob(m.id)], { type: "message/rfc822" }), name);
  } catch (e) {
    toast.error(t("Couldn't download the message. {reason}", { reason: errorText(e) }));
  }
}

/** Every attachment of a message in one zip. */
export async function downloadAllAttachments(mc: MailClient, messageId: ID, subject: string): Promise<void> {
  const name = safeFileName(subject, "zip", "attachments");
  try {
    if (direct(mc)) downloadHref(new URL(mc.api.messages.attachmentsZipUrl(messageId), location.href).href, name);
    else downloadBlob(await mc.api.messages.attachmentsZip(messageId), name);
  } catch (e) {
    toast.error(t("Couldn't download the attachments. {reason}", { reason: errorText(e) }));
  }
}

/** Prints one message (`messageId`) or the whole conversation; `pdf` says how to save it as a PDF first. */
export function printMail(opts: { messageId?: ID; pdf?: boolean } = {}): void {
  window.dispatchEvent(new CustomEvent("mc:print-conversation", { detail: opts }));
}

/**
 * Dragging a message out of the window drops it as an .eml file (Chrome and Edge read
 * `DownloadURL`; elsewhere the drag carries the subject as text and nothing more).
 */
export function dragMessageOut(e: React.DragEvent, mc: MailClient, m: Pick<Message, "id" | "subject">): void {
  const dt = e.dataTransfer;
  dt.effectAllowed = "copy";
  dt.setData("text/plain", m.subject);
  const url = new URL(mc.api.messages.rawUrl(m.id), location.href).href;
  try {
    dt.setData("DownloadURL", downloadUrlData("message/rfc822", safeFileName(m.subject, "eml"), url));
  } catch {
    /* browsers without DownloadURL */
  }
}

// ───────────────────────────── translation ──

let aiCheck: { mc: MailClient; at: number; ready: Promise<boolean> } | null = null;

/** Whether "Translate" can be offered: AI is on and the Hub has a provider with a key. */
export function useAiReady(): boolean {
  const mc = useMC();
  const settings = useSettings();
  const has = useHasCapability("ai") && settings.aiEnabled;
  const [ready, setReady] = useState(false);
  useEffect(() => {
    if (!has) return setReady(false);
    if (!aiCheck || aiCheck.mc !== mc || Date.now() - aiCheck.at > 60_000) {
      aiCheck = {
        mc,
        at: Date.now(),
        ready: mc.api.ai
          .config()
          .then((c) => !!c?.hasKey)
          .catch(() => false),
      };
    }
    let live = true;
    void aiCheck.ready.then((r) => live && setReady(r));
    return () => {
      live = false;
    };
  }, [has, mc]);
  return has && ready;
}

/** Whether an AI provider is set up well enough to check mail with it. */
export const providerReady = (c: AiConfig | null | undefined) => !!c && (c.hasKey || (c.provider === "openai-compatible" && !!c.baseUrl));

/** Whether "Check with AI" can be offered: the Hub can, AI is on and a provider is set up. */
export function useScreeningReady(): boolean {
  const mc = useMC();
  const settings = useSettings();
  const has = useHasCapability("aiScreening") && settings.aiEnabled;
  const [ready, setReady] = useState(false);
  useEffect(() => {
    if (!has) return setReady(false);
    let live = true;
    mc.api.ai.config().then(
      (c) => live && setReady(providerReady(c)),
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, [has, mc]);
  return has && ready;
}

/** "Check with AI": progress, then the verdict shows on the message (banner or quiet line). */
export async function checkWithAi(mc: MailClient, messageId: ID): Promise<void> {
  const id = `ai-check-${messageId}`;
  toast.loading(t("Checking with AI…"), { id });
  try {
    const check = await mc.api.ai.check(messageId);
    const m = mc.store.get("message", messageId);
    if (m) mc.store.upsert("message", { ...m, aiCheck: check });
    toast.success(aiLine(check), { id, duration: 6000 });
  } catch (e) {
    toast.error(t("The AI check didn't work. {reason}", { reason: errorText(e) }), { id, duration: 6000 });
  }
}

/** "German", "Englisch": a language code in the app's language. */
export function languageName(code: string | undefined): string {
  if (!code) return "";
  try {
    return new Intl.DisplayNames([currentLanguage()], { type: "language" }).of(code) ?? code;
  } catch {
    return code;
  }
}

export interface Translation {
  status: "loading" | "done" | "error";
  text?: string;
  from?: string;
  error?: unknown;
}

export async function translateMessage(mc: MailClient, messageId: ID): Promise<Translation> {
  try {
    const r = await mc.api.ai.translate(messageId, currentLanguage());
    return { status: "done", text: r.text, from: r.sourceLanguage };
  } catch (error) {
    return { status: "error", error };
  }
}

export function TranslationBar({ tr, onOriginal, onRetry }: { tr: Translation; onOriginal: () => void; onRetry: () => void }) {
  return (
    <div className={cx("view-bar", tr.status === "error" && "is-error")} role="status">
      <Languages aria-hidden />
      <span className="view-bar-text">
        {tr.status === "loading"
          ? t("Translating…")
          : tr.status === "error"
            ? t("Couldn't translate this message. {reason}", { reason: errorText(tr.error) })
            : tr.from
              ? t("Translated from {lang}", { lang: languageName(tr.from) })
              : t("Translated")}
      </span>
      {tr.status === "loading" && <Spinner size={12} />}
      {tr.status === "error" && (
        <button type="button" className="link-btn" onClick={onRetry}>
          {t("Try again")}
        </button>
      )}
      <button type="button" className="link-btn" onClick={onOriginal}>
        {t("Show original")}
      </button>
    </div>
  );
}
