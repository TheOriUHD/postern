import { ApiError } from "@postern/core";
import type { ID, Rule, RuleImportFormat, RuleImportResult } from "@postern/protocol";
import { CircleAlert, FileUp } from "lucide-react";
import { useRef, useState } from "react";
import { Link } from "react-router";
import { toast } from "sonner";
import { useSorted } from "../../app/hooks";
import { useMC } from "../../app/session";
import { Spinner, Switch } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { currentLanguage, N_, plural, t } from "../../lib/i18n";
import { Page, Row, Section } from "./common";
import { ruleMatchText, triggerChip } from "./ruleModel";

const MAX_BYTES = 2 * 1024 * 1024;

const FORMAT_LABEL: Record<RuleImportFormat, string> = {
  gmail: N_("Gmail filters"),
  sieve: N_("Sieve script"),
  thunderbird: N_("Thunderbird filters"),
  "thunderbird-prefs": N_("Thunderbird signatures"),
};

const WHERE: Array<{ what: string; file: string; where: string }> = [
  { what: N_("Gmail"), file: "mailFilters.xml", where: N_("Gmail → Settings → Filters and Blocked Addresses → select all → Export.") },
  { what: N_("Sieve (Fastmail, Proton, Roundcube, Dovecot)"), file: ".sieve, .siv, .txt", where: N_("Your provider's filter settings → download or export the script, or copy it into a text file.") },
  { what: N_("Thunderbird filters"), file: "msgFilterRules.dat", where: N_("Your Thunderbird profile folder → ImapMail/<server>/ (or Mail/<server>/).") },
  { what: N_("Thunderbird signatures"), file: "prefs.js", where: N_("Your Thunderbird profile folder. Help → Troubleshooting Information → Profile Folder opens it.") },
];

/** The Hub's 400 and 413 messages are written for people; others get the usual wording. */
function importError(e: unknown): string {
  if (e instanceof ApiError && (e.status === 400 || e.status === 413) && currentLanguage() === "en") return e.message;
  return errorText(e);
}

/** Settings → Switching to Postern: rules (and Thunderbird signatures) from another mail program. */
export function RuleImportSettings() {
  const mc = useMC();
  const mailboxes = useSorted("mailbox");
  const fileInput = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<{ name: string; content: string } | null>(null);
  const [mailboxId, setMailboxId] = useState<ID>(() => (mailboxes.length === 1 ? mailboxes[0]!.id : ""));
  const [preview, setPreview] = useState<RuleImportResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<"preview" | "import" | null>(null);
  const [signatures, setSignatures] = useState(true);
  const [done, setDone] = useState<RuleImportResult | null>(null);

  const runPreview = async (f = file, mb = mailboxId) => {
    if (!f) return;
    setBusy("preview");
    setError(null);
    setDone(null);
    try {
      setPreview(await mc.api.rules.import({ content: f.content, filename: f.name, mailboxId: mb || undefined, dryRun: true }));
    } catch (e) {
      setPreview(null);
      setError(importError(e));
    } finally {
      setBusy(null);
    }
  };

  const pick = async (f: File | undefined) => {
    if (!f) return;
    if (f.size > MAX_BYTES) {
      setFile(null);
      setPreview(null);
      setError(t("The file is too big: 2 MB at most"));
      return;
    }
    const next = { name: f.name, content: await f.text() };
    setFile(next);
    void runPreview(next);
  };

  const runImport = async () => {
    if (!file || !preview) return;
    setBusy("import");
    try {
      const res = await mc.api.rules.import({ content: file.content, filename: file.name, mailboxId: mailboxId || undefined, signatures: signatures && preview.signatures.length > 0 });
      for (const r of res.rules as unknown as Rule[]) if (r.id) mc.store.upsert("rule", r);
      setDone(res);
      setPreview(null);
      const sigs = res.signatures.filter((s) => s.applied).length;
      toast(res.created ? plural(res.created, "Imported {n} rule.", "Imported {n} rules.") : plural(sigs, "Set {n} signature.", "Set {n} signatures."));
    } catch (e) {
      setError(importError(e));
    } finally {
      setBusy(null);
    }
  };

  const sigCount = preview?.signatures.length ?? 0;
  const ruleCount = preview?.rules.length ?? 0;

  return (
    <Page title={t("Switching to Postern")} description={t("Bring your filters over from Gmail, a Sieve script or Thunderbird, and your Thunderbird signatures. You see everything before it is saved.")}>
      <Section title={t("Import a file")}>
        <Row label={t("File")} description={file ? file.name : t("Gmail mailFilters.xml, a Sieve script, Thunderbird msgFilterRules.dat or prefs.js. Up to 2 MB.")}>
          <input ref={fileInput} type="file" accept=".xml,.sieve,.siv,.txt,.dat,.js,text/plain,text/xml,application/xml" hidden onChange={(e) => void pick(e.target.files?.[0])} />
          <button type="button" className="btn btn-sm" onClick={() => fileInput.current?.click()}>
            <FileUp /> {file ? t("Choose another file…") : t("Choose a file…")}
          </button>
        </Row>
        <Row label={t("Mailbox")} htmlFor="imp-mailbox" description={t("The rules are for this mailbox, and folders they move mail into are looked up (or created) there.")}>
          <select
            id="imp-mailbox"
            className="select select-sm"
            value={mailboxId}
            onChange={(e) => {
              setMailboxId(e.target.value);
              void runPreview(file, e.target.value);
            }}
          >
            <option value="">{t("All mailboxes")}</option>
            {mailboxes.map((m) => (
              <option key={m.id} value={m.id}>
                {m.email}
              </option>
            ))}
          </select>
        </Row>
        {busy === "preview" && (
          <div className="set-row" aria-busy>
            <Spinner size={14} /> <span className="hint">{t("Reading the file…")}</span>
          </div>
        )}
        {error && (
          <div className="set-row">
            <p className="error-text imp-error" role="alert">
              <CircleAlert aria-hidden /> {error}
            </p>
          </div>
        )}
      </Section>

      {preview && (
        <Section title={t("Preview: {format}", { format: t(FORMAT_LABEL[preview.format]) })} description={t("Nothing is saved yet. Imported rules start in Test mode, so they only show in Rule activity what they would do.")}>
          {preview.rules.length > 0 ? (
            <ul className="imp-list" aria-label={t("Rules to import")}>
              {preview.rules.map((r, i) => (
                <li key={i}>
                  <span className="imp-name">
                    {r.name}
                    {triggerChip(r) && <span className="chip">{triggerChip(r)}</span>}
                    {!r.enabled && <span className="chip">{t("Off")}</span>}
                  </span>
                  <span className="imp-desc">{ruleMatchText({ query: r.query, conditions: r.conditions ?? [], exceptions: r.exceptions ?? [], match: r.match ?? "all" }) || t("Everything you run it on")}</span>
                </li>
              ))}
            </ul>
          ) : (
            preview.format !== "thunderbird-prefs" && <div className="set-row hint">{t("There is nothing in this file Postern can bring over.")}</div>
          )}
          {preview.warnings.length > 0 && (
            <div className="set-row is-stack">
              <span className="set-row-label">{t("Good to know")}</span>
              <ul className="imp-notes">
                {preview.warnings.map((w, i) => (
                  <li key={i}>
                    <strong>{w.name}</strong>: {w.message}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {preview.skipped.length > 0 && (
            <div className="set-row is-stack">
              <span className="set-row-label">{plural(preview.skipped.length, "{n} filter is left out", "{n} filters are left out")}</span>
              <ul className="imp-notes">
                {preview.skipped.map((s, i) => (
                  <li key={i}>
                    <strong>{s.name}</strong>: {s.reason}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {sigCount > 0 && (
            <Row label={plural(sigCount, "Also set {n} signature", "Also set {n} signatures")} htmlFor="imp-sigs" description={t("Only for your addresses that have no signature yet: {emails}", { emails: preview.signatures.map((s) => s.email).join(", ") })}>
              <Switch id="imp-sigs" checked={signatures} onChange={setSignatures} />
            </Row>
          )}
          <div className="set-row set-row-end">
            <button type="button" className="btn btn-sm btn-primary" disabled={!!busy || (!ruleCount && !(sigCount && signatures))} onClick={() => void runImport()}>
              {busy === "import" ? <Spinner size={12} /> : null} {ruleCount ? plural(ruleCount, "Import {n} rule", "Import {n} rules") : plural(sigCount, "Set {n} signature", "Set {n} signatures")}
            </button>
          </div>
        </Section>
      )}

      {done && (
        <Section>
          <div className="set-row is-stack">
            <p>
              {done.created > 0 && plural(done.created, "Imported {n} rule.", "Imported {n} rules.")} {done.created > 0 && t("Imported rules start in Test mode: check Rule activity for a few days, then switch them to Live.")}
            </p>
            {done.signatures.some((s) => s.applied) && <p className="hint">{t("Signatures set for: {emails}", { emails: done.signatures.filter((s) => s.applied).map((s) => s.email).join(", ") })}</p>}
            <div className="inline-controls">
              <Link to="/settings/rules" className="btn btn-sm">
                {t("Open Rules")}
              </Link>
              <Link to="/settings/rule-activity" className="btn btn-sm btn-ghost">
                {t("Rule activity")}
              </Link>
            </div>
          </div>
        </Section>
      )}

      <Section title={t("Where to find the file")}>
        {WHERE.map((w) => (
          <Row key={w.file} label={t(w.what)} description={t(w.where)}>
            <code className="mono imp-file">{w.file}</code>
          </Row>
        ))}
        <div className="set-row hint">{t("Out-of-office replies from a Sieve script aren't imported: set them under Settings → Out of office.")}</div>
      </Section>
    </Page>
  );
}
