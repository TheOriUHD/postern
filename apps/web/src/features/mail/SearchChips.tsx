import { chipValue, clearChip, dateChip, setAttachmentChip, setChipValue, setDateChip, setUnreadChip, chipActive, type AttachmentChipValue, type ChipKey, type DatePreset } from "@postern/core";
import { Calendar, Check, ChevronDown, Folder, Inbox, Mail, Paperclip, Send, User, Users, X } from "lucide-react";
import { useMemo, useState, type FormEvent, type ReactNode } from "react";
import { useCollection, useSorted } from "../../app/hooks";
import { useMailRoute } from "../../app/ui";
import { cx, Popover } from "../../components/ui";
import { N_, t } from "../../lib/i18n";

const DATE_LABEL: Record<DatePreset, string> = { "7d": N_("Past week"), "1m": N_("Past month"), "1y": N_("Past year") };

const ATTACHMENT_LABEL: Record<AttachmentChipValue, string> = {
  attachment: N_("Any attachment"),
  pdf: N_("PDF"),
  document: N_("Document"),
  spreadsheet: N_("Spreadsheet"),
  presentation: N_("Presentation"),
  image: N_("Image"),
};

const SYSTEM_FOLDERS: Array<{ value: string; label: string }> = [
  { value: "inbox", label: N_("Inbox") },
  { value: "sent", label: N_("Sent") },
  { value: "archive", label: N_("Archive|folder") },
  { value: "drafts", label: N_("Drafts") },
  { value: "trash", label: N_("Trash") },
  { value: "spam", label: N_("Spam") },
];

/**
 * Filter chips under the search results' title (Gmail-style): each writes its operator into the
 * query (replacing one of the same kind), shows as active while the query has it, and its X
 * takes it out again. The query in the box stays the source of truth.
 */
export function SearchChips() {
  const route = useMailRoute();
  const q = route.q ?? "";
  const go = (next: string) => {
    if (next.trim() === q.trim()) return;
    if (!next.trim()) route.goView("inbox");
    else route.goView("search", { q: next, mailbox: route.mailbox });
  };
  return (
    <div className="search-chips" role="toolbar" aria-label={t("Search filters")}>
      <TextChip q={q} chip="from" icon={<User />} label={t("From")} placeholder={t("Name or address")} onChange={go} />
      <TextChip q={q} chip="to" icon={<Users />} label={t("To")} placeholder={t("Name or address")} onChange={go} />
      <DateChip q={q} onChange={go} />
      <AttachmentChip q={q} onChange={go} />
      <button type="button" className={cx("search-chip", chipActive(q, "unread") && "is-active")} aria-pressed={chipActive(q, "unread")} onClick={() => go(setUnreadChip(q, !chipActive(q, "unread")))}>
        <Mail aria-hidden />
        <span className="search-chip-label">{t("Unread")}</span>
      </button>
      <FolderChip q={q} onChange={go} />
      <MailboxChip q={q} onChange={go} />
    </div>
  );
}

/** A chip that opens a small panel. Active: shows its value and an X that clears it. */
function Chip({ chip, q, icon, label, value, onChange, children, open, onOpenChange }: { chip: ChipKey; q: string; icon: ReactNode; label: string; value?: string; onChange: (q: string) => void; children: ReactNode; open: boolean; onOpenChange: (o: boolean) => void }) {
  const active = chipActive(q, chip);
  return (
    <span className={cx("search-chip-wrap", active && "is-active")}>
      <Popover
        open={open}
        onOpenChange={onOpenChange}
        className="chip-pop"
        trigger={
          <button type="button" className={cx("search-chip", active && "is-active")} aria-haspopup="dialog" aria-expanded={open}>
            {icon}
            <span className="search-chip-label">{active && value ? `${label}: ${value}` : label}</span>
            {!active && <ChevronDown aria-hidden className="search-chip-chev" />}
          </button>
        }
      >
        {children}
      </Popover>
      {active && (
        <button type="button" className="search-chip-clear" aria-label={t("Remove the {filter} filter", { filter: label })} onClick={() => onChange(clearChip(q, chip))}>
          <X aria-hidden />
        </button>
      )}
    </span>
  );
}

function Option({ selected, onPick, children }: { selected?: boolean; onPick: () => void; children: ReactNode }) {
  return (
    <button type="button" className="menu-item chip-opt" role="menuitemradio" aria-checked={!!selected} onClick={onPick}>
      <span className="chip-opt-label">{children}</span>
      {selected && <Check aria-hidden />}
    </button>
  );
}

function TextChip({ q, chip, icon, label, placeholder, onChange }: { q: string; chip: "from" | "to"; icon: ReactNode; label: string; placeholder: string; onChange: (q: string) => void }) {
  const [open, setOpen] = useState(false);
  const value = chipValue(q, chip);
  const [text, setText] = useState(value ?? "");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onChange(setChipValue(q, chip, text));
    setOpen(false);
  };
  return (
    <Chip
      chip={chip}
      q={q}
      icon={icon}
      label={label}
      value={value}
      onChange={onChange}
      open={open}
      onOpenChange={(o) => {
        if (o) setText(value ?? "");
        setOpen(o);
      }}
    >
      <form className="chip-form" onSubmit={submit}>
        <label className="chip-form-label" htmlFor={`chip-${chip}`}>
          {label}
        </label>
        <input id={`chip-${chip}`} className="input input-sm" value={text} placeholder={placeholder} autoFocus spellCheck={false} autoComplete="off" onChange={(e) => setText(e.target.value)} />
        <div className="chip-form-actions">
          <button type="submit" className="btn btn-sm btn-primary">
            {t("Apply")}
          </button>
        </div>
      </form>
    </Chip>
  );
}

function DateChip({ q, onChange }: { q: string; onChange: (q: string) => void }) {
  const [open, setOpen] = useState(false);
  const state = dateChip(q);
  const [after, setAfter] = useState("");
  const [before, setBefore] = useState("");
  const value = state.kind === "preset" ? t(DATE_LABEL[state.value]) : state.kind === "custom" ? [state.after, state.before].filter(Boolean).join(" – ") : undefined;
  const pick = (next: string) => {
    onChange(next);
    setOpen(false);
  };
  return (
    <Chip
      chip="date"
      q={q}
      icon={<Calendar />}
      label={t("Date")}
      value={value}
      onChange={onChange}
      open={open}
      onOpenChange={(o) => {
        if (o) {
          setAfter(state.kind === "custom" ? (state.after ?? "") : "");
          setBefore(state.kind === "custom" ? (state.before ?? "") : "");
        }
        setOpen(o);
      }}
    >
      <div className="chip-list" role="menu">
        <Option selected={state.kind === "any"} onPick={() => pick(setDateChip(q, null))}>
          {t("Any time")}
        </Option>
        {(Object.keys(DATE_LABEL) as DatePreset[]).map((p) => (
          <Option key={p} selected={state.kind === "preset" && state.value === p} onPick={() => pick(setDateChip(q, p))}>
            {t(DATE_LABEL[p])}
          </Option>
        ))}
      </div>
      <form
        className="chip-form chip-range"
        onSubmit={(e) => {
          e.preventDefault();
          if (after || before) pick(setDateChip(q, { after: after || undefined, before: before || undefined }));
        }}
      >
        <span className="chip-form-label">{t("Custom range")}</span>
        <div className="chip-range-row">
          <label className="chip-range-field">
            <span>{t("After")}</span>
            <input type="date" className="input input-sm" value={after} max={before || undefined} onChange={(e) => setAfter(e.target.value)} />
          </label>
          <label className="chip-range-field">
            <span>{t("Before")}</span>
            <input type="date" className="input input-sm" value={before} min={after || undefined} onChange={(e) => setBefore(e.target.value)} />
          </label>
        </div>
        <div className="chip-form-actions">
          <button type="submit" className="btn btn-sm btn-primary" disabled={!after && !before}>
            {t("Apply")}
          </button>
        </div>
      </form>
    </Chip>
  );
}

function AttachmentChip({ q, onChange }: { q: string; onChange: (q: string) => void }) {
  const [open, setOpen] = useState(false);
  const value = chipValue(q, "attachment") as AttachmentChipValue | undefined;
  return (
    <Chip chip="attachment" q={q} icon={<Paperclip />} label={t("Has attachment")} value={value && value !== "attachment" ? t(ATTACHMENT_LABEL[value]) : undefined} onChange={onChange} open={open} onOpenChange={setOpen}>
      <div className="chip-list" role="menu">
        {(Object.keys(ATTACHMENT_LABEL) as AttachmentChipValue[]).map((k) => (
          <Option
            key={k}
            selected={value === k}
            onPick={() => {
              onChange(setAttachmentChip(q, k));
              setOpen(false);
            }}
          >
            {t(ATTACHMENT_LABEL[k])}
          </Option>
        ))}
      </div>
    </Chip>
  );
}

function FolderChip({ q, onChange }: { q: string; onChange: (q: string) => void }) {
  const [open, setOpen] = useState(false);
  const folders = useCollection("folder");
  const value = chipValue(q, "folder");
  // A folder name once, whichever mailboxes have it (in: matches by name or path).
  const custom = useMemo(() => [...new Set([...folders.values()].filter((f) => f.role === "custom" && !f.hidden).map((f) => f.path || f.name))].sort((a, b) => a.localeCompare(b)), [folders]);
  const pick = (v: string) => {
    onChange(setChipValue(q, "folder", v));
    setOpen(false);
  };
  const sys = SYSTEM_FOLDERS.find((f) => f.value === value?.toLowerCase());
  return (
    <Chip chip="folder" q={q} icon={<Folder />} label={t("Folder")} value={sys ? t(sys.label) : value} onChange={onChange} open={open} onOpenChange={setOpen}>
      <div className="chip-list chip-list-scroll" role="menu">
        {SYSTEM_FOLDERS.map((f) => (
          <Option key={f.value} selected={value?.toLowerCase() === f.value} onPick={() => pick(f.value)}>
            {f.value === "sent" ? <Send aria-hidden className="chip-opt-icon" /> : <Inbox aria-hidden className="chip-opt-icon" />} {t(f.label)}
          </Option>
        ))}
        {custom.length > 0 && <div className="menu-sep" role="separator" />}
        {custom.map((path) => (
          <Option key={path} selected={value === path} onPick={() => pick(path)}>
            <Folder aria-hidden className="chip-opt-icon" /> {path}
          </Option>
        ))}
      </div>
    </Chip>
  );
}

function MailboxChip({ q, onChange }: { q: string; onChange: (q: string) => void }) {
  const [open, setOpen] = useState(false);
  const mailboxes = useSorted("mailbox");
  const value = chipValue(q, "mailbox");
  if (mailboxes.length < 2 && !value) return null;
  return (
    <Chip chip="mailbox" q={q} icon={<Inbox />} label={t("Mailbox")} value={value} onChange={onChange} open={open} onOpenChange={setOpen}>
      <div className="chip-list" role="menu">
        {mailboxes.map((m) => (
          <Option
            key={m.id}
            selected={value?.toLowerCase() === m.email.toLowerCase()}
            onPick={() => {
              onChange(setChipValue(q, "mailbox", m.email));
              setOpen(false);
            }}
          >
            <span className="dot" style={{ "--dot": m.color } as React.CSSProperties} /> {m.email}
          </Option>
        ))}
      </div>
    </Chip>
  );
}
