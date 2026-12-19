import { formatAddress } from "@postern/core";
import type { Attachment, EmbeddedMessage } from "@postern/protocol";
import { MoreHorizontal, ShieldAlert } from "lucide-react";
import { useEffect, useState } from "react";
import { useDateFormat } from "../../app/hooks";
import { useMC } from "../../app/session";
import { Avatar, Dialog, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { t } from "../../lib/i18n";
import { useResolvedTheme } from "../../lib/theme";
import { AttachmentList } from "./Attachments";
import { MailBody, TextBody } from "./MailBody";
import { SignatureBadge } from "./MessageTools";
import { readingZoom } from "./readingZoom";

/**
 * An attached message (a forwarded .eml, a message/rfc822 part) shown as a message: sender,
 * recipients, date, signature, body and its own attachments, which can be messages again.
 */
export function EmbeddedMessageDialog({ attachment, onClose }: { attachment: Attachment; onClose: () => void }) {
  const mc = useMC();
  const fmt = useDateFormat();
  const theme = useResolvedTheme();
  const zoom = readingZoom.useStore((s) => s.zoom);
  const [remote, setRemote] = useState<"load" | undefined>(undefined);
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<{ msg?: EmbeddedMessage; error?: unknown } | null>(null);
  const [showQuote, setShowQuote] = useState(false);
  const [hasQuote, setHasQuote] = useState(false);
  useEffect(() => {
    const ctrl = new AbortController();
    mc.api.attachments
      .message(attachment.id, remote, ctrl.signal)
      .then((msg) => setState({ msg }))
      .catch((error: unknown) => !ctrl.signal.aborted && setState((s) => (s?.msg ? s : { error })));
    return () => ctrl.abort();
  }, [mc, attachment.id, remote, attempt]);
  const msg = state?.msg;
  const title = msg ? msg.subject || t("(no subject)") : attachment.filename;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={title} wide className="embedded-dialog">
      {!state ? (
        <Spinner label={t("Opening the attached message")} />
      ) : !msg ? (
        <div className="msg-error" role="alert">
          <p>{t("Couldn't open the attached message. {reason}", { reason: errorText(state.error) })}</p>
          <button type="button" className="btn btn-sm" onClick={() => setAttempt((a) => a + 1)}>
            {t("Try again")}
          </button>
        </div>
      ) : (
        <div className="embedded-scroll">
          <header className="msg-head embedded-head">
            <div className="msg-head-main">
              <Avatar address={msg.from} size={34} />
              <span className="msg-who">
                <span className="msg-from">
                  <span className="msg-name">{msg.from.name || msg.from.email}</span>
                  {msg.from.name && <span className="msg-email">{msg.from.email}</span>}
                </span>
                <span className="msg-to">
                  <span className="msg-to-names">{t("to {names}", { names: [...msg.to, ...msg.cc].map((a) => formatAddress(a)).join(", ") || t("undisclosed recipients") })}</span>
                </span>
              </span>
            </div>
            <div className="msg-side">
              {msg.signature && <SignatureBadge sig={msg.signature} />}
              {msg.date && (
                <time className="msg-date tabular" dateTime={msg.date}>
                  {fmt.full(msg.date)}
                </time>
              )}
            </div>
          </header>
          {msg.remoteContent === "blocked" && (
            <div className="banner remote-banner">
              <ShieldAlert aria-hidden />
              <div className="banner-body">
                {t("Images are hidden so the sender can't see when you read this.")}
                <div className="banner-actions">
                  <button type="button" className="btn btn-sm" onClick={() => setRemote("load")}>
                    {t("Load images")}
                  </button>
                </div>
              </div>
            </div>
          )}
          <div className="msg-body" style={zoom !== 1 ? ({ zoom } as React.CSSProperties) : undefined}>
            {msg.html ? <MailBody html={msg.html} dark={theme === "dark"} title={title} showQuote={showQuote} onQuote={setHasQuote} /> : msg.text ? <TextBody text={msg.text} quoteLine={msg.quoteLine} /> : <p className="muted">{t("This message has no text.")}</p>}
            {msg.html && hasQuote && (
              <button type="button" className="quote-toggle msg-quote-toggle" onClick={() => setShowQuote((s) => !s)} aria-expanded={showQuote}>
                <MoreHorizontal aria-hidden />
                <span className="sr-only">{showQuote ? t("Hide quoted text") : t("Show quoted text")}</span>
              </button>
            )}
          </div>
          <AttachmentList attachments={msg.attachments} />
        </div>
      )}
    </Dialog>
  );
}
