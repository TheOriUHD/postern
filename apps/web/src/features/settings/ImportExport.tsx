import { ApiError, runImport, type ImportProgress, type ImportResult, ImportInterruptedError } from "@postern/core";
import type { Folder, ID } from "@postern/protocol";
import { Download, FileUp, X } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { isDemo } from "../../app/client";
import { useCollection, useSorted } from "../../app/hooks";
import { useMC } from "../../app/session";
import { Spinner } from "../../components/ui";
import { downloadBlob, downloadHref, safeFileName } from "../../lib/download";
import { errorText } from "../../lib/errors";
import { formatCount, t } from "../../lib/i18n";
import { folderLabel } from "../mail/folderModel";
import { Page, Row, Section } from "./common";

export { folderLabel };

/** "Imported 1,234 messages (2 failed)". */
export function importSummary(r: Pick<ImportResult, "imported" | "failed">): string {
  const done = r.imported === 1 ? t("Imported 1 message") : t("Imported {n} messages", { n: formatCount(r.imported) });
  return r.failed ? `${done} ${t("({n} failed)", { n: formatCount(r.failed) })}` : done;
}

/** Folders grouped by mailbox, standard folders first, for a <select>. */
function useFolderGroups(filter: (f: Folder) => boolean) {
  const mailboxes = useSorted("mailbox", (a, b) => a.sortOrder - b.sortOrder);
  const folders = useCollection("folder");
  return useMemo(() => {
    const order = ["inbox", "archive", "sent", "drafts", "all", "spam", "trash"];
    return mailboxes
      .map((mb) => ({
        mb,
        folders: [...folders.values()]
          .filter((f) => f.mailboxId === mb.id && filter(f))
          .sort((a, b) => {
            const ra = order.indexOf(a.role);
            const rb = order.indexOf(b.role);
            if (ra !== rb) return (ra < 0 ? 99 : ra) - (rb < 0 ? 99 : rb);
            return a.path.localeCompare(b.path);
          }),
      }))
      .filter((g) => g.folders.length > 0);
  }, [mailboxes, folders, filter]);
}

function FolderSelect({ id, value, onChange, filter, disabled }: { id: string; value: ID; onChange: (id: ID) => void; filter: (f: Folder) => boolean; disabled?: boolean }) {
  const groups = useFolderGroups(filter);
  return (
    <select id={id} className="select select-sm" value={value} onChange={(e) => onChange(e.target.value)} disabled={disabled}>
      <option value="" disabled>
        {t("Choose a folder")}
      </option>
      {groups.map((g) => (
        <optgroup key={g.mb.id} label={g.mb.email}>
          {g.folders.map((f) => (
            <option key={f.id} value={f.id}>
              {folderLabel(f)}
            </option>
          ))}
        </optgroup>
      ))}
    </select>
  );
}

// Messages can be put into any folder but the ones the provider fills itself.
const importable = (f: Folder) => f.role !== "all" && f.role !== "starred" && f.role !== "important" && f.selectable;
const exportable = (f: Folder) => f.selectable;

function ImportCard() {
  const mc = useMC();
  const [folderId, setFolderId] = useState<ID>("");
  const [files, setFiles] = useState<File[]>([]);
  const [progress, setProgress] = useState<ImportProgress | null>(null);
  const [result, setResult] = useState<ImportResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const ctrl = useRef<AbortController | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const running = !!progress;

  const start = async () => {
    if (!folderId || !files.length || ctrl.current) return;
    const c = new AbortController();
    ctrl.current = c;
    setError(null);
    setResult(null);
    setProgress({ phase: "uploading", sent: 0, totalBytes: files.reduce((n, f) => n + f.size, 0), imported: 0, failed: 0 });
    try {
      const r = await runImport(mc.api, { folderId, files, signal: c.signal, onProgress: setProgress });
      setResult(r);
      setFiles([]);
      if (input.current) input.current.value = "";
      toast(importSummary(r));
    } catch (e) {
      if (e instanceof ImportInterruptedError) setError(t("The import stopped because your Hub restarted. Messages imported so far stay in the folder: check it before you import again."));
      else if (!c.signal.aborted) setError(ApiError.is(e, "invalid_request") ? errorText(e) : t("The import stopped. {reason}", { reason: errorText(e) }));
      else setError(t("Import cancelled."));
    } finally {
      ctrl.current = null;
      setProgress(null);
    }
  };

  const pct = progress ? (progress.phase === "uploading" ? (progress.totalBytes ? progress.sent / progress.totalBytes : 1) : progress.total ? (progress.imported + progress.failed) / progress.total : 1) : 0;

  return (
    <Section title={t("Import")} description={t("Bring in mail saved from another app: mbox files (Thunderbird, Apple Mail, Google Takeout) or single .eml files. The messages are added to the folder you choose, at your mail provider too.")}>
      <p className="hint">{t("Apple Mail's Export Mailbox saves a folder ending in .mbox: open it and pick the file named mbox inside.")}</p>
      <p className="hint">{t("Outlook for Windows saves mail as a .pst file, which Postern can't read. Import it into Thunderbird first, then save the folders as .mbox.")}</p>
      <Row label={t("Into folder")} htmlFor="imp-folder">
        <FolderSelect id="imp-folder" value={folderId} onChange={setFolderId} filter={importable} disabled={running} />
      </Row>
      <Row label={t("Files")} description={files.length ? files.map((f) => f.name).join(", ") : t("One or more .mbox or .eml files.")}>
        <input
          ref={input}
          type="file"
          multiple
          className="sr-only"
          id="imp-files"
          onChange={(e) => {
            setFiles([...(e.target.files ?? [])]);
            setResult(null);
            setError(null);
          }}
          disabled={running}
        />
        <label htmlFor="imp-files" className="btn btn-sm" aria-disabled={running}>
          <FileUp aria-hidden /> {files.length ? t("Choose other files") : t("Choose files")}
        </label>
      </Row>
      {(progress || result || error) && (
        <div className="set-row is-stack" aria-live="polite">
          {progress && (
            <>
              <div className="set-row-desc">
                {progress.phase === "uploading"
                  ? t("Uploading… {pct}%", { pct: Math.floor(pct * 100) })
                  : progress.total
                    ? t("Adding messages… {done} of {total}", { done: formatCount(progress.imported + progress.failed), total: formatCount(progress.total) })
                    : t("Adding messages…")}
              </div>
              <div className="progress" role="progressbar" aria-valuenow={Math.round(pct * 100)} aria-valuemin={0} aria-valuemax={100} aria-label={t("Import progress")}>
                <span style={{ width: `${Math.round(pct * 100)}%` }} />
              </div>
            </>
          )}
          {result && (
            <p className="imp-result">
              {importSummary(result)}
              {result.skipped.length > 0 && <> · {t("Too big to import (over 50 MB): {names}", { names: result.skipped.join(", ") })}</>}
              {result.errors.filter(Boolean).length > 0 && <> · {result.errors.filter(Boolean).join(" · ")}</>}
            </p>
          )}
          {error && (
            <p className="imp-error" role="alert">
              {error}
            </p>
          )}
        </div>
      )}
      <div className="set-row set-row-end">
        {running ? (
          <button type="button" className="btn btn-sm" onClick={() => ctrl.current?.abort()}>
            <X aria-hidden /> {t("Cancel import")}
          </button>
        ) : (
          <button type="button" className="btn btn-sm btn-primary" disabled={!folderId || !files.length} onClick={() => void start()}>
            {t("Import")}
          </button>
        )}
      </div>
    </Section>
  );
}

function ExportCard() {
  const mc = useMC();
  const folders = useCollection("folder");
  const [folderId, setFolderId] = useState<ID>("");
  const [busy, setBusy] = useState(false);
  const go = async () => {
    const f = folders.get(folderId);
    if (!f || busy) return;
    setBusy(true);
    try {
      const { url } = await mc.api.folders.export(f.id);
      const name = safeFileName(folderLabel(f), "mbox", "mail");
      // The address is signed and works without a session: the browser downloads it itself.
      if (!isDemo && mc.api.authKind === "cookie") downloadHref(new URL(mc.api.url(url), location.href).href, name);
      else downloadBlob(await (await mc.api.raw("GET", url, { timeoutMs: 600_000 })).blob(), name);
    } catch (e) {
      toast.error(t("Couldn't export the folder. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Section title={t("Export")} description={t("Save every message of a folder in one .mbox file, which other mail apps can import.")}>
      <Row label={t("Folder")} htmlFor="exp-folder">
        <FolderSelect id="exp-folder" value={folderId} onChange={setFolderId} filter={exportable} disabled={busy} />
      </Row>
      <div className="set-row set-row-end">
        <button type="button" className="btn btn-sm" disabled={!folderId || busy} onClick={() => void go()}>
          {busy ? <Spinner size={12} /> : <Download aria-hidden />} {t("Export as .mbox")}
        </button>
      </div>
    </Section>
  );
}

export function ImportExportSettings() {
  return (
    <Page title={t("Import and export")}>
      <ImportCard />
      <ExportCard />
    </Page>
  );
}
