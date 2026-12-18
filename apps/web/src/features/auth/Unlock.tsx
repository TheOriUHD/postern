import { ApiError } from "@postern/core";
import { Lock } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useMC, useSession } from "../../app/session";
import { Dialog, Spinner } from "../../components/ui";
import { t } from "../../lib/i18n";

/**
 * Zero-access encryption (docs/dev/ZERO-ACCESS.md): when the Hub restarted, the user's data is
 * locked until a device sends the key. This device does that by itself when it still holds the
 * account key; otherwise it asks for the password once.
 */
export function UnlockGate() {
  const mc = useMC();
  const { status } = useSession();
  const [ask, setAsk] = useState(false);
  const [pw, setPw] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const checking = useRef(false);

  const check = useCallback(async () => {
    if (checking.current) return;
    checking.current = true;
    try {
      const s = await mc.api.auth.session();
      mc.zeroAccess.setUser(s.user);
      if (!s.locked) return;
      if (await mc.zeroAccess.unlockWithAccountKey().catch(() => false)) {
        void mc.sync.pull();
        return;
      }
      setAsk(true);
    } catch {
      /* offline or signed out: handled elsewhere */
    } finally {
      checking.current = false;
    }
  }, [mc]);

  useEffect(() => {
    if (status !== "signedIn") return;
    void check();
    const a = mc.api.events.on("locked", () => void check());
    const b = mc.sync.events.on("locked", () => void check());
    return () => {
      a();
      b();
    };
  }, [mc, status, check]);

  const unlock = async () => {
    setBusy(true);
    setError(null);
    try {
      await mc.zeroAccess.unlockWithPassword(pw);
      setAsk(false);
      setPw("");
      void mc.sync.pull();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : t("That password doesn't unlock your data."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open={ask}
      onOpenChange={(o) => !o && !busy && setAsk(false)}
      outsideClose={false}
      onSubmit={() => void unlock()}
      title={t("Unlock your data")}
      description={t("Your Hub restarted, and your data is locked with your password. Enter it once to unlock it on the Hub.")}
      footer={
        <>
          <button type="button" className="btn" onClick={() => setAsk(false)} disabled={busy}>
            {t("Later")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={!pw || busy}>
            {busy ? <Spinner size={12} /> : <Lock />} {t("Unlock")}
          </button>
        </>
      }
    >
      {error && (
        <p className="error-text" role="alert">
          {error}
        </p>
      )}
      <div className="field">
        <label htmlFor="unlock-pw">{t("Password")}</label>
        <input id="unlock-pw" className="input" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="current-password" autoFocus />
      </div>
    </Dialog>
  );
}

/** Sign-in page: set a new password with the recovery key. */
export function RecoverDialog({ open, onOpenChange, email: initialEmail, onRecovered }: { open: boolean; onOpenChange: (o: boolean) => void; email: string; onRecovered?: (email: string) => void }) {
  const mc = useMC();
  const [email, setEmail] = useState(initialEmail);
  const [key, setKey] = useState("");
  const [pw, setPw] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  useEffect(() => {
    if (open) {
      setEmail(initialEmail);
      setDone(false);
      setError(null);
    }
  }, [open, initialEmail]);

  const submit = async () => {
    if (done) return onOpenChange(false);
    setBusy(true);
    setError(null);
    try {
      if (pw.length < 10) throw new Error(t("Use at least 10 characters for your new password."));
      await mc.zeroAccess.recover(email, key, pw);
      onRecovered?.(email);
      setDone(true);
      setKey("");
      setPw("");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !busy && onOpenChange(o)}
      outsideClose={false}
      onSubmit={() => void submit()}
      title={done ? t("New password set") : t("Use your recovery key")}
      description={done ? t("Sign in with your new password. Your other devices were signed out.") : t("Enter the recovery key you saved when you turned on your encryption password, then choose a new password.")}
      footer={
        done ? (
          <button type="submit" className="btn btn-primary">
            {t("Sign in")}
          </button>
        ) : (
          <>
            <button type="button" className="btn" onClick={() => onOpenChange(false)} disabled={busy}>
              {t("Cancel")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={!email || !key || !pw || busy}>
              {busy ? <Spinner size={12} /> : null} {t("Set new password")}
            </button>
          </>
        )
      }
    >
      {!done && (
        <>
          {error && (
            <p className="error-text" role="alert">
              {error}
            </p>
          )}
          <div className="field">
            <label htmlFor="rk-email">{t("Email")}</label>
            <input id="rk-email" className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="username" />
          </div>
          <div className="field">
            <label htmlFor="rk-key">{t("Recovery key")}</label>
            <input id="rk-key" className="input input-mono" value={key} onChange={(e) => setKey(e.target.value)} placeholder="XXXX-XXXX-XXXX-…" autoComplete="off" spellCheck={false} />
          </div>
          <div className="field">
            <label htmlFor="rk-pw">{t("New password")}</label>
            <input id="rk-pw" className="input" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="new-password" />
          </div>
        </>
      )}
    </Dialog>
  );
}
