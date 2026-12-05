import { isHubUnreachableError } from "@postern/core";
import type { AccountSettings, DeviceSettings } from "@postern/protocol";
import { CircleAlert, CloudOff } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { useHubOffline } from "../../app/hooks";
import { useEngine, useMC } from "../../app/session";
import { cx, Spinner } from "../../components/ui";
import { errorText } from "../../lib/errors";
import { t } from "../../lib/i18n";

export function Page({ title, description, children, actions }: { title: string; description?: ReactNode; children: ReactNode; actions?: ReactNode }) {
  return (
    <div className="set-page">
      <header className="set-head">
        <div>
          <h1 className="set-title display">{title}</h1>
          {description && <p className="set-desc">{description}</p>}
        </div>
        {actions && <div className="set-actions">{actions}</div>}
      </header>
      {children}
    </div>
  );
}

export function Section({ title, description, children, danger }: { title?: string; description?: ReactNode; children: ReactNode; danger?: boolean }) {
  return (
    <section className={cx("set-section", danger && "is-danger")}>
      {title && <h2 className="set-section-title">{title}</h2>}
      {description && <p className="set-section-desc">{description}</p>}
      <div className="set-card">{children}</div>
    </section>
  );
}

export function Row({ label, description, children, htmlFor, stack }: { label: ReactNode; description?: ReactNode; children?: ReactNode; htmlFor?: string; stack?: boolean }) {
  return (
    <div className={cx("set-row", stack && "is-stack")}>
      <div className="set-row-text">
        {htmlFor ? (
          <label className="set-row-label" htmlFor={htmlFor}>
            {label}
          </label>
        ) : (
          <div className="set-row-label">{label}</div>
        )}
        {description && <div className="set-row-desc">{description}</div>}
      </div>
      {children && <div className="set-row-control">{children}</div>}
    </div>
  );
}

// Requests can answer out of order (dragging a colour, toggling twice): only the newest one may
// write its answer back, or the screen settles on an older value.
let latestSettingsSave = 0;

/**
 * How settings are saved, everywhere:
 * - switches, choices and colours apply at once (this hook) and say so only when it fails;
 * - a text field saves when you leave it or press Enter (`SavedInput`), with a quiet "Saved";
 * - several fields that belong together have one Save button.
 */
export function useUpdateSettings() {
  const mc = useMC();
  return useCallback(
    async (patch: { account?: Partial<AccountSettings>; device?: Partial<DeviceSettings> }) => {
      const mine = ++latestSettingsSave;
      const prevA = mc.store.getSingleton("settings");
      const prevD = mc.store.getSingleton("deviceSettings");
      if (patch.account) mc.store.setSingleton("settings", { ...prevA, ...patch.account });
      if (patch.device) mc.store.setSingleton("deviceSettings", { ...prevD, ...patch.device });
      try {
        const s = await mc.api.settings.update(patch);
        if (mine !== latestSettingsSave) return;
        mc.store.setSingleton("settings", { ...mc.store.getSingleton("settings"), ...s.account });
        mc.store.setSingleton("deviceSettings", { ...mc.store.getSingleton("deviceSettings"), ...s.device });
      } catch (e) {
        // Put back only what this save changed; a newer save owns everything it touched since.
        if (mine === latestSettingsSave) {
          const backA: Record<string, unknown> = {};
          for (const k of Object.keys(patch.account ?? {})) backA[k] = (prevA as unknown as Record<string, unknown>)[k];
          const backD: Record<string, unknown> = {};
          for (const k of Object.keys(patch.device ?? {})) backD[k] = (prevD as unknown as Record<string, unknown>)[k];
          mc.store.setSingleton("settings", { ...mc.store.getSingleton("settings"), ...backA });
          mc.store.setSingleton("deviceSettings", { ...mc.store.getSingleton("deviceSettings"), ...backD });
        }
        toast.error(t("That setting wasn't saved. {reason}", { reason: errorText(e) }), { id: "setting-failed" });
      }
    },
    [mc],
  );
}

/** What went wrong, in words for a person (see lib/errors). */
export function errorMessage(e: unknown): string {
  return errorText(e);
}

/** The quiet confirmation after a text field or form was saved. One at a time. */
export function savedToast(message: string = t("Saved")): void {
  toast(message, { id: "saved", duration: 1800 });
}

/**
 * A text field that saves when you leave it or press Enter. Shows "Saved" when it worked; on
 * failure it says why and goes back to the last saved text.
 */
export function SavedInput({
  value,
  onSave,
  id,
  type = "text",
  className = "input input-sm",
  placeholder,
  ariaLabel,
  required,
}: {
  value: string;
  onSave: (next: string) => Promise<unknown>;
  id?: string;
  type?: "text" | "email";
  className?: string;
  placeholder?: string;
  ariaLabel?: string;
  /** An empty field is not saved; it goes back to the last value. */
  required?: boolean;
}) {
  const [text, setText] = useState(value);
  const [busy, setBusy] = useState(false);
  const saved = useRef(value);
  useEffect(() => {
    saved.current = value;
    setText(value);
  }, [value]);
  const commit = async () => {
    const next = text.trim();
    if (next === saved.current.trim()) return;
    if (required && !next) {
      setText(saved.current);
      return;
    }
    setBusy(true);
    try {
      await onSave(next);
      saved.current = next;
      savedToast();
    } catch (e) {
      setText(saved.current);
      toast.error(t("That wasn't saved. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  return (
    <input
      id={id}
      type={type}
      className={className}
      value={text}
      placeholder={placeholder}
      aria-label={ariaLabel}
      aria-busy={busy}
      onChange={(e) => setText(e.target.value)}
      onBlur={() => void commit()}
      onKeyDown={(e) => {
        if (e.key === "Enter") e.currentTarget.blur();
        if (e.key === "Escape") {
          setText(saved.current);
          e.stopPropagation();
        }
      }}
    />
  );
}

/**
 * A page section that comes from the Hub and the Hub can't be reached (apps that fetch mail
 * themselves keep working without it). Shown instead of an error.
 */
export function HubOffline({ what, onRetry }: { what?: string; onRetry?: () => void }) {
  const engine = useEngine();
  return (
    <div className="hub-offline" role="status">
      <CloudOff aria-hidden />
      <h2 className="hub-offline-title">{t("Your Hub can't be reached")}</h2>
      <p className="hub-offline-body">
        {what ?? t("This page comes from your Hub")}
        {engine?.hubHost ? ` (${engine.hubHost})` : ""}. {t("Mail keeps working on this device, and your changes are sent when the Hub is back.")}
      </p>
      {onRetry && (
        <button type="button" className="btn btn-sm" onClick={onRetry}>
          {t("Try again")}
        </button>
      )}
    </div>
  );
}

/** True when this error means "this device's Hub is away" (only in apps that fetch mail themselves). */
export function useIsHubOfflineError(): (e: unknown) => boolean {
  const engine = useEngine();
  return useCallback((e: unknown) => !!engine && isHubUnreachableError(e), [engine]);
}

/** Run `reload` when the Hub becomes reachable again, e.g. to refetch a Hub-only page. */
export function useReloadWhenHubBack(reload: () => void): void {
  const offline = useHubOffline();
  const was = useRef(offline);
  const fn = useRef(reload);
  fn.current = reload;
  useEffect(() => {
    if (was.current && !offline) fn.current();
    was.current = offline;
  }, [offline]);
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="set-empty">{children}</div>;
}

// ───────────────────────────── loading a list from the Hub ──

export interface Load<T> {
  /** null until the first answer. Kept while a reload runs or fails. */
  data: T | null;
  error: unknown;
  loading: boolean;
  reload: () => void;
  /** Change the loaded data in place (after adding or removing an item). */
  setData: (update: (data: T) => T) => void;
}

/** Fetch something for a settings page: loading, loaded, failed (with a way to try again). */
export function useLoad<T>(fetcher: () => Promise<T>, deps: readonly unknown[] = []): Load<T> {
  const [state, setState] = useState<{ data: T | null; error: unknown; loading: boolean }>({ data: null, error: null, loading: true });
  const [tick, setTick] = useState(0);
  const fn = useRef(fetcher);
  fn.current = fetcher;
  useEffect(() => {
    let stale = false;
    setState((s) => ({ ...s, loading: true, error: null }));
    fn.current().then(
      (data) => {
        if (!stale) setState({ data, error: null, loading: false });
      },
      (error: unknown) => {
        if (!stale) setState((s) => ({ data: s.data, error: error ?? new Error("failed"), loading: false }));
      },
    );
    return () => {
      stale = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tick, ...deps]);
  const reload = useCallback(() => setTick((n) => n + 1), []);
  const setData = useCallback((update: (data: T) => T) => setState((s) => (s.data === null ? s : { ...s, data: update(s.data) })), []);
  return { ...state, reload, setData };
}

/** "Couldn't load … — Try again": a failed list never pretends to be empty and never spins forever. */
export function LoadError({ what, error, onRetry }: { what: string; error?: unknown; onRetry: () => void }) {
  return (
    <div className="load-error" role="alert">
      <CircleAlert aria-hidden />
      <div className="load-error-text">
        <div className="load-error-title">{t("Couldn't load {what}.", { what })}</div>
        <div className="hint">{errorText(error)}</div>
      </div>
      <button type="button" className="btn btn-sm" onClick={onRetry}>
        {t("Try again")}
      </button>
    </div>
  );
}

/** The three states of a loaded list in one place: spinner, error with retry, or the content. */
export function Loaded<T>({ load, what, children }: { load: Load<T>; what: string; children: (data: T) => ReactNode }) {
  if (load.data === null) {
    if (load.error) return <LoadError what={what} error={load.error} onRetry={load.reload} />;
    return (
      <div className="set-row" aria-busy>
        <Spinner size={14} />
      </div>
    );
  }
  return <>{children(load.data)}</>;
}

// ───────────────────────────── colours ──

/** The one set of colours for mailboxes, spaces and tags. */
export const COLOR_SWATCHES = ["#e0623f", "#d9467a", "#8b5cf6", "#4b63e6", "#0ea5e9", "#169873", "#65a30d", "#c98a06", "#64748b"];

export function ColorPicker({ value, onChange, label, swatches = COLOR_SWATCHES }: { value: string; onChange: (c: string) => void; label: string; swatches?: string[] }) {
  // Dragging in the system colour panel fires on every movement: show it at once, save when it rests.
  const [draft, setDraft] = useState<string | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const commit = useRef(onChange);
  commit.current = onChange;
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );
  // The picked colour stays on screen until the saved value catches up (or the save failed).
  useEffect(() => setDraft(null), [value]);
  const shown = (draft ?? value).toLowerCase();
  const custom = !swatches.includes(shown);
  return (
    <div className="swatches" role="radiogroup" aria-label={label}>
      {swatches.map((c) => (
        <button key={c} type="button" role="radio" aria-checked={shown === c} className={cx("swatch", shown === c && "is-on")} style={{ background: c }} onClick={() => onChange(c)} aria-label={c} />
      ))}
      <label className={cx("swatch swatch-custom", custom && "is-on")} title={t("Custom color")} style={custom ? { background: shown } : undefined}>
        <input
          type="color"
          value={shown}
          aria-label={t("Custom color")}
          onChange={(e) => {
            const next = e.target.value;
            setDraft(next);
            if (timer.current) clearTimeout(timer.current);
            timer.current = setTimeout(() => {
              commit.current(next);
              timer.current = setTimeout(() => setDraft(null), 4000);
            }, 350);
          }}
        />
      </label>
    </div>
  );
}
