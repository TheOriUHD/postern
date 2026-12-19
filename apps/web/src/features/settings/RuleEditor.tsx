import type { ID, Rule, RuleCondition, RuleConditionKind, RuleSettings, RuleTestResult } from "@postern/protocol";
import { ArrowDown, ArrowUp, ChevronDown, CircleAlert, FlaskConical, Plus, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { useDateFormat, useSorted } from "../../app/hooks";
import { useMC } from "../../app/session";
import { cx, Dialog, Menu, MenuContent, MenuItem, MenuLabel, MenuSep, MenuTrigger, Segmented, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { formatCount, N_, plural, t } from "../../lib/i18n";
import { errorMessage, savedToast } from "./common";
import {
  addAction,
  ADDRESS_OP_LABEL,
  ADDRESS_PART_LABEL,
  cannotAdd,
  CONDITION_KINDS,
  CONDITION_LABEL,
  defaultAction,
  defaultCondition,
  draftFromRule,
  draftProblems,
  errorAt,
  fieldKeyForPath,
  hasSendingStep,
  HEADER_OP_LABEL,
  isSending,
  newKey,
  parseFieldError,
  ruleInputFromDraft,
  terminalItem,
  testable,
  testRequestFromDraft,
  TEXT_OP_LABEL,
  TEXT_PART_LABEL,
  thenHint,
  thenLabel,
  WEEKDAYS,
  activitySummary,
  type ConditionItem,
  type FieldErrors,
  type RuleDraft,
  type ThenAction,
  type ThenItem,
  type ThenType,
} from "./ruleModel";

const ADD_GROUPS: Array<{ label: string; types: ThenType[] }> = [
  { label: N_("Move or remove"), types: ["archive", "move", "copy", "spam", "delete", "capture"] },
  { label: N_("Mark"), types: ["markRead", "markUnread", "flag", "unflag", "addTag", "category"] },
  { label: N_("Tell me or another service"), types: ["notify", "notifyMessage", "webhook"] },
  { label: N_("Send mail"), types: ["redirect", "forward", "reply"] },
];

const HEADER_SUGGESTIONS = ["List-Id", "List-Unsubscribe", "Auto-Submitted", "Precedence", "X-Spam-Flag", "X-Mailer", "Authentication-Results"];

function FieldError({ text, id }: { text?: string; id?: string }) {
  if (!text) return null;
  return (
    <p className="error-text rb-error" id={id} role="alert">
      {text}
    </p>
  );
}

// ───────────────────────────── conditions ──

function ConditionRow({ item, path, errors, onChange, onRemove, label }: { item: ConditionItem; path: string; errors: FieldErrors; onChange: (c: RuleCondition) => void; onRemove: () => void; label: string }) {
  const c = item.c;
  const p = `${path}.${item.key}`;
  const err = (f: string) => errors[`${p}.${f}`];
  const rowErr = errorAt(errors, p);
  const errId = `${p}-err`;
  const inv = (f: string) => ({ "aria-invalid": err(f) ? true : undefined, "aria-describedby": err(f) ? errId : undefined });
  let controls: ReactNode = null;
  switch (c.kind) {
    case "address":
      controls = (
        <>
          <select className="select select-sm" aria-label={t("Which address")} value={c.part} onChange={(e) => onChange({ ...c, part: e.target.value as typeof c.part })}>
            {Object.entries(ADDRESS_PART_LABEL).map(([v, l]) => (
              <option key={v} value={v}>
                {t(l)}
              </option>
            ))}
          </select>
          <select className="select select-sm" aria-label={t("How to compare")} value={c.op} onChange={(e) => onChange({ ...c, op: e.target.value as typeof c.op })}>
            {Object.entries(ADDRESS_OP_LABEL).map(([v, l]) => (
              <option key={v} value={v}>
                {t(l)}
              </option>
            ))}
          </select>
          <input className={cx("input input-sm rb-grow", c.op === "regex" && "input-mono")} aria-label={t("Address to look for")} value={c.value} placeholder={c.op === "domain" ? "acme.com" : c.op === "regex" ? "^billing@" : t("name or address")} spellCheck={false} onChange={(e) => onChange({ ...c, value: e.target.value })} {...inv("value")} />
        </>
      );
      break;
    case "text":
      controls = (
        <>
          <select className="select select-sm" aria-label={t("Which text")} value={c.part} onChange={(e) => onChange({ ...c, part: e.target.value as typeof c.part })}>
            {Object.entries(TEXT_PART_LABEL).map(([v, l]) => (
              <option key={v} value={v}>
                {t(l)}
              </option>
            ))}
          </select>
          <select className="select select-sm" aria-label={t("How to compare")} value={c.op} onChange={(e) => onChange({ ...c, op: e.target.value as typeof c.op })}>
            {Object.entries(TEXT_OP_LABEL).map(([v, l]) => (
              <option key={v} value={v}>
                {t(l)}
              </option>
            ))}
          </select>
          <input className={cx("input input-sm rb-grow", c.op === "regex" && "input-mono")} aria-label={t("Text to look for")} value={c.value} placeholder={c.op === "regex" ? "invoice|receipt" : t("text")} onChange={(e) => onChange({ ...c, value: e.target.value })} {...inv("value")} />
        </>
      );
      break;
    case "header": {
      const noValue = c.op === "exists" || c.op === "not_exists";
      controls = (
        <>
          <input className="input input-sm input-mono rb-header" aria-label={t("Header name")} list="rb-headers" value={c.name} placeholder="List-Id" spellCheck={false} onChange={(e) => onChange({ ...c, name: e.target.value })} {...inv("name")} />
          <select className="select select-sm" aria-label={t("How to compare")} value={c.op} onChange={(e) => onChange(e.target.value === "exists" || e.target.value === "not_exists" ? { kind: "header", name: c.name, op: e.target.value } : { ...c, op: e.target.value as typeof c.op, value: c.value ?? "" })}>
            {Object.entries(HEADER_OP_LABEL).map(([v, l]) => (
              <option key={v} value={v}>
                {t(l)}
              </option>
            ))}
          </select>
          {!noValue && <input className={cx("input input-sm rb-grow", c.op === "regex" && "input-mono")} aria-label={t("Header value to look for")} value={c.value ?? ""} spellCheck={false} onChange={(e) => onChange({ ...c, value: e.target.value })} {...inv("value")} />}
        </>
      );
      break;
    }
    case "has_attachments":
    case "is_reply":
    case "is_automated": {
      const words = {
        has_attachments: [N_("Has attachments"), N_("Has no attachments")],
        is_reply: [N_("Is a reply"), N_("Is not a reply")],
        is_automated: [N_("Sent automatically (newsletters, notifications)"), N_("Sent by a person")],
      }[c.kind];
      controls = (
        <select className="select select-sm rb-grow" aria-label={t(CONDITION_LABEL[c.kind])} value={c.value ? "yes" : "no"} onChange={(e) => onChange({ ...c, value: e.target.value === "yes" })}>
          <option value="yes">{t(words[0]!)}</option>
          <option value="no">{t(words[1]!)}</option>
        </select>
      );
      break;
    }
    case "size":
      controls = (
        <>
          <select className="select select-sm" aria-label={t("Larger or smaller")} value={c.op} onChange={(e) => onChange({ ...c, op: e.target.value as "gt" | "lt" })}>
            <option value="gt">{t("Larger than")}</option>
            <option value="lt">{t("Smaller than")}</option>
          </select>
          <span className="rb-unit">
            <input type="number" min={1} max={1_000_000} className="input input-sm rb-num" aria-label={t("Size in KB")} value={Number.isFinite(c.kb) ? c.kb : ""} onChange={(e) => onChange({ ...c, kb: e.target.valueAsNumber })} {...inv("kb")} />
            KB
          </span>
        </>
      );
      break;
    case "received_time":
      controls = (
        <div className="rb-time">
          <div className="rb-days" role="group" aria-label={t("Days")}>
            {WEEKDAYS.map((d, i) => {
              const on = c.days.includes(i);
              return (
                <button key={d} type="button" className={cx("pick-chip rb-day", on && "is-on")} aria-pressed={on} onClick={() => onChange({ ...c, days: on ? c.days.filter((x) => x !== i) : [...c.days, i] })}>
                  {t(d)}
                </button>
              );
            })}
          </div>
          <span className="rb-unit">
            {t("from")}
            <input type="time" className="input input-sm" aria-label={t("From")} value={c.from} onChange={(e) => onChange({ ...c, from: e.target.value })} {...inv("from")} />
            {t("to")}
            <input type="time" className="input input-sm" aria-label={t("To")} value={c.to} onChange={(e) => onChange({ ...c, to: e.target.value })} {...inv("to")} />
          </span>
        </div>
      );
      break;
  }
  const slow = (c.kind === "text" && c.part !== "subject") || (c.kind === "header" && !/^(list-|auto-submitted|precedence|x-auto-response-suppress|authentication-results|from|to|cc|reply-to|subject|message-id)/i.test(c.name.trim() || "list-"));
  return (
    <li className={cx("rb-row", rowErr && "is-invalid")}>
      <div className="rb-line">
        <select className="select select-sm rb-kind" aria-label={label} value={c.kind} onChange={(e) => onChange(defaultCondition(e.target.value as RuleConditionKind))}>
          {CONDITION_KINDS.map((k) => (
            <option key={k} value={k}>
              {t(CONDITION_LABEL[k])}
            </option>
          ))}
        </select>
        {controls}
        <button type="button" className="icon-btn icon-btn-sm rb-remove" aria-label={t("Remove this condition")} title={t("Remove")} onClick={onRemove}>
          <X />
        </button>
      </div>
      {slow && !rowErr && <p className="hint rb-note">{t("This needs the message text, so the rule may run a little later.")}</p>}
      {c.kind === "received_time" && !rowErr && c.to < c.from && <p className="hint rb-note">{t("Runs over midnight.")}</p>}
      <FieldError text={rowErr} id={errId} />
    </li>
  );
}

function ConditionList({ path, items, errors, onChange, addLabel, rowLabel }: { path: "conditions" | "exceptions"; items: ConditionItem[]; errors: FieldErrors; onChange: (next: ConditionItem[]) => void; addLabel: string; rowLabel: string }) {
  return (
    <>
      {items.length > 0 && (
        <ul className="rb-list">
          {items.map((it, i) => (
            <ConditionRow
              key={it.key}
              item={it}
              path={path}
              errors={errors}
              label={rowLabel}
              onChange={(c) => onChange(items.map((x, j) => (j === i ? { ...x, c } : x)))}
              onRemove={() => onChange(items.filter((_, j) => j !== i))}
            />
          ))}
        </ul>
      )}
      <button type="button" className="btn btn-sm btn-ghost rb-add" onClick={() => onChange([...items, { key: newKey(), c: defaultCondition("address") }])} disabled={items.length >= 20}>
        <Plus /> {addLabel}
      </button>
    </>
  );
}

// ───────────────────────────── steps ──

/** Addresses typed as one line, separated by commas. */
function AddressListInput({ value, onChange, invalid, describedBy, label }: { value: string[]; onChange: (v: string[]) => void; invalid?: boolean; describedBy?: string; label: string }) {
  const [text, setText] = useState(() => value.filter(Boolean).join(", "));
  return (
    <input
      className="input input-sm rb-grow"
      aria-label={label}
      aria-invalid={invalid || undefined}
      aria-describedby={describedBy}
      value={text}
      type="text"
      inputMode="email"
      autoComplete="off"
      spellCheck={false}
      placeholder="name@example.com, other@example.com"
      onChange={(e) => {
        setText(e.target.value);
        onChange(e.target.value.split(/[,;\s]+/).filter(Boolean));
      }}
    />
  );
}

function ThenRow({
  item,
  index,
  count,
  errors,
  onChange,
  onRemove,
  onMove,
  retentionDays,
}: {
  item: ThenItem;
  index: number;
  count: number;
  errors: FieldErrors;
  onChange: (a: ThenAction) => void;
  onRemove: () => void;
  onMove: (by: 1 | -1) => void;
  retentionDays: number;
}) {
  const mailboxes = useSorted("mailbox");
  const tags = useSorted("tag");
  const folders = useSorted("folder");
  const a = item.a;
  const p = `then.${item.key}`;
  const err = (f: string) => errors[`${p}.${f}`];
  const rowErr = errorAt(errors, p);
  const errId = `${p}-err`;
  const inv = (f: string) => ({ "aria-invalid": err(f) ? true : undefined, "aria-describedby": err(f) ? errId : undefined });
  const folderOptions = folders
    .filter((f) => f.role === "custom" || f.role === "archive")
    .map((f) => (
      <option key={f.id} value={f.id}>
        {mailboxes.find((m) => m.id === f.mailboxId)?.email.split("@")[0]} / {f.path}
      </option>
    ));
  let controls: ReactNode = null;
  let extra: ReactNode = null;
  switch (a.type) {
    case "move":
    case "copy":
      controls = (
        <select className="select select-sm rb-grow" aria-label={t("Folder")} value={a.folderId} onChange={(e) => onChange({ ...a, folderId: e.target.value })} {...inv("folderId")}>
          <option value="">{t("Pick a folder")}</option>
          {folderOptions}
        </select>
      );
      break;
    case "addTag":
      controls = (
        <select className="select select-sm rb-grow" aria-label={t("Tag")} value={a.tagId} onChange={(e) => onChange({ ...a, tagId: e.target.value })} {...inv("tagId")}>
          <option value="">{t("Pick a tag")}</option>
          {tags.map((tg) => (
            <option key={tg.id} value={tg.id}>
              {tg.name}
            </option>
          ))}
        </select>
      );
      break;
    case "category":
      controls = (
        <select className="select select-sm rb-grow" aria-label={t("Inbox tab")} value={a.category} onChange={(e) => onChange({ ...a, category: e.target.value as typeof a.category })}>
          <option value="people">{t("People")}</option>
          <option value="notifications">{t("Notifications")}</option>
          <option value="newsletters">{t("Newsletters")}</option>
        </select>
      );
      break;
    case "notify":
      controls = (
        <select className="select select-sm rb-grow" aria-label={t("Notify me")} value={a.notify} onChange={(e) => onChange({ ...a, notify: e.target.value as "always" | "never" })}>
          <option value="always">{t("Always")}</option>
          <option value="never">{t("Never")}</option>
        </select>
      );
      break;
    case "delete":
      extra = (
        <label className="check-row rb-check">
          <input type="checkbox" className="checkbox" checked={!!a.permanent} onChange={(e) => onChange(e.target.checked ? { type: "delete", permanent: true } : { type: "delete" })} />
          <span>
            {t("Delete for good instead of moving to Trash")}
            {a.permanent && <span className="hint rb-block">{plural(retentionDays, "Your Hub keeps a copy for {n} day, so you can still get it back.", "Your Hub keeps a copy for {n} days, so you can still get it back.")}</span>}
          </span>
        </label>
      );
      break;
    case "redirect":
      controls = <AddressListInput label={t("Redirect to")} value={a.to} onChange={(to) => onChange({ ...a, to })} invalid={!!err("to")} describedBy={err("to") ? errId : undefined} />;
      extra = (
        <>
          <div className="rb-sub">
            <span className="label">{t("Send it from")}</span>
            <Segmented
              label={t("Send it from")}
              value={a.from === "original" ? "original" : "mailbox"}
              onChange={(v) => onChange(v === "original" ? { ...a, from: "original" } : { type: "redirect", to: a.to, ...(a.subjectPrefix !== undefined ? { subjectPrefix: a.subjectPrefix } : {}) })}
              options={[
                { value: "mailbox", label: t("Your address") },
                { value: "original", label: t("The original sender") },
              ]}
            />
          </div>
          <p className="hint">
            {a.from === "original"
              ? t("Arrives as if the sender wrote to them directly. Gmail and Outlook send it from your address anyway, and some mail servers put it in spam.")
              : t("Arrives as a mail from you. Replies come back to you.")}
          </p>
          <label className="rb-sub">
            <span className="label">{t("Put before the subject")}</span>
            <input className="input input-sm rb-prefix" value={a.subjectPrefix ?? ""} placeholder={t("Nothing")} onChange={(e) => onChange({ ...a, subjectPrefix: e.target.value })} {...inv("subjectPrefix")} />
          </label>
        </>
      );
      break;
    case "forward":
      controls = <AddressListInput label={t("Forward to")} value={a.to} onChange={(to) => onChange({ ...a, to })} invalid={!!err("to")} describedBy={err("to") ? errId : undefined} />;
      extra = (
        <>
          <textarea className="textarea rb-text" rows={2} aria-label={t("Note above the forwarded message")} placeholder={t("Note above the forwarded message (optional)")} value={a.comment ?? ""} onChange={(e) => onChange({ ...a, comment: e.target.value })} {...inv("comment")} />
          <label className="check-row rb-check">
            <input type="checkbox" className="checkbox" checked={!!a.asAttachment} onChange={(e) => onChange({ ...a, asAttachment: e.target.checked })} /> {t("Forward as an attachment")}
          </label>
          <label className="check-row rb-check">
            <input type="checkbox" className="checkbox" checked={a.keepSentCopy !== false} onChange={(e) => onChange({ ...a, keepSentCopy: e.target.checked })} /> {t("Keep a copy in Sent")}
          </label>
        </>
      );
      break;
    case "reply":
      extra = (
        <>
          <textarea className="textarea rb-text" rows={3} aria-label={t("Reply text")} placeholder={t("Thanks for your message. I'm away until Monday.")} value={a.text} onChange={(e) => onChange({ ...a, text: e.target.value })} {...inv("text")} />
          <p className="hint">{t("Sent at most once a day to each sender, and never to newsletters or no-reply addresses.")}</p>
          <label className="check-row rb-check">
            <input type="checkbox" className="checkbox" checked={a.keepSentCopy !== false} onChange={(e) => onChange({ ...a, keepSentCopy: e.target.checked })} /> {t("Keep a copy in Sent")}
          </label>
        </>
      );
      break;
    case "webhook":
      controls = <input className="input input-sm input-mono rb-grow" type="url" aria-label={t("Web address")} placeholder="https://example.com/hook" spellCheck={false} value={a.url} onChange={(e) => onChange({ ...a, url: e.target.value })} {...inv("url")} />;
      extra = <p className="hint">{t("Gets the rule name, mailbox, sender and subject. Never the message text.")}</p>;
      break;
    case "notifyMessage":
      controls = <input className="input input-sm rb-grow" aria-label={t("Notification text")} placeholder={t("Same as for new mail")} value={a.message ?? ""} onChange={(e) => onChange({ ...a, message: e.target.value })} />;
      extra = (
        <label className="check-row rb-check">
          <input type="checkbox" className="checkbox" checked={!!a.alertChannels} onChange={(e) => onChange({ ...a, alertChannels: e.target.checked })} /> {t("Also send it to your alert channels")}
        </label>
      );
      break;
    default:
      break;
  }
  const hint = !controls && !extra ? thenHint(a.type) : undefined;
  return (
    <li className={cx("rb-row rb-step", rowErr && "is-invalid")}>
      <div className="rb-line">
        <span className="rb-step-name">
          {thenLabel(a.type)}
          {isSending(a) && <span className="chip chip-info">{t("Sends mail")}</span>}
        </span>
        {controls}
        {hint && <span className="hint rb-grow">{hint}</span>}
        <span className="rb-step-tools">
          <button type="button" className="icon-btn icon-btn-sm" aria-label={t("Move up")} title={t("Move up")} disabled={index === 0} onClick={() => onMove(-1)}>
            <ArrowUp />
          </button>
          <button type="button" className="icon-btn icon-btn-sm" aria-label={t("Move down")} title={t("Move down")} disabled={index === count - 1} onClick={() => onMove(1)}>
            <ArrowDown />
          </button>
          <button type="button" className="icon-btn icon-btn-sm" aria-label={t("Remove {step}", { step: thenLabel(a.type) })} title={t("Remove")} onClick={onRemove}>
            <X />
          </button>
        </span>
      </div>
      {extra && <div className="rb-extra">{extra}</div>}
      <FieldError text={rowErr} id={errId} />
    </li>
  );
}

function AddStepMenu({ draft, onAdd }: { draft: RuleDraft; onAdd: (type: ThenType) => void }) {
  const terminal = terminalItem(draft);
  return (
    <Menu>
      <MenuTrigger asChild>
        <button type="button" className="btn btn-sm btn-ghost rb-add" disabled={draft.then.length >= 20}>
          <Plus /> {t("Add a step")} <ChevronDown className="rb-caret" />
        </button>
      </MenuTrigger>
      <MenuContent className="rb-menu">
        {ADD_GROUPS.map((g, gi) => {
          const types = g.types.filter((ty) => cannotAdd(draft, ty) !== "already");
          if (!types.length) return null;
          return (
            <div key={g.label}>
              {gi > 0 && <MenuSep />}
              <MenuLabel>{t(g.label)}</MenuLabel>
              {types.map((ty) => {
                const why = cannotAdd(draft, ty);
                return (
                  <MenuItem key={ty} disabled={!!why} onSelect={() => onAdd(ty)} right={why === "terminal" && terminal ? t("Only one") : why === "conflict" ? t("Conflicts") : undefined}>
                    {thenLabel(ty)}
                  </MenuItem>
                );
              })}
            </div>
          );
        })}
      </MenuContent>
    </Menu>
  );
}

// ───────────────────────────── test against recent mail ──

function TestPanel({ draft, onFieldErrors }: { draft: RuleDraft; onFieldErrors: (e: FieldErrors) => void }) {
  const mc = useMC();
  const fmt = useDateFormat();
  const [res, setRes] = useState<RuleTestResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [showAll, setShowAll] = useState(false);
  const ready = testable(draft);
  const req = useMemo(() => (ready ? JSON.stringify(testRequestFromDraft(draft)) : null), [draft, ready]);
  const report = useRef(onFieldErrors);
  report.current = onFieldErrors;
  const draftRef = useRef(draft);
  draftRef.current = draft;

  useEffect(() => {
    if (!req) {
      setRes(null);
      setErr(null);
      setBusy(false);
      return;
    }
    const ctrl = new AbortController();
    setBusy(true);
    const timer = setTimeout(() => {
      mc.api.rules
        .test(JSON.parse(req), ctrl.signal)
        .then((r) => {
          setRes(r);
          setErr(null);
          report.current({});
        })
        .catch((e: unknown) => {
          if (ctrl.signal.aborted) return;
          const fe = parseFieldError(e);
          if (fe) {
            report.current({ [fieldKeyForPath(draftRef.current, fe.path)]: fe.message });
            setErr(t("Fix the marked field to see what the rule catches."));
          } else setErr(errorText(e, t("The test didn't run. Try again.")));
        })
        .finally(() => !ctrl.signal.aborted && setBusy(false));
    }, 450);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [req, mc]);

  const messages = res?.messages ?? [];
  const matched = messages.filter((m) => m.matched);
  const undecided = messages.filter((m) => m.undecided);
  const shown = showAll ? messages : matched;
  return (
    <aside className="rule-test rb-test" aria-live="polite" aria-busy={busy}>
      <div className="rule-test-head">
        <span className="inline-controls">
          <FlaskConical aria-hidden /> {t("Test against recent mail")}
        </span>
        {busy && <Spinner size={12} />}
      </div>
      {err ? (
        <p className="error-text">{err}</p>
      ) : !ready ? (
        <p className="hint">{t("Add a condition to see which of your recent messages it catches. Nothing is changed.")}</p>
      ) : !res ? (
        <p className="hint">{t("Checking your recent mail…")}</p>
      ) : messages.length === 0 ? (
        <>
          <div className="rule-test-count display tabular">{formatCount(res.count)}</div>
          <p className="hint">{plural(res.count, "{n} conversation matches.", "{n} conversations match.")}</p>
        </>
      ) : (
        <>
          <div className="rule-test-count display tabular">{formatCount(matched.length)}</div>
          <p className="hint">{t("of your last {n} messages match. Nothing was changed.", { n: formatCount(res.scanned) })}</p>
          {undecided.length > 0 && <p className="hint rb-note">{plural(undecided.length, "{n} message needs its text to decide, which didn't load in time.", "{n} messages need their text to decide, which didn't load in time.")}</p>}
          {shown.length > 0 && (
            <ul className="rule-sample rb-sample">
              {shown.map((m) => (
                <li key={m.messageId} className={cx(!m.matched && "is-miss")}>
                  <span className="rule-sample-from">{m.from.name || m.from.email}</span>
                  <span className="rule-sample-date tabular">{fmt.list(m.date)}</span>
                  <span className="rule-sample-subj">{m.subject || t("(no subject)")}</span>
                  {m.matched && m.actions.length > 0 && (
                    <ul className="rb-would">
                      {m.actions.map((a, i) => (
                        <li key={i} className={cx(a.outcome === "skipped" && "is-skipped")}>
                          {activitySummary(a.summary)}
                          {a.outcome === "skipped" && <span className="rb-skip"> · {a.detail ? a.detail : t("skipped")}</span>}
                        </li>
                      ))}
                    </ul>
                  )}
                  {!m.matched && <span className="rb-miss-label">{m.undecided ? t("Can't tell yet") : t("No match")}</span>}
                </li>
              ))}
            </ul>
          )}
          <button type="button" className="link-btn rb-toggle" onClick={() => setShowAll((v) => !v)}>
            {showAll ? t("Show only matches") : t("Show all {n} messages", { n: formatCount(messages.length) })}
          </button>
        </>
      )}
    </aside>
  );
}

// ───────────────────────────── the editor ──

export function RuleEditor({ rule, settings, onClose }: { rule: Rule | null; settings: RuleSettings | null; onClose: () => void }) {
  const mc = useMC();
  const mailboxes = useSorted("mailbox");
  const [d, setD] = useState<RuleDraft>(() => draftFromRule(rule));
  const [saving, setSaving] = useState(false);
  const [tried, setTried] = useState(false);
  const [serverErrors, setServerErrors] = useState<FieldErrors>({});
  const [testErrors, setTestErrors] = useState<FieldErrors>({});
  const [advanced, setAdvanced] = useState(() => !!rule?.query.trim());
  const body = useRef<HTMLDivElement>(null);

  const local = useMemo(() => draftProblems(d), [d]);
  const errors: FieldErrors = { ...(tried ? local : {}), ...testErrors, ...serverErrors };
  const update = (next: RuleDraft | ((x: RuleDraft) => RuleDraft)) => {
    setServerErrors({});
    setD(next);
  };
  const terminal = terminalItem(d);
  const sending = hasSendingStep(d);
  const retentionDays = settings?.custodyRetentionDays ?? 30;

  const focusFirstError = () =>
    requestAnimationFrame(() => {
      const el = body.current?.querySelector<HTMLElement>('[aria-invalid="true"], .is-invalid select, .is-invalid input, .rb-section-error');
      el?.scrollIntoView({ block: "center", behavior: "smooth" });
      if (el && "focus" in el && el.matches("input, select, textarea")) el.focus({ preventScroll: true });
    });

  const save = async (apply: boolean) => {
    if (saving) return;
    setTried(true);
    if (Object.keys(local).length) {
      focusFirstError();
      return;
    }
    setSaving(true);
    try {
      const input = ruleInputFromDraft(d);
      const saved = rule ? await mc.api.rules.update(rule.id, input) : await mc.api.rules.create(input);
      mc.store.upsert("rule", saved);
      if (apply) {
        const res = await mc.api.rules.apply(saved.id);
        const newOnly = res.notRun?.length ? " " + t("Some of its actions run only on new mail.") : "";
        if (res.nothingToApply) toast(t("Rule saved. Its actions run only on new mail, so mail you already have wasn't changed."));
        else if (res.simulated) toast(plural(res.matched, "Rule saved. It's in Test, so nothing was changed: {n} conversation you already have matches.", "Rule saved. It's in Test, so nothing was changed: {n} conversations you already have match."));
        else toast(plural(res.matched, "Rule saved and applied to {n} conversation you already have.", "Rule saved and applied to {n} conversations you already have.") + newOnly);
      } else savedToast(t("Rule saved"));
      onClose();
    } catch (e) {
      const fe = parseFieldError(e);
      if (fe) {
        setServerErrors({ [fieldKeyForPath(d, fe.path)]: fe.message });
        toast.error(t("The rule wasn't saved. Check the marked field."));
        focusFirstError();
      } else toast.error(t("The rule wasn't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setSaving(false);
    }
  };

  const setThen = (then: ThenItem[]) => update((x) => ({ ...x, then }));
  const sectionErr = (k: string) =>
    errors[k] ? (
      <p className="error-text rb-error rb-section-error" role="alert">
        <CircleAlert aria-hidden /> {errors[k]}
      </p>
    ) : null;

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && !saving && onClose()}
      outsideClose={false}
      onSubmit={() => void save(false)}
      wide
      className="dialog-rule"
      title={rule ? t("Edit rule") : t("New rule")}
      description={t("Rules run on your Hub for every new message, even when all your devices are off.")}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={saving}>
            {t("Cancel")}
          </button>
          <button type="button" className="btn" onClick={() => void save(true)} disabled={saving}>
            {t("Save and apply to mail I already have")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={saving}>
            {saving ? <Spinner size={12} /> : null} {t("Save")}
          </button>
        </>
      }
    >
      <datalist id="rb-headers">
        {HEADER_SUGGESTIONS.map((h) => (
          <option key={h} value={h} />
        ))}
      </datalist>
      <div className="rule-grid rb-grid" ref={body}>
        <div className="stack">
          <div className="field">
            <label htmlFor="rl-name">{t("Name")}</label>
            <input id="rl-name" className="input" value={d.name} onChange={(e) => update({ ...d, name: e.target.value })} autoFocus={!rule} placeholder={t("For example: Receipts, tag and archive")} aria-invalid={errors.name ? true : undefined} aria-describedby={errors.name ? "rl-name-err" : undefined} />
            <FieldError text={errors.name} id="rl-name-err" />
          </div>

          <div className="field">
            <span className="label">{t("Mode")}</span>
            <div className="rb-mode">
              <Segmented
                label={t("Mode")}
                value={d.mode}
                onChange={(mode) => update({ ...d, mode, modeTouched: true })}
                options={[
                  { value: "live", label: t("Live") },
                  { value: "test", label: t("Test") },
                ]}
              />
              <span className="hint">{d.mode === "live" ? t("Steps run on new mail.") : t("Nothing is changed or sent. Each step is written to the activity log as simulated.")}</span>
            </div>
            {sending && d.mode === "test" && <p className="rb-callout">{t("This rule sends mail, so it starts in Test. Check the activity log for a few days, then switch it to Live.")}</p>}
            {sending && d.mode === "live" && <p className="rb-callout is-warn">{t("This rule sends mail as soon as you save it.")}</p>}
          </div>

          <div className="field">
            <span className="label">{t("In mailboxes")}</span>
            <div className="chips-wrap">
              <button type="button" className={cx("pick-chip", !d.mailboxIds.length && "is-on")} aria-pressed={!d.mailboxIds.length} onClick={() => update({ ...d, mailboxIds: [] })}>
                {t("All")}
              </button>
              {mailboxes.map((m) => (
                <button
                  key={m.id}
                  type="button"
                  className={cx("pick-chip", d.mailboxIds.includes(m.id) && "is-on")}
                  aria-pressed={d.mailboxIds.includes(m.id)}
                  onClick={() => update({ ...d, mailboxIds: d.mailboxIds.includes(m.id) ? d.mailboxIds.filter((x: ID) => x !== m.id) : [...d.mailboxIds, m.id] })}
                >
                  <span className="dot" style={{ "--dot": m.color } as React.CSSProperties} /> {m.email}
                </button>
              ))}
            </div>
          </div>

          <section className="rb-section" aria-labelledby="rb-when">
            <div className="rb-head">
              <h3 id="rb-when" className="rb-title">
                {t("When")}
              </h3>
              {d.conditions.length > 1 && (
                <label className="rb-match">
                  <select className="select select-sm" aria-label={t("Which conditions must match")} value={d.match} onChange={(e) => update({ ...d, match: e.target.value as "all" | "any" })}>
                    <option value="all">{t("all of these match")}</option>
                    <option value="any">{t("any of these matches")}</option>
                  </select>
                </label>
              )}
            </div>
            <ConditionList path="conditions" items={d.conditions} errors={errors} rowLabel={t("Condition")} addLabel={t("Add a condition")} onChange={(conditions) => update((x) => ({ ...x, conditions }))} />
            {sectionErr("conditions")}
          </section>

          <section className="rb-section" aria-labelledby="rb-except">
            <div className="rb-head">
              <h3 id="rb-except" className="rb-title">
                {t("Except when")}
              </h3>
              {d.exceptions.length > 0 && <span className="hint">{t("any of these matches")}</span>}
            </div>
            <ConditionList path="exceptions" items={d.exceptions} errors={errors} rowLabel={t("Exception")} addLabel={t("Add an exception")} onChange={(exceptions) => update((x) => ({ ...x, exceptions }))} />
            {sectionErr("exceptions")}
          </section>

          <details className="rb-advanced" open={advanced} onToggle={(e) => setAdvanced(e.currentTarget.open)}>
            <summary>{t("Advanced: match with a search")}</summary>
            <div className="field">
              <label htmlFor="rl-q">{t("Search")}</label>
              <input id="rl-q" className="input input-mono" value={d.query} onChange={(e) => update({ ...d, query: e.target.value })} placeholder="from:@acme.com OR subject:invoice" spellCheck={false} aria-invalid={errors.query ? true : undefined} />
              <span className="hint">{t("Written like a search: from:, to:, subject:, has:attachment, list:, -word, OR. When set, mail must match the search and the conditions above.")}</span>
              <FieldError text={errors.query} />
            </div>
          </details>

          <section className="rb-section" aria-labelledby="rb-then">
            <div className="rb-head">
              <h3 id="rb-then" className="rb-title">
                {t("Then")}
              </h3>
            </div>
            {d.then.length > 0 && (
              <ol className="rb-list">
                {d.then.map((it, i) => (
                  <ThenRow
                    key={it.key}
                    item={it}
                    index={i}
                    count={d.then.length}
                    errors={errors}
                    retentionDays={retentionDays}
                    onChange={(a) => setThen(d.then.map((x, j) => (j === i ? { ...x, a } : x)))}
                    onRemove={() => setThen(d.then.filter((_, j) => j !== i))}
                    onMove={(by) => {
                      const next = [...d.then];
                      const [moved] = next.splice(i, 1);
                      next.splice(i + by, 0, moved!);
                      setThen(next);
                    }}
                  />
                ))}
              </ol>
            )}
            <AddStepMenu
              draft={d}
              onAdd={(type) => {
                const tags = mc.store.all("tag");
                update((x) => addAction(x, defaultAction(type, { tagId: tags.size === 1 ? [...tags.values()][0]!.id : undefined })));
              }}
            />
            {terminal && <p className="hint rb-note">{t("“{step}” takes the message out of its folder, so it runs last. A rule can do that only once.", { step: thenLabel(terminal.a.type) })}</p>}
            {sectionErr("then")}
            <label className="check-row">
              <input type="checkbox" className="checkbox" checked={d.stopProcessing} onChange={(e) => update({ ...d, stopProcessing: e.target.checked })} /> {t("Skip the rules below this one")}
            </label>
            {d.stopProcessing && d.mode === "test" && <p className="hint rb-note">{t("While the rule is in Test, the rules below still run.")}</p>}
          </section>
          {sectionErr("form")}
        </div>
        <TestPanel draft={d} onFieldErrors={setTestErrors} />
      </div>
    </Dialog>
  );
}
