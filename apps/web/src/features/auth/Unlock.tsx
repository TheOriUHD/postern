import { ApiError, WrongKeyError } from "@postern/core";
import { Lock } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { desktop } from "../../app/client";
import { useMC, useSession } from "../../app/session";
import { errorText } from "../../lib/errors";
import { ui } from "../../app/ui";
import { openExternal } from "../../app/client";
import { usePlusStatus } from "../plus/PlusAccount";
import { plusEncryptionPageUrl } from "../plus/model";
import { forgetAccountKeys, recallAccountKey, rememberAccountKey } from "./keyStore";
import { Dialog, Spinner } from "../../components/ui";
import { t } from "../../lib/i18n";

/**
 * Zero-access encryption (docs/dev/ZERO-ACCESS.md): when the Hub restarted, the user's data is
 * locked until a device sends the key. This device does that by itself when it still holds the
 * account key; otherwise it asks for the password once.
 *
 * Served by a device engine (desktop and native apps), the engine holds the key and unlocks by
 * itself: the page asks only when the engine says it can't (its hello, `account.locked`), and
 * the password goes to the engine, which keeps the key for next time.
 */
export function UnlockGate() {
  const mc = useMC();
  const { status, engine, hub } = useSession();
  const viaEngine = engine !== null;
  const ask = ui.useStore((u) => u.unlockOpen);
  const setAsk = (open: boolean) => ui.set(open ? { unlockOpen: true, locked: true } : { unlockOpen: false });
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
      ui.set({ sessionUser: { name: s.user.name, email: s.user.email } });
      // This browser remembers K (keyStore): a restarted Hub unlocks without the password.
      let recalled = false;
      if (s.user.zeroAccess && !mc.zeroAccess.hasAccountKey) {
        const k = await recallAccountKey(s.user.id);
        if (k) {
          mc.zeroAccess.setAccountKey(k);
          recalled = true;
        }
      }
      if (!s.locked) {
        if (ui.get().locked) ui.set({ locked: false, unlockOpen: false });
        // Signed in with the password (K unwrapped then): keep it for the next restart.
        const k = mc.zeroAccess.accountKey;
        if (k && !recalled) void rememberAccountKey(s.user.id, k);
        return;
      }
      ui.set({ locked: true });
      const opened = await mc.zeroAccess.unlockWithAccountKey().catch(() => false);
      if (opened) {
        ui.set({ locked: false });
        mc.sync.markUnlocked();
        return;
      }
      if (recalled) {
        // The remembered key no longer opens the data (reset with the recovery key elsewhere).
        mc.zeroAccess.setAccountKey(null);
        void forgetAccountKeys();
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
    if (viaEngine) {
      const a = mc.sync.events.on("locked", () => setAsk(true));
      const b = mc.sync.events.on("unlocked", () => {
        ui.set({ locked: false, unlockOpen: false });
        setPw("");
      });
      return () => {
        a();
        b();
      };
    }
    void check();
    const a = mc.api.events.on("locked", () => void check());
    const b = mc.sync.events.on("locked", () => void check());
    return () => {
      a();
      b();
    };
  }, [mc, status, check, viaEngine]);

  const unlockViaEngine = async () => {
    if (desktop?.unlockAccount) {
      const r = await desktop.unlockAccount(pw);
      if (!r.ok) throw new Error(r.code === "wrong_password" || r.status === 403 ? t("That password doesn't unlock your data.") : errorText(r.message));
      return;
    }
    await mc.api.request("POST", "/engine/unlock", { body: { password: pw } });
  };

  const hosted = !!hub?.hosted;
  const plus = usePlusStatus();
  // A password that doesn't open the key: say so in words, never the crypto library's message.
  const wrongPassword = () =>
    hosted
      ? t("That isn't your encryption password. It's the one you chose when your Hub was set up, not the password you sign in to Postern+ with.")
      : t("That password doesn't unlock your data.");

  const unlock = async () => {
    setBusy(true);
    setError(null);
    try {
      if (viaEngine) await unlockViaEngine();
      else {
        await mc.zeroAccess.unlockWithPassword(pw);
        const k = mc.zeroAccess.accountKey;
        const id = mc.zeroAccess.userId;
        if (k && id) void rememberAccountKey(id, k);
      }
      ui.set({ locked: false, unlockOpen: false });
      setPw("");
      mc.sync.markUnlocked();
    } catch (e) {
      if (e instanceof WrongKeyError || (e instanceof ApiError && e.status === 403)) setError(wrongPassword());
      else if (e instanceof ApiError) setError(e.isNetwork ? t("Couldn't reach your Hub. Check your connection and try again.") : errorText(e));
      // The key library's words ("unsupported key derivation") are never the message.
      else setError(e instanceof Error && e.message && !/key|decrypt|cipher/i.test(e.message) ? errorText(e, wrongPassword()) : wrongPassword());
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
      description={hub?.hosted ? t("Your Hub restarted, and your data is locked with your encryption password. Enter it once to unlock it on the Hub.") : t("Your Hub restarted, and your data is locked with your password. Enter it once to unlock it on the Hub.")}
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
      <div className="field">
        <label htmlFor="unlock-pw">{hub?.hosted ? t("Encryption password") : t("Password")}</label>
        <input
          id="unlock-pw"
          className="input"
          type="password"
          value={pw}
          onChange={(e) => {
            setPw(e.target.value);
            if (error) setError(null);
          }}
          autoComplete="current-password"
          autoFocus
          aria-invalid={!!error}
          aria-describedby={error ? "unlock-error" : undefined}
        />
        {error && (
          <p className="error-text" id="unlock-error" role="alert">
            {error}
          </p>
        )}
        {hosted && plus?.portalUrl && (
          <p className="hint">
            {t("Forgot it?")}{" "}
            <button type="button" className="link-btn" onClick={() => openExternal(plusEncryptionPageUrl(plus))}>
              {t("Reset it with your recovery key")}
            </button>
          </p>
        )}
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
      if (e instanceof WrongKeyError || (e instanceof ApiError && e.status === 403)) setError(t("That recovery key doesn't match. Check it and try again. Your data is unchanged."));
      else if (e instanceof Error && e.message === "That isn't a recovery key.") setError(t("That isn't a recovery key."));
      else setError(errorText(e));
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
