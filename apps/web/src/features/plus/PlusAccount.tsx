import { plusStatusOrNull, type ApiClient } from "@postern/core";
import type { PlusStatus } from "@postern/protocol";
import { ExternalLink } from "lucide-react";
import { useEffect, useState } from "react";
import { openExternal } from "../../app/client";
import { useMC, useSession } from "../../app/session";
import { Dialog, Spinner } from "../../components/ui";
import { t } from "../../lib/i18n";
import { Row } from "../settings/common";
import { plusDate, plusDeleteNext, plusDeletePageUrl, plusRows, type PlusDeleteApi, type PlusDeleteStep } from "./model";
import { PlusWordmark } from "./PlusWordmark";

/**
 * The last answer of GET /api/v1/plus in this tab: undefined until one arrived. When the Hub
 * can't be asked (offline), the section keeps what it showed instead of disappearing.
 */
let lastKnown: PlusStatus | null | undefined;

/** Forgets the remembered answer (tests). */
export function resetPlusStatusForTests(): void {
  lastKnown = undefined;
}

/** Asks the Hub whether it is a Postern+ Hub; null on a self-hosted one. */
export async function loadPlusStatus(api: ApiClient, signal?: AbortSignal): Promise<PlusStatus | null> {
  try {
    lastKnown = await plusStatusOrNull(api, signal);
  } catch {
    // Offline or a passing failure: keep the last known answer (none yet: nothing shown).
  }
  return lastKnown ?? null;
}

/** The Postern+ status of this account, or null (self-hosted, or not known yet). */
export function usePlusStatus(): PlusStatus | null {
  const mc = useMC();
  const [status, setStatus] = useState<PlusStatus | null>(lastKnown ?? null);
  useEffect(() => {
    const ctl = new AbortController();
    void loadPlusStatus(mc.api, ctl.signal).then((s) => {
      if (!ctl.signal.aborted) setStatus(s);
    });
    return () => ctl.abort();
  }, [mc]);
  return status;
}

/** Settings → Account on a Postern+ Hub: the plan, its status, managing it and deleting the account. */
export function PlusAccountSection({ status }: { status: PlusStatus }) {
  const mc = useMC();
  const [deleting, setDeleting] = useState(false);
  const member = status.role === "member";
  return (
    <section className="set-section" aria-labelledby="plus-account-title">
      <h2 className="set-section-title" id="plus-account-title">
        <PlusWordmark />
      </h2>
      <div className="set-card">
        {plusRows(status).map((r) => (
          <Row key={r.label} label={r.label} description={r.note}>
            {r.value ? <span>{r.value}</span> : null}
          </Row>
        ))}
        <div className="set-row">
          <div className="set-row-text">
            <div className="set-row-desc">{t("Opens your Postern+ account in the browser.")}</div>
          </div>
          <div className="set-row-control plus-actions">
            <button type="button" className="btn btn-sm" onClick={() => openExternal(status.portalUrl)}>
              <ExternalLink /> {t("Manage account")}
            </button>
            <button type="button" className="btn btn-sm btn-danger" onClick={() => setDeleting(true)}>
              {member ? t("Leave family plan") : t("Delete account")}
            </button>
          </div>
        </div>
      </div>
      <PlusDeleteDialog open={deleting} onOpenChange={setDeleting} status={status} api={mc.api.plus} />
    </section>
  );
}

/** Confirmation → step-up when the Hub asks for it → done (then signed out). */
export function PlusDeleteDialog({
  open,
  onOpenChange,
  status,
  api,
  initialStep = { kind: "confirm" },
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  status: PlusStatus;
  api: PlusDeleteApi;
  /** Where the dialog starts (tests draw each step). */
  initialStep?: PlusDeleteStep;
}) {
  const { signOut } = useSession();
  const [step, setStep] = useState<PlusDeleteStep>(initialStep);
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const member = status.role === "member";

  const reset = () => {
    setStep({ kind: "confirm" });
    setPassword("");
    setCode("");
  };
  const close = () => {
    if (busy) return;
    if (step.kind === "done") {
      // The account is gone: sign out the way the app always does (the mail kept here is removed).
      setBusy(true);
      void signOut().finally(() => setBusy(false));
      return;
    }
    onOpenChange(false);
    reset();
  };
  const submit = async () => {
    if (busy) return;
    if (step.kind === "stepUp" && ((step.via === "password" && !password) || (step.via === "code" && !code.trim()))) return;
    setBusy(true);
    const next = await plusDeleteNext(api, step, { password, code });
    setBusy(false);
    setStep(next);
    if (next.kind === "stepUp") {
      setPassword("");
      setCode("");
    }
  };
  const inBrowser = () => {
    openExternal(plusDeletePageUrl(status));
    onOpenChange(false);
    reset();
  };

  const cancelBtn = (
    <button type="button" className="btn" onClick={close} disabled={busy}>
      {t("Cancel")}
    </button>
  );

  if (step.kind === "done") {
    const date = plusDate(step.deletesAt) ?? step.deletesAt;
    return (
      <Dialog
        open={open}
        onOpenChange={(o) => !o && close()}
        locked
        title={member ? t("You left the family plan") : t("Account deleted")}
        description={
          member
            ? t("Your user is deleted by {date}. You're now signed out.", { date })
            : t("Your Hub has stopped and everything is deleted by {date}. We've emailed you a confirmation. You're now signed out.", { date })
        }
        footer={
          <button type="button" className="btn btn-primary" onClick={close} disabled={busy} autoFocus>
            {busy ? <Spinner size={12} /> : null} {t("Done")}
          </button>
        }
      />
    );
  }

  if (step.kind === "error") {
    return (
      <Dialog
        open={open}
        onOpenChange={(o) => !o && close()}
        title={t("Couldn't delete your account")}
        description={step.message}
        footer={
          <>
            {cancelBtn}
            <button type="button" className="btn btn-primary" onClick={() => setStep({ kind: "confirm" })}>
              {t("Try again")}
            </button>
          </>
        }
      />
    );
  }

  if (step.kind === "stepUp") {
    const description =
      step.via === "password"
        ? t("Enter your password to continue.")
        : step.via === "code"
          ? t("Enter a code from your authenticator app, or finish in your browser.")
          : t("Finish deleting your account in your browser.");
    return (
      <Dialog
        open={open}
        onOpenChange={(o) => !o && close()}
        outsideClose={false}
        onSubmit={step.via === "browser" ? undefined : () => void submit()}
        title={t("Confirm it's you")}
        description={description}
        footer={
          <>
            {cancelBtn}
            {step.via !== "password" && (
              <button type="button" className={step.via === "browser" ? "btn btn-primary" : "btn"} onClick={inBrowser} disabled={busy}>
                <ExternalLink /> {t("Continue in browser")}
              </button>
            )}
            {step.via !== "browser" && (
              <button type="submit" className="btn btn-danger" disabled={busy || (step.via === "password" ? !password : !code.trim())}>
                {busy ? <Spinner size={12} /> : null} {t("Confirm")}
              </button>
            )}
          </>
        }
      >
        {step.error && (
          <p className="error-text" role="alert">
            {step.error}
          </p>
        )}
        {step.via === "password" && (
          <div className="field">
            <label htmlFor="plus-del-pw">{t("Password")}</label>
            <input id="plus-del-pw" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" autoFocus />
          </div>
        )}
        {step.via === "code" && (
          <div className="field">
            <label htmlFor="plus-del-code">{t("2FA code")}</label>
            <input
              id="plus-del-code"
              className="input input-mono otp-input"
              inputMode="numeric"
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              maxLength={7}
              placeholder="123 456"
              autoFocus
            />
          </div>
        )}
      </Dialog>
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => !o && close()}
      title={member ? t("Leave the family plan?") : t("Delete your Postern+ account?")}
      description={
        member
          ? t("Your user on this Hub is deleted with its mailboxes and settings. The rest of the family keeps using Postern+. Your mail at your providers isn't touched.")
          : t(
              "Your Hub stops right away. Your mailboxes, settings and the mail stored on it are deleted, and backups are erased within 30 days. Family members lose access too. Your mail at your providers, like Gmail, isn't touched.",
            )
      }
      footer={
        <>
          {cancelBtn}
          <button type="button" className="btn btn-danger" onClick={() => void submit()} disabled={busy}>
            {busy ? <Spinner size={12} /> : null} {member ? t("Leave") : t("Delete account")}
          </button>
        </>
      }
    />
  );
}
