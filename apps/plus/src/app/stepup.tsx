/**
 * Step-up: sensitive actions need the password again unless this session signed in within the
 * last 10 minutes. The action runs first without it; on `reauth_required` a dialog asks for the
 * password (or an authenticator code) and runs it again.
 */
import { createContext, useCallback, useContext, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ApiError } from "../lib/api";
import { errorText } from "../lib/errors";
import { t } from "../lib/i18n";
import { Alert, Button, Dialog, Field, PasswordInput } from "../components/ui";
import { useSession } from "./session";

export interface StepUpCredentials {
  password?: string;
  totp?: string;
}

export class StepUpCancelled extends Error {
  constructor() {
    super("cancelled");
    this.name = "StepUpCancelled";
  }
}

type Run = <T>(action: (cred: StepUpCredentials) => Promise<T>) => Promise<T>;

const Ctx = createContext<Run | null>(null);

interface Pending {
  action: (cred: StepUpCredentials) => Promise<unknown>;
  resolve: (v: unknown) => void;
  reject: (e: unknown) => void;
}

export function StepUpProvider({ children }: { children: ReactNode }) {
  const { session } = useSession();
  const [pending, setPending] = useState<Pending | null>(null);
  const [mode, setMode] = useState<"password" | "totp">("password");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const pendingRef = useRef<Pending | null>(null);

  const run = useCallback<Run>(async (action) => {
    try {
      return await action({});
    } catch (e) {
      if (!ApiError.is(e, "reauth_required")) throw e;
    }
    return new Promise((resolve, reject) => {
      const p: Pending = { action, resolve: resolve as (v: unknown) => void, reject };
      pendingRef.current = p;
      setPassword("");
      setCode("");
      setError(null);
      setMode("password");
      setPending(p);
    });
  }, []);

  const close = () => {
    pendingRef.current?.reject(new StepUpCancelled());
    pendingRef.current = null;
    setPending(null);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const p = pendingRef.current;
    if (!p) return;
    setBusy(true);
    setError(null);
    try {
      const v = await p.action(mode === "password" ? { password } : { totp: code.replace(/\s/g, "") });
      pendingRef.current = null;
      setPending(null);
      p.resolve(v);
    } catch (err) {
      if (ApiError.is(err, "reauth_required")) setError(mode === "password" ? t("Incorrect password.") : t("That code isn't right."));
      else {
        pendingRef.current = null;
        setPending(null);
        p.reject(err);
      }
    } finally {
      setBusy(false);
    }
  };

  const totp = !!session?.account.totpEnabled;
  return (
    <Ctx.Provider value={run}>
      {children}
      <Dialog open={!!pending} onClose={close} title={t("Confirm it's you")}>
        <form className="stack" onSubmit={submit}>
          <p className="muted">{t("For your safety, enter your password again to continue.")}</p>
          {error && <Alert kind="error">{error}</Alert>}
          {mode === "password" ? (
            <Field label={t("Password")}>
              {(id) => <PasswordInput id={id} value={password} onChange={setPassword} autoComplete="current-password" autoFocus required />}
            </Field>
          ) : (
            <Field label={t("Code from your authenticator app")}>
              {(id) => <input id={id} className="input otp-input tabular" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9 ]{6,7}" maxLength={7} value={code} onChange={(e) => setCode(e.target.value)} autoFocus required />}
            </Field>
          )}
          {totp && (
            <button type="button" className="link-btn" onClick={() => setMode(mode === "password" ? "totp" : "password")}>
              {mode === "password" ? t("Use an authenticator code instead") : t("Use your password instead")}
            </button>
          )}
          <div className="dialog-actions">
            <Button type="button" onClick={close}>
              {t("Cancel")}
            </Button>
            <Button type="submit" variant="primary" busy={busy}>
              {t("Confirm")}
            </Button>
          </div>
        </form>
      </Dialog>
    </Ctx.Provider>
  );
}

export function useStepUp(): Run {
  const c = useContext(Ctx);
  if (!c) throw new Error("useStepUp outside StepUpProvider");
  return c;
}

/** errorText that stays quiet when the person closed the step-up dialog. */
export function actionError(e: unknown): string | null {
  if (e instanceof StepUpCancelled) return null;
  return errorText(e);
}
