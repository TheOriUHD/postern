import { Download, Printer } from "lucide-react";
import { useId, useState, type FormEvent, type ReactNode } from "react";
import { api } from "../lib/api";
import { unlockBox } from "../lib/crypto";
import { t } from "../lib/i18n";
import { Alert, Button, CopyButton, Field, PasswordInput, saveFile } from "./ui";

/** Unlocks the running Hub: its fresh public key, then the data key sealed to it. */
export async function unlockHub(dek: Uint8Array): Promise<void> {
  const { publicKey } = await api.get<{ publicKey: string }>("/api/encryption/unlock-key");
  await api.post("/api/encryption/unlock", { sealedKey: await unlockBox(publicKey, dek) });
}

/** Zero-access, in plain words. */
export function EncryptionExplainer() {
  return (
    <div className="prose">
      <p>{t("Your Hub keeps your mailbox sign-ins, settings and search index encrypted with a key only you can open: your encryption password unlocks it, in your browser or app.")}</p>
      <p>{t("It's separate from your account password on purpose. Your account password lets you manage Postern+. Your encryption password protects your mail data, so neither we nor anyone with access to our servers can read it.")}</p>
      <p>
        <strong>{t("We can't reset it.")}</strong> {t("If you forget it, only your recovery key gets you back in. Without either, your Hub's data has to be deleted and set up again.")}
      </p>
    </div>
  );
}

const MIN = 10;

/** New encryption password and its confirmation. `avoid` is the account password, when known. */
export function NewEncryptionPassword({ onSubmit, busy, submitLabel, avoid, children }: { onSubmit: (password: string) => void; busy: boolean; submitLabel: string; avoid?: string; children?: ReactNode }) {
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<{ field: "password" | "confirm"; text: string } | null>(null);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (password.length < MIN) return setError({ field: "password", text: t("Use at least {n} characters.", { n: MIN }) });
    if (avoid && password === avoid) return setError({ field: "password", text: t("Use a different password from your account password.") });
    if (password !== confirm) return setError({ field: "confirm", text: t("The passwords don't match.") });
    setError(null);
    onSubmit(password);
  };
  return (
    <form className="stack" onSubmit={submit} noValidate>
      {children}
      <Field label={t("Encryption password")} hint={t("At least {n} characters. A few unrelated words work well.", { n: MIN })} error={error?.field === "password" ? error.text : null}>
        {(id, d) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="new-password" required describedBy={d} invalid={error?.field === "password"} />}
      </Field>
      <Field label={t("Repeat encryption password")} error={error?.field === "confirm" ? error.text : null}>
        {(id, d) => <PasswordInput id={id} value={confirm} onChange={setConfirm} autoComplete="new-password" required describedBy={d} invalid={error?.field === "confirm"} />}
      </Field>
      <Button type="submit" variant="primary" block busy={busy}>
        {submitLabel}
      </Button>
    </form>
  );
}

function recoveryFile(key: string, email: string): string {
  return [
    t("Postern+ recovery key"),
    "",
    t("Account: {email}", { email }),
    "",
    key,
    "",
    t("This key opens your encrypted Hub data if you forget your encryption password."),
    t("Keep it somewhere safe and offline. Anyone with this key and access to your account can read your data."),
    "",
  ].join("\n");
}

/** Shows the recovery key once; Continue needs a copy, download or print and the checkbox. */
export function RecoveryKeyView({ recoveryKey, email, onContinue, busy, continueLabel }: { recoveryKey: string; email: string; onContinue: () => void; busy?: boolean; continueLabel: string }) {
  const [saved, setSaved] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const checkId = useId();
  const hintId = useId();
  return (
    <div className="stack">
      <div className="recovery-key recovery-print">
        <p className="recovery-print-only">{t("Postern+ recovery key for {email}", { email })}</p>
        <code className="recovery-key-text tabular" aria-label={t("Recovery key")}>
          {recoveryKey}
        </code>
      </div>
      <div className="button-row">
        <CopyButton text={recoveryKey} label={t("Copy")} onCopied={() => setSaved(true)} size="md" />
        <Button
          onClick={() => {
            saveFile("postern-plus-recovery-key.txt", recoveryFile(recoveryKey, email));
            setSaved(true);
          }}
        >
          <Download aria-hidden="true" />
          {t("Download")}
        </Button>
        <Button
          onClick={() => {
            window.print();
            setSaved(true);
          }}
        >
          <Printer aria-hidden="true" />
          {t("Print")}
        </Button>
      </div>
      <label className="check" htmlFor={checkId}>
        <input id={checkId} type="checkbox" className="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} disabled={!saved} aria-describedby={hintId} />
        <span>{t("I saved my recovery key somewhere safe")}</span>
      </label>
      <p className="hint" id={hintId}>
        {saved ? t("You won't see this key again.") : t("Copy, download or print the key first.")}
      </p>
      <Button variant="primary" block onClick={onContinue} disabled={!saved || !confirmed} busy={busy}>
        {continueLabel}
      </Button>
    </div>
  );
}

/** "Your Hub is locked": the encryption password unlocks it. */
export function LockedNotice({ action }: { action?: ReactNode }) {
  return (
    <Alert kind="warn" title={t("Your Hub is locked")}>
      <p>{t("Your Hub restarted and needs your encryption password before it can sync mail and send notifications.")}</p>
      {action}
    </Alert>
  );
}
