import { WrongKeyError } from "@postern/core";
import { useState, type FormEvent } from "react";
import { Link } from "react-router";
import { useInterval, useLoad } from "../app/hooks";
import { useSignedIn } from "../app/session";
import { LoadError } from "../components/layout";
import { Alert, Badge, Button, Dialog, Field, Loading, PageHeader, PasswordInput, Section, saveFile } from "../components/ui";
import { api, ApiError, requestBytes } from "../lib/api";
import { accountKey, dataKey, decryptExport, exportFileName } from "../lib/crypto";
import { errorText } from "../lib/errors";
import { bytes, dateTime } from "../lib/format";
import { t } from "../lib/i18n";
import type { DataExport, Encryption } from "../lib/types";

function exportStatus(s: DataExport["status"]) {
  switch (s) {
    case "building":
      return <Badge tone="accent">{t("Preparing")}</Badge>;
    case "ready":
      return <Badge tone="ok">{t("Ready")}</Badge>;
    case "failed":
      return <Badge tone="danger">{t("Failed")}</Badge>;
    case "expired":
      return <Badge>{t("Expired")}</Badge>;
  }
}

export function DataPage() {
  const { hub } = useSignedIn();
  const list = useLoad(() => (hub ? api.get<DataExport[]>("/api/data/exports") : Promise.resolve([] as DataExport[])), [hub?.id]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ text: string; locked?: boolean } | null>(null);
  const [opening, setOpening] = useState<DataExport | null>(null);
  const [saved, setSaved] = useState<string | null>(null);
  const building = !!list.data?.some((e) => e.status === "building");

  useInterval(() => list.reload(), 3000, building);

  const header = <PageHeader title={t("Your data")} description={t("Download a copy of your account: settings, mailbox connections (without passwords), rules, contacts, signatures and templates. Your mail itself stays with your mail providers.")} />;

  if (!hub) {
    return (
      <>
        {header}
        <Section title={t("Nothing to export yet")} description={t("Your account has no Hub, so there's no data to export.")} />
      </>
    );
  }

  return (
    <>
      {header}
      {error && (
        <Alert kind="error">
          {error.text} {error.locked && <Link to="/encryption">{t("Unlock your Hub")}</Link>}
        </Alert>
      )}
      {saved && <Alert kind="success">{t("Saved {file} to your downloads.", { file: saved })}</Alert>}

      <Section title={t("Export your data")} description={t("Your Hub builds the export and encrypts it. Your browser decrypts it with your encryption password, so it's never readable on our servers.")}>
        <div>
          <Button
            variant="primary"
            busy={busy}
            disabled={building}
            onClick={async () => {
              setBusy(true);
              setError(null);
              setSaved(null);
              try {
                await api.post("/api/data/exports");
                list.reload();
              } catch (e) {
                setError(ApiError.is(e, "locked") ? { text: t("Your Hub is locked. Unlock it first, then try again."), locked: true } : { text: errorText(e) });
              } finally {
                setBusy(false);
              }
            }}
          >
            {building ? t("Preparing export…") : t("Request export")}
          </Button>
        </div>
      </Section>

      <Section title={t("Exports")} description={t("Exports are kept for 7 days.")}>
        {list.loading && !list.data ? (
          <Loading />
        ) : list.error ? (
          <LoadError error={errorText(list.error)} retry={list.reload} />
        ) : !list.data?.length ? (
          <p className="muted">{t("No exports yet.")}</p>
        ) : (
          <ul className="list">
            {list.data.map((x) => (
              <li key={x.id} className="list-row">
                <div className="list-main">
                  <span className="list-title">
                    {dateTime(x.createdAt)} {exportStatus(x.status)}
                  </span>
                  <span className="list-sub">{x.status === "ready" ? `${bytes(x.size)} · ${t("Available until {date}", { date: dateTime(x.expiresAt) })}` : x.status === "building" ? t("This takes up to a few minutes.") : ""}</span>
                </div>
                {x.status === "ready" && (
                  <Button size="sm" onClick={() => (setOpening(x), setError(null), setSaved(null))}>
                    {t("Decrypt and save")}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
      </Section>

      <DecryptDialog
        exp={opening}
        onClose={() => setOpening(null)}
        onSaved={(file) => {
          setOpening(null);
          setSaved(file);
        }}
      />
    </>
  );
}

function DecryptDialog({ exp, onClose, onSaved }: { exp: DataExport | null; onClose: () => void; onSaved: (file: string) => void }) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!exp) return;
    setBusy(true);
    setError(null);
    try {
      const enc = await api.get<Encryption>("/api/encryption");
      const { k } = await accountKey(enc, password);
      const dek = await dataKey(enc, k);
      const data = await requestBytes(`/api/data/exports/${encodeURIComponent(exp.id)}/download`);
      const json = await decryptExport(dek, enc.hubUserId, data);
      // Pretty-print when it parses; otherwise save it exactly as it came.
      let text = json;
      try {
        text = JSON.stringify(JSON.parse(json), null, 2);
      } catch {
        /* keep as is */
      }
      const name = exportFileName();
      saveFile(name, text, "application/json");
      setPassword("");
      onSaved(name);
    } catch (err) {
      setError(err instanceof WrongKeyError ? t("Incorrect encryption password.") : errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={!!exp} onClose={onClose} title={t("Decrypt your export")}>
      <form className="stack" onSubmit={submit}>
        <p className="muted">{t("Enter your encryption password. The export is decrypted in this browser and saved as a JSON file.")}</p>
        {error && <Alert kind="error">{error}</Alert>}
        <input type="text" autoComplete="username" hidden readOnly />
        <Field label={t("Encryption password")}>{(id) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="current-password" required autoFocus />}</Field>
        <div className="dialog-actions">
          <Button onClick={onClose}>{t("Cancel")}</Button>
          <Button type="submit" variant="primary" busy={busy}>
            {t("Decrypt and save")}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
