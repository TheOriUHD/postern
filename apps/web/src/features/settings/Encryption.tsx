import type { AccountEncryption } from "@postern/protocol";
import { Copy, Lock } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { useMC } from "../../app/session";
import { Dialog, Spinner } from "../../components/ui";
import { copyWithToast } from "../../lib/clipboard";
import { t } from "../../lib/i18n";
import { errorMessage, Row, Section, useLoad } from "./common";

/**
 * Settings → Security → Encryption password (docs/dev/ZERO-ACCESS.md). Shown when the Hub
 * offers it or the account already has one.
 */
export function EncryptionSection({ onChange }: { onChange?: () => void }) {
  const mc = useMC();
  const state = useLoad<AccountEncryption>(() => mc.api.account.encryption(), [mc]);
  const [dialog, setDialog] = useState<null | "on" | "change" | "off">(null);
  const [cur, setCur] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [recoveryKey, setRecoveryKey] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const st = state.data;
  if (!st || (!st.available && !st.enabled)) return null;

  const close = () => {
    if (busy) return;
    setDialog(null);
    setCur("");
    setNext("");
    setAgain("");
    setError(null);
  };

  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const turnOn = () =>
    run(async () => {
      const res = await mc.zeroAccess.enable(cur);
      setDialog(null);
      setCur("");
      setRecoveryKey(res.recoveryKey);
      state.reload();
      onChange?.();
    });

  const change = () =>
    run(async () => {
      if (next.length < 10) throw new Error(t("Use at least 10 characters."));
      if (next !== again) throw new Error(t("The new passwords don't match."));
      await mc.zeroAccess.changePassword(cur, next);
      close();
      setDialog(null);
      toast.success(t("Password changed. Your other devices were signed out."));
      state.reload();
      onChange?.();
    });

  const turnOff = () =>
    run(async () => {
      if (next.length < 10) throw new Error(t("Use at least 10 characters."));
      await mc.zeroAccess.disable(cur, next);
      setDialog(null);
      setCur("");
      setNext("");
      toast.success(t("Encryption password turned off. Your other devices were signed out."));
      state.reload();
      onChange?.();
    });

  const pwField = (id: string, label: string, value: string, set: (v: string) => void, auto: string, focus = false) => (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input id={id} className="input" type="password" value={value} onChange={(e) => set(e.target.value)} autoComplete={auto} autoFocus={focus} />
    </div>
  );

  return (
    <Section
      title={t("Encryption password")}
      description={t("Your password becomes the key to your data on the Hub: mailbox sign-ins, saved mail and attachments are locked with it. Whoever runs the Hub can't open them from its disk or its backups.")}
    >
      <Row
        label={st.enabled ? t("On") : t("Off")}
        description={
          st.enabled
            ? t("Your password unlocks your data. If you forget it, only your recovery key can set a new one.")
            : t("Turning it on signs out your other devices. You'll get a recovery key to keep.")
        }
      >
        {st.enabled ? (
          <div style={{ display: "flex", gap: 8 }}>
            <button type="button" className="btn btn-sm" onClick={() => setDialog("change")}>
              {t("Change…")}
            </button>
            <button type="button" className="btn btn-sm" onClick={() => setDialog("off")}>
              {t("Turn off…")}
            </button>
          </div>
        ) : (
          <button type="button" className="btn btn-sm btn-primary" onClick={() => setDialog("on")}>
            <Lock /> {t("Turn on…")}
          </button>
        )}
      </Row>

      <Dialog
        open={dialog === "on"}
        onOpenChange={(o) => (o ? null : close())}
        outsideClose={false}
        onSubmit={() => void turnOn()}
        title={t("Turn on the encryption password?")}
        description={t("Your current password becomes your encryption password. Enter it to continue.")}
        footer={
          <>
            <button type="button" className="btn" onClick={close} disabled={busy}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={!cur || busy}>
              {busy ? <Spinner size={12} /> : null} {t("Turn on")}
            </button>
          </>
        }
      >
        {error && <p className="error-text" role="alert">{error}</p>}
        {pwField("za-on-pw", t("Password"), cur, setCur, "current-password", true)}
      </Dialog>

      <Dialog
        open={recoveryKey !== null}
        onOpenChange={() => undefined}
        locked
        title={t("Save your recovery key")}
        description={t("If you forget your password, this key is the only way to set a new one. Nobody else can recover it for you, not even the Hub's administrator.")}
        footer={
          <button
            type="button"
            className="btn btn-primary"
            disabled={!saved}
            onClick={() => {
              setRecoveryKey(null);
              setSaved(false);
            }}
          >
            {t("Done")}
          </button>
        }
      >
        <p className="input-mono" style={{ userSelect: "all", fontSize: 15, letterSpacing: "0.04em", wordBreak: "break-word" }}>
          {recoveryKey}
        </p>
        <button type="button" className="btn btn-sm" onClick={() => recoveryKey && void copyWithToast(recoveryKey, t("Recovery key copied"))}>
          <Copy /> {t("Copy")}
        </button>
        <label className="check-row" style={{ marginTop: 12 }}>
          <input type="checkbox" className="checkbox" checked={saved} onChange={(e) => setSaved(e.target.checked)} /> {t("I saved it somewhere safe, like a password manager")}
        </label>
      </Dialog>

      <Dialog
        open={dialog === "change"}
        onOpenChange={(o) => (o ? null : close())}
        outsideClose={false}
        onSubmit={() => void change()}
        title={t("Change your password")}
        description={t("Your data stays locked with the same key; only your password changes. Your other devices are signed out.")}
        footer={
          <>
            <button type="button" className="btn" onClick={close} disabled={busy}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={!cur || !next || busy}>
              {busy ? <Spinner size={12} /> : null} {t("Change password")}
            </button>
          </>
        }
      >
        {error && <p className="error-text" role="alert">{error}</p>}
        {pwField("za-ch-cur", t("Current password"), cur, setCur, "current-password", true)}
        {pwField("za-ch-new", t("New password"), next, setNext, "new-password")}
        {pwField("za-ch-again", t("New password again"), again, setAgain, "new-password")}
      </Dialog>

      <Dialog
        open={dialog === "off"}
        onOpenChange={(o) => (o ? null : close())}
        outsideClose={false}
        onSubmit={() => void turnOff()}
        title={t("Turn off the encryption password?")}
        description={t("The Hub will be able to open your data again with its own key. Choose a new password for signing in. Your other devices are signed out.")}
        footer={
          <>
            <button type="button" className="btn" onClick={close} disabled={busy}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-danger" disabled={!cur || !next || busy}>
              {busy ? <Spinner size={12} /> : null} {t("Turn off")}
            </button>
          </>
        }
      >
        {error && <p className="error-text" role="alert">{error}</p>}
        {pwField("za-off-cur", t("Current password"), cur, setCur, "current-password", true)}
        {pwField("za-off-new", t("New password"), next, setNext, "new-password")}
      </Dialog>
    </Section>
  );
}
