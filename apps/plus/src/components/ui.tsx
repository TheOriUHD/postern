import { Check, Copy, Eye, EyeOff } from "lucide-react";
import { useEffect, useId, useRef, useState, type ButtonHTMLAttributes, type ReactNode } from "react";
import { t } from "../lib/i18n";

export function cx(...c: (string | false | null | undefined)[]): string {
  return c.filter(Boolean).join(" ");
}

/** The Postern gate. */
export function Logo({ size = 28 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true" className="logo" focusable="false">
      <path d="M4 29.5V14a12 12 0 0 1 24 0v15.5h-4.2V14.2a7.8 7.8 0 0 0-15.6 0v15.3Z" fill="var(--logo-body)" />
      <rect x="9.4" y="16.6" width="13.2" height="9.4" rx="2" fill="var(--logo-body)" />
      <path d="M10.9 18.3 16 21.97l5.1-3.67" fill="none" stroke="#e0623f" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M12.8 18.3 16 20.6l3.2-2.3" fill="none" stroke="#4b63e6" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M14.6 18.3 16 19.31l1.4-1.01" fill="none" stroke="#169873" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

/** "Postern" in the display font and a yellow "+", no space. Screen readers hear "Postern+". */
export function Wordmark({ size = 18, logo = true }: { size?: number; logo?: boolean }) {
  return (
    <span className="wordmark" style={{ fontSize: size }}>
      {logo && <Logo size={Math.round(size * 1.45)} />}
      <span className="wordmark-text" aria-label="Postern+" role="img">
        <span aria-hidden="true">Postern</span>
        <span className="wordmark-plus" aria-hidden="true">
          +
        </span>
      </span>
    </span>
  );
}

export function Spinner({ label }: { label?: string }) {
  return (
    <span className="spinner" role={label ? "status" : undefined} aria-label={label}>
      <span aria-hidden="true" />
    </span>
  );
}

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "danger" | "ghost" | "default";
  size?: "sm" | "md" | "lg";
  busy?: boolean;
  block?: boolean;
};

export function Button({ variant = "default", size = "md", busy, block, className, children, disabled, type = "button", ...rest }: ButtonProps) {
  return (
    <button
      type={type}
      className={cx("btn", variant !== "default" && `btn-${variant}`, size !== "md" && `btn-${size}`, block && "btn-block", busy && "is-busy", className)}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
      {...rest}
    >
      {busy && <Spinner />}
      <span className="btn-label">{children}</span>
    </button>
  );
}

/** A label, the control (render prop gets the id), a hint and an error that is announced. */
export function Field({ label, hint, error, children, optional }: { label: ReactNode; hint?: ReactNode; error?: string | null; optional?: boolean; children: (id: string, describedBy: string | undefined) => ReactNode }) {
  const id = useId();
  const hintId = `${id}-hint`;
  const errId = `${id}-err`;
  const describedBy = [hint ? hintId : null, error ? errId : null].filter(Boolean).join(" ") || undefined;
  return (
    <div className="field">
      <label htmlFor={id}>
        {label}
        {optional && <span className="optional"> {t("(optional)")}</span>}
      </label>
      {children(id, describedBy)}
      {hint && (
        <span className="hint" id={hintId}>
          {hint}
        </span>
      )}
      {error && (
        <span className="field-error" id={errId} role="alert">
          {error}
        </span>
      )}
    </div>
  );
}

export function PasswordInput({
  id,
  value,
  onChange,
  autoComplete,
  autoFocus,
  required,
  describedBy,
  invalid,
  minLength,
}: {
  id: string;
  value: string;
  onChange: (v: string) => void;
  autoComplete: "current-password" | "new-password";
  autoFocus?: boolean;
  required?: boolean;
  describedBy?: string;
  invalid?: boolean;
  minLength?: number;
}) {
  const [shown, setShown] = useState(false);
  return (
    <span className="password-input">
      <input
        id={id}
        className="input"
        type={shown ? "text" : "password"}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        autoComplete={autoComplete}
        autoFocus={autoFocus}
        required={required}
        minLength={minLength}
        spellCheck={false}
        autoCapitalize="off"
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
      />
      <button type="button" className="password-toggle" onClick={() => setShown((s) => !s)} aria-label={shown ? t("Hide password") : t("Show password")} aria-pressed={shown}>
        {shown ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
      </button>
    </span>
  );
}

/** A 6-digit code field (paste-friendly, one-time-code autofill). */
export function CodeInput({ id, value, onChange, autoFocus, describedBy, length = 6 }: { id: string; value: string; onChange: (v: string) => void; autoFocus?: boolean; describedBy?: string; length?: number }) {
  return (
    <input
      id={id}
      className="input otp-input tabular"
      inputMode="numeric"
      autoComplete="one-time-code"
      maxLength={length + 1}
      value={value}
      onChange={(e) => onChange(e.target.value.replace(/[^\d]/g, "").slice(0, length))}
      autoFocus={autoFocus}
      aria-describedby={describedBy}
      required
    />
  );
}

export function Alert({ kind = "info", children, title }: { kind?: "info" | "error" | "success" | "warn"; children: ReactNode; title?: ReactNode }) {
  return (
    <div className={`alert alert-${kind}`} role={kind === "error" ? "alert" : "status"}>
      {title && <p className="alert-title">{title}</p>}
      <div className="alert-body">{children}</div>
    </div>
  );
}

export function Badge({ tone = "neutral", children }: { tone?: "neutral" | "ok" | "warn" | "danger" | "accent"; children: ReactNode }) {
  return <span className={`badge badge-${tone}`}>{children}</span>;
}

/** A modal on the native <dialog>: focus is trapped and Escape closes it. */
export function Dialog({ open, onClose, title, children, wide }: { open: boolean; onClose: () => void; title: ReactNode; children: ReactNode; wide?: boolean }) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) {
      if (typeof d.showModal === "function") d.showModal();
      else d.setAttribute("open", "");
    } else if (!open && d.open) {
      if (typeof d.close === "function") d.close();
      else d.removeAttribute("open");
    }
  }, [open]);
  return (
    <dialog
      ref={ref}
      className={cx("dialog", wide && "dialog-wide")}
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === ref.current) onClose();
      }}
    >
      {open && (
        <div className="dialog-inner">
          <h2 id={titleId} className="dialog-title display">
            {title}
          </h2>
          {children}
        </div>
      )}
    </dialog>
  );
}

export function Section({ title, description, children, actions, id }: { title: ReactNode; description?: ReactNode; children?: ReactNode; actions?: ReactNode; id?: string }) {
  const hid = useId();
  return (
    <section className="card" aria-labelledby={hid} id={id}>
      <header className="card-head">
        <div>
          <h2 id={hid} className="card-title display">
            {title}
          </h2>
          {description && <p className="card-desc">{description}</p>}
        </div>
        {actions && <div className="card-actions">{actions}</div>}
      </header>
      {children}
    </section>
  );
}

export function PageHeader({ title, description }: { title: ReactNode; description?: ReactNode }) {
  return (
    <header className="page-head">
      <h1 className="page-title display">{title}</h1>
      {description && <p className="page-desc">{description}</p>}
    </header>
  );
}

export function Loading({ label }: { label?: string }) {
  return (
    <div className="loading">
      <Spinner label={label ?? t("Loading")} />
    </div>
  );
}

export function CopyButton({ text, label, onCopied, size = "sm" }: { text: string; label?: string; onCopied?: () => void; size?: "sm" | "md" }) {
  const [done, setDone] = useState(false);
  useEffect(() => {
    if (!done) return;
    const id = setTimeout(() => setDone(false), 2000);
    return () => clearTimeout(id);
  }, [done]);
  return (
    <Button
      size={size}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
          setDone(true);
          onCopied?.();
        } catch {
          /* clipboard blocked: the text is on screen to copy by hand */
        }
      }}
    >
      {done ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
      {done ? t("Copied") : (label ?? t("Copy"))}
      <span className="sr-only" aria-live="polite">
        {done ? t("Copied to the clipboard") : ""}
      </span>
    </Button>
  );
}

/** A two-column list of facts. */
export function Facts({ items }: { items: [ReactNode, ReactNode][] }) {
  return (
    <dl className="facts">
      {items.map(([k, v], i) => (
        <div key={i} className="fact">
          <dt>{k}</dt>
          <dd>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

/** Saves text as a file through a Blob URL. */
export function saveFile(name: string, text: string, type = "text/plain;charset=utf-8"): void {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
