/** Settings → Signing certificates (docs/dev/SMIME.md): add the file once, and mail is signed everywhere. */
import { ApiError } from "@postern/core";
import type { SmimeCertificate } from "@postern/protocol";
import { Trash2 } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { toast } from "sonner";
import { useMC } from "../../app/session";
import { useConfirm } from "../../components/confirm";
import { Spinner, Switch } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { getLocale, plural, t } from "../../lib/i18n";
import { rememberCertificates } from "../compose/certificates";
import { Empty, HubOffline, LoadError, Page, Row, Section, useIsHubOfflineError, useLoad, useReloadWhenHubBack } from "./common";

/** Warn this long before a certificate runs out. */
const WARN_MS = 30 * 86_400_000;

async function base64(file: Blob): Promise<string> {
  const bytes = new Uint8Array(await file.arrayBuffer());
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

export function CertificateSettings() {
  const mc = useMC();
  const hubAway = useIsHubOfflineError();
  const load = useLoad(async () => (await mc.api.smime.list()).certificates, [mc]);
  useReloadWhenHubBack(load.reload);
  useEffect(() => {
    if (load.data) rememberCertificates(mc, load.data);
  }, [mc, load.data]);
  const [confirm, confirmDialog] = useConfirm();

  const remove = (c: SmimeCertificate) =>
    confirm({
      title: t("Remove the certificate for {address}?", { address: c.emails.join(", ") }),
      description: t("Mail from this address is no longer signed, on any of your devices. To sign again, add the certificate file again."),
      confirmLabel: t("Remove certificate"),
      done: t("Certificate removed"),
      run: async () => {
        await mc.api.smime.remove(c.id);
        load.setData((list) => list.filter((x) => x.id !== c.id));
      },
    });

  const setSigning = async (c: SmimeCertificate, on: boolean) => {
    const put = (value: boolean) => load.setData((list) => list.map((x) => (x.id === c.id ? { ...x, signByDefault: value } : x)));
    put(on);
    try {
      await mc.api.smime.update(c.id, { signByDefault: on });
    } catch (e) {
      put(c.signByDefault);
      toast.error(t("That setting wasn't saved. {reason}", { reason: errorText(e) }));
    }
  };

  return (
    <Page title={t("Digital signatures")} description={t("A digital signature shows the people you write to that a message is really from you. Add your certificate once, and it works on all your devices.")}>
      {load.data === null ? (
        load.error ? (
          hubAway(load.error) ? (
            <HubOffline onRetry={load.reload} />
          ) : (
            <LoadError what={t("your certificates")} error={load.error} onRetry={load.reload} />
          )
        ) : (
          <Section>
            <div className="set-row" aria-busy>
              <Spinner size={14} />
            </div>
          </Section>
        )
      ) : (
        <>
          {load.data.length ? (
            load.data.map((c) => <Certificate key={c.id} cert={c} onSigning={(on) => void setSigning(c, on)} onRemove={() => remove(c)} />)
          ) : (
            <Section>
              <Empty>{t("No certificate yet. If you have one (a .p12 or .pfx file), add it below and your mail is signed from then on.")}</Empty>
            </Section>
          )}
          <AddCertificate onAdded={load.reload} />
        </>
      )}
      {confirmDialog}
    </Page>
  );
}

function Certificate({ cert, onSigning, onRemove }: { cert: SmimeCertificate; onSigning: (on: boolean) => void; onRemove: () => void }) {
  const address = cert.emails.join(", ");
  const date = new Intl.DateTimeFormat(getLocale(), { dateStyle: "medium" }).format(new Date(cert.notAfter));
  const left = Date.parse(cert.notAfter) - Date.now();
  const expired = cert.expired || left <= 0;
  const days = Math.ceil(left / 86_400_000);
  return (
    <Section title={address}>
      <Row label={cert.name || address} description={t("Issued by {issuer} · valid until {date}", { issuer: cert.issuer, date })}>
        <button type="button" className="btn btn-sm btn-ghost" aria-label={t("Remove the certificate for {address}", { address })} onClick={onRemove}>
          <Trash2 />
        </button>
      </Row>
      {expired ? (
        <div className="set-row" role="alert">
          <span className="tone-warn">{t("This certificate has expired, so your mail is no longer signed. Add the new one below.")}</span>
        </div>
      ) : (
        <>
          {left <= WARN_MS && (
            <div className="set-row" role="status">
              <span className="tone-warn">{plural(days, "This certificate expires in {n} day. Add the new one below when you have it.", "This certificate expires in {n} days. Add the new one below when you have it.")}</span>
            </div>
          )}
          <Row label={t("Sign my messages")} description={t("You can still change it for each message while writing.")}>
            <Switch checked={cert.signByDefault} onChange={onSigning} label={t("Sign my messages from {address}", { address })} />
          </Row>
        </>
      )}
    </Section>
  );
}

function AddCertificate({ onAdded }: { onAdded: () => void }) {
  const mc = useMC();
  const input = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const add = async (e: FormEvent) => {
    e.preventDefault();
    if (!file || busy) return;
    setBusy(true);
    setError(null);
    try {
      const { certificate } = await mc.api.smime.add({ data: await base64(file), password });
      setFile(null);
      setPassword("");
      if (input.current) input.current.value = "";
      toast(t("Certificate added. Mail from {address} is now signed.", { address: certificate.emails.join(", ") }));
      onAdded();
    } catch (err) {
      // The server says what is wrong with the file or password in words meant for the person.
      setError(err instanceof ApiError && err.status === 400 ? err.message : errorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Section title={t("Add a certificate")}>
      <form onSubmit={(e) => void add(e)}>
        <Row label={t("Certificate file")} description={t("A file ending in .p12 or .pfx")} htmlFor="cert-file">
          {/* The browser's own file button speaks the browser's language and looks like no other: ours stands in for it. */}
          <button type="button" className="btn btn-sm" onClick={() => input.current?.click()}>
            {t("Choose a file…")}
          </button>
          {file && <span className="cert-file-name">{file.name}</span>}
          <input
            ref={input}
            id="cert-file"
            hidden
            type="file"
            accept=".p12,.pfx,application/x-pkcs12"
            onChange={(e) => {
              setFile(e.target.files?.[0] ?? null);
              setError(null);
            }}
          />
        </Row>
        <Row label={t("The file's password")} description={t("Used once to open the file. It is not kept.")} htmlFor="cert-password">
          <input id="cert-password" className="input input-sm" type="password" autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} />
        </Row>
        {error && (
          <div className="set-row" role="alert">
            <span className="tone-warn">{error}</span>
          </div>
        )}
        <div className="set-row set-row-end">
          <button type="submit" className="btn btn-sm btn-primary" disabled={!file || busy}>
            {busy ? <Spinner size={12} /> : null} {t("Add certificate")}
          </button>
        </div>
      </form>
    </Section>
  );
}
