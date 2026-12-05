import { useCallback, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { errorText } from "../lib/errors";
import { t } from "../lib/i18n";
import { Dialog, Spinner } from "./ui";

export interface ConfirmRequest {
  title: string;
  /** What happens, and whether it can be undone. */
  description?: ReactNode;
  /** The verb on the button: "Delete tag", "Sign out". */
  confirmLabel: string;
  /** Red button. On by default: confirmations are for things that can't be taken back. */
  danger?: boolean;
  /** Does the thing. The dialog stays open with a spinner until it settles and reports a failure itself. */
  run: () => void | Promise<void>;
  /** Shown as a toast when it worked. */
  done?: string;
}

/**
 * One confirmation pattern for every action that deletes or can't be undone.
 * `const [confirm, confirmDialog] = useConfirm()` — call `confirm({...})` from a handler and
 * render `{confirmDialog}` once. Cancel is focused first; Esc, the X and a click outside cancel.
 */
export function useConfirm(): [(req: ConfirmRequest) => void, ReactNode] {
  const [req, setReq] = useState<ConfirmRequest | null>(null);
  const [busy, setBusy] = useState(false);
  const ask = useCallback((r: ConfirmRequest) => {
    setBusy(false);
    setReq(r);
  }, []);
  const close = () => {
    if (!busy) setReq(null);
  };
  const go = async () => {
    if (!req || busy) return;
    setBusy(true);
    try {
      await req.run();
      if (req.done) toast(req.done);
      setReq(null);
    } catch (e) {
      toast.error(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  const dialog = (
    <Dialog
      open={!!req}
      onOpenChange={(o) => !o && close()}
      title={req?.title ?? ""}
      description={req?.description}
      footer={
        <>
          <button type="button" className="btn" onClick={close} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="button" className={req?.danger === false ? "btn btn-primary" : "btn btn-danger"} onClick={() => void go()} disabled={busy}>
            {busy ? <Spinner size={12} /> : null} {req?.confirmLabel}
          </button>
        </>
      }
    />
  );
  return [ask, dialog];
}
