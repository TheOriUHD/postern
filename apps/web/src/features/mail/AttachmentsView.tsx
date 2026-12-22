import { displayName } from "@postern/core";
import type { AttachmentKind, AttachmentListItem } from "@postern/protocol";
import { Download as DownloadIcon, Eye, Forward, ImageOff, MailOpen, Search } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { useDateFormat, useHasCapability } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ui, useMailRoute, viewPath } from "../../app/ui";
import { cx, IconButton, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { formatCount, N_, plural, t } from "../../lib/i18n";
import { openCompose, sessionByKey } from "../compose/store";
import { AttachmentPreview, DownloadLink, iconFor, OpenButton, previewable, sizeText, useAttachmentUrl } from "./Attachments";
import { SearchBar } from "./SearchBar";
import { PhoneComposeButton, SidebarButton } from "./ThreadList";

const KINDS: Array<{ value: AttachmentKind; label: string }> = [
  { value: "all", label: N_("All") },
  { value: "image", label: N_("Images") },
  { value: "pdf", label: N_("PDFs") },
  { value: "document", label: N_("Documents") },
  { value: "spreadsheet", label: N_("Spreadsheets") },
  { value: "presentation", label: N_("Presentations") },
  { value: "archive", label: N_("Archives") },
  { value: "other", label: N_("Other") },
];

const PAGE = 50;

interface Filters {
  kind: AttachmentKind;
  from: string;
  q: string;
}

/** A filter typed into a field is asked for once the typing pauses. */
function useDebounced<T>(value: T, ms = 250): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setV(value), ms);
    return () => clearTimeout(timer);
  }, [value, ms]);
  return v;
}

function Thumb({ a }: { a: AttachmentListItem }) {
  const url = useAttachmentUrl(a.kind === "image" ? a.id : null, "attachment", 256);
  const [failed, setFailed] = useState(false);
  if (a.kind !== "image") return <span className="attv-icon">{iconFor(a)}</span>;
  return <span className="attv-thumb">{failed ? <ImageOff aria-hidden /> : url ? <img src={url} alt="" loading="lazy" decoding="async" onError={() => setFailed(true)} /> : <Spinner size={12} />}</span>;
}

function Row({ a, onPreview, onForward, forwarding }: { a: AttachmentListItem; onPreview: () => void; onForward: () => void; forwarding: boolean }) {
  const route = useMailRoute();
  const fmt = useDateFormat();
  const sender = displayName(a.from) || a.from.email;
  return (
    <div className="attv-row" role="listitem">
      <button type="button" className="attv-main" onClick={previewable(a) ? onPreview : () => route.navigate(viewPath("all", { threadId: a.threadId }))} aria-label={previewable(a) ? t("Preview {name}", { name: a.filename }) : t("Show the message with {name}", { name: a.filename })}>
        <Thumb a={a} />
        <span className="attv-text">
          <span className="attv-name" title={a.filename}>
            {a.filename}
          </span>
          <span className="attv-meta">
            <span className="attv-from">{sender}</span>
            <span className="attv-subject" title={a.subject}>
              {a.subject || t("(no subject)")}
            </span>
          </span>
        </span>
        <span className="attv-side">
          <span className="attv-date tabular">{fmt.list(a.date)}</span>
          <span className="attv-size tabular">{sizeText(a)}</span>
        </span>
      </button>
      <span className="attv-actions">
        {previewable(a) && (
          <IconButton size="sm" label={t("Preview {name}", { name: a.filename })} onClick={onPreview}>
            <Eye />
          </IconButton>
        )}
        <OpenButton a={a} />
        <DownloadLink a={a} className="icon-btn icon-btn-sm" label={t("Save {name}", { name: a.filename })}>
          <DownloadIcon />
        </DownloadLink>
        <IconButton size="sm" label={t("Forward {name}", { name: a.filename })} onClick={onForward} disabled={forwarding}>
          {forwarding ? <Spinner size={12} /> : <Forward />}
        </IconButton>
        <IconButton size="sm" label={t("Show message")} onClick={() => route.navigate(viewPath("all", { threadId: a.threadId }))}>
          <MailOpen />
        </IconButton>
      </span>
    </div>
  );
}

/**
 * Every file across all mailboxes (capability "attachmentList"): filter by kind, sender and file
 * name; preview, open, save, forward, or go to its message.
 */
export function AttachmentsView() {
  const mc = useMC();
  const available = useHasCapability("attachmentList");
  const spaceId = ui.useStore((s) => s.spaceId);
  const [kind, setKind] = useState<AttachmentKind>("all");
  const [fromText, setFromText] = useState("");
  const [nameText, setNameText] = useState("");
  const from = useDebounced(fromText.trim());
  const q = useDebounced(nameText.trim());
  const filters: Filters = { kind, from, q };
  const key = `${kind}|${from}|${q}|${spaceId ?? ""}`;
  const [items, setItems] = useState<AttachmentListItem[]>([]);
  const [cursor, setCursor] = useState<string | null>(null);
  const [state, setState] = useState<{ key: string; status: "loading" | "ready" | "error"; more: boolean; error?: string }>({ key: "", status: "loading", more: false });
  const [preview, setPreview] = useState<AttachmentListItem | null>(null);
  const [forwarding, setForwarding] = useState<string | null>(null);
  const loadingRef = useRef(false);

  const load = useCallback(
    async (f: Filters, k: string, after: string | null, signal?: AbortSignal) => {
      loadingRef.current = true;
      setState((s) => ({ key: k, status: after ? s.status : "loading", more: !!after }));
      try {
        const page = await mc.api.attachments.list({ kind: f.kind, from: f.from, q: f.q, space: spaceId ?? undefined, cursor: after, limit: PAGE }, signal);
        if (signal?.aborted) return;
        setItems((prev) => (after ? [...prev, ...page.attachments.filter((a) => !prev.some((p) => p.id === a.id))] : page.attachments));
        setCursor(page.nextCursor);
        setState({ key: k, status: "ready", more: false });
      } catch (e) {
        if (signal?.aborted) return;
        setState({ key: k, status: after ? "ready" : "error", more: false, error: errorText(e) });
        if (after) toast.error(t("Couldn't load more attachments. {reason}", { reason: errorText(e) }));
      } finally {
        loadingRef.current = false;
      }
    },
    [mc, spaceId],
  );

  useEffect(() => {
    if (!available) return;
    const ctrl = new AbortController();
    setItems([]);
    setCursor(null);
    void load({ kind, from, q }, key, null, ctrl.signal);
    return () => ctrl.abort();
    // `key` sums up the filters.
  }, [key, available, load]); // eslint-disable-line react-hooks/exhaustive-deps

  // The next page once the end of the list comes into view.
  const sentinel = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = sentinel.current;
    if (!el || !cursor) return;
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting) && !loadingRef.current) void load(filters, key, cursor);
    });
    io.observe(el);
    return () => io.disconnect();
  }); // re-armed after every render: the cursor and filters change together

  const forward = async (a: AttachmentListItem) => {
    setForwarding(a.id);
    try {
      const blob = await mc.api.attachments.blob(a.id);
      const file = new File([blob], a.filename, { type: a.contentType || blob.type });
      const keyC = openCompose({ initial: { subject: `Fwd: ${a.filename}` } });
      // The composer's own upload: progress, failure notice and the draft all work as when attaching by hand.
      await sessionByKey(keyC)?.upload([file], false);
    } catch (e) {
      toast.error(t("Couldn't forward {name}. {reason}", { name: a.filename, reason: errorText(e) }));
    } finally {
      setForwarding(null);
    }
  };

  const loading = state.status === "loading" || state.key !== key;
  const filtered = kind !== "all" || !!from || !!q;

  return (
    <section className="list-pane is-wide attv" aria-label={t("Attachments")}>
      <header className="list-head drag-region">
        <div className="list-search-row">
          <SidebarButton />
          <SearchBar />
          <PhoneComposeButton />
        </div>
        <div className="list-title-row">
          <div className="list-heading">
            <h1 className="list-title">{t("Attachments")}</h1>
            {!loading && items.length > 0 && <span className="list-sub tabular">{cursor ? t("{n}+ files", { n: formatCount(items.length) }) : plural(items.length, "{n} file", "{n} files")}</span>}
          </div>
        </div>
        <div className="attv-filters">
          <div className="search-chips attv-kinds" role="radiogroup" aria-label={t("Kind of file")}>
            {KINDS.map((k) => (
              <button key={k.value} type="button" role="radio" aria-checked={kind === k.value} className={cx("search-chip", kind === k.value && "is-active")} onClick={() => setKind(k.value)}>
                <span className="search-chip-label">{t(k.label)}</span>
              </button>
            ))}
          </div>
          <div className="attv-fields">
            <label className="attv-field">
              <Search aria-hidden />
              <input className="input input-sm" value={nameText} placeholder={t("File name")} aria-label={t("Search by file name")} spellCheck={false} onChange={(e) => setNameText(e.target.value)} />
            </label>
            <label className="attv-field">
              <span className="attv-field-prefix" aria-hidden>
                {t("From")}
              </span>
              <input className="input input-sm" value={fromText} placeholder={t("Name or address")} aria-label={t("Sender")} spellCheck={false} onChange={(e) => setFromText(e.target.value)} />
            </label>
          </div>
        </div>
      </header>
      <div className="list-scroll attv-scroll" role="list" aria-busy={loading}>
        {!available && (
          <div className="empty">
            <h2 className="empty-title display">{t("Not available yet")}</h2>
            <p className="empty-body">{t("Update your Hub to see every attachment in one place.")}</p>
          </div>
        )}
        {available && loading && (
          <div className="list-skeleton" aria-label={t("Loading")}>
            {Array.from({ length: 6 }, (_, i) => (
              <div key={i} className="skeleton-row" style={{ height: 64 }}>
                <div className="skeleton" style={{ width: `${30 + i * 8}%`, height: 11 }} />
                <div className="skeleton skeleton-faint" style={{ width: `${50 + i * 6}%`, height: 9 }} />
              </div>
            ))}
          </div>
        )}
        {available && !loading && state.status === "error" && (
          <div className="list-error" role="alert">
            <p>{t("Couldn't load attachments. {reason}", { reason: state.error ?? "" })}</p>
            <button type="button" className="btn btn-sm" onClick={() => void load(filters, key, null)}>
              {t("Try again")}
            </button>
          </div>
        )}
        {available && !loading && state.status === "ready" && !items.length && (
          <div className="empty">
            <h2 className="empty-title display">{filtered ? t("No matching attachments") : t("No attachments yet")}</h2>
            <p className="empty-body">{filtered ? t("Try another kind, or fewer letters of the name.") : t("Files people send you show up here, from every mailbox.")}</p>
          </div>
        )}
        {!loading &&
          items.map((a) => (
            <Row key={a.id} a={a} onPreview={() => setPreview(a)} onForward={() => void forward(a)} forwarding={forwarding === a.id} />
          ))}
        {!loading && cursor && (
          <div ref={sentinel} className="list-more">
            {state.more ? (
              <Spinner size={14} label={t("Loading more attachments")} />
            ) : (
              <button type="button" className="btn btn-sm" onClick={() => void load(filters, key, cursor)}>
                {t("Load more")}
              </button>
            )}
          </div>
        )}
      </div>
      <AttachmentPreview list={preview ? [preview] : []} id={preview?.id ?? null} onId={(id) => { if (id === null) setPreview(null); }} />
    </section>
  );
}
