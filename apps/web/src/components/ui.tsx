import { hueFor, initials } from "@postern/core";
import type { Address } from "@postern/protocol";
import { Dialog as RDialog, DropdownMenu, Popover as RPopover, Switch as RSwitch, Tooltip as RTooltip } from "radix-ui";
import { X } from "lucide-react";
import { forwardRef, useRef, type ComponentPropsWithoutRef, type FormEvent, type ReactNode } from "react";
import { t } from "../lib/i18n";
import { formatKeys } from "../lib/shortcuts";

export function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(" ");
}

// ───────────────────────────── keys ──

export function Keys({ keys, className }: { keys: string; className?: string }) {
  const stepsArr = formatKeys(keys);
  // A shortcut the user removed: say so instead of drawing an empty key cap.
  if (!stepsArr.length) return <span className={cx("keys keys-none", className)}>{t("No shortcut")}</span>;
  return (
    <span className={cx("keys", className)} aria-label={stepsArr.map((step) => step.join(" ")).join(` ${t("then")} `)}>
      {stepsArr.map((step, i) => (
        <span key={i} style={{ display: "inline-flex", alignItems: "center", gap: 3 }}>
          {i > 0 && <span className="keys-then">{t("then")}</span>}
          {step.map((k, j) => (
            <kbd key={j} className="kbd">
              {k}
            </kbd>
          ))}
        </span>
      ))}
    </span>
  );
}

// ───────────────────────────── tooltip ──

export function Tip({ label, keys, children, side = "bottom" }: { label: ReactNode; keys?: string; children: ReactNode; side?: "top" | "bottom" | "left" | "right" }) {
  return (
    <RTooltip.Root>
      <RTooltip.Trigger asChild>{children}</RTooltip.Trigger>
      <RTooltip.Portal>
        <RTooltip.Content className="tooltip" side={side} sideOffset={6}>
          {label}
          {keys && <Keys keys={keys} />}
        </RTooltip.Content>
      </RTooltip.Portal>
    </RTooltip.Root>
  );
}

export const TooltipProvider = RTooltip.Provider;

// ───────────────────────────── icon button ──

type IconButtonProps = ComponentPropsWithoutRef<"button"> & { label: string; keys?: string; active?: boolean; size?: "sm" | "md"; tipSide?: "top" | "bottom" | "left" | "right" };

export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton({ label, keys, active, size = "md", className, children, tipSide, ...rest }, ref) {
  return (
    <Tip label={label} keys={keys} side={tipSide}>
      <button ref={ref} type="button" aria-label={label} data-active={active ? "true" : undefined} className={cx("icon-btn", size === "sm" && "icon-btn-sm", className)} {...rest}>
        {children}
      </button>
    </Tip>
  );
});

// ───────────────────────────── avatar ──

export function Avatar({ address, size = 32, vip }: { address: Address | undefined; size?: number; vip?: boolean }) {
  const hue = hueFor(address?.email ?? "?");
  return (
    <span className="avatar" style={{ "--size": `${size}px`, "--hue": hue } as React.CSSProperties} aria-hidden>
      {initials(address)}
      {vip && <span className="avatar-vip" />}
    </span>
  );
}

// ───────────────────────────── menu ──

export const Menu = DropdownMenu.Root;
export const MenuTrigger = DropdownMenu.Trigger;
export const MenuSub = DropdownMenu.Sub;

export function MenuContent({ children, align = "start", side, className }: { children: ReactNode; align?: "start" | "end" | "center"; side?: "top" | "bottom" | "left" | "right"; className?: string }) {
  return (
    <DropdownMenu.Portal>
      <DropdownMenu.Content className={cx("menu", className)} align={align} side={side} sideOffset={5} collisionPadding={8} loop>
        {children}
      </DropdownMenu.Content>
    </DropdownMenu.Portal>
  );
}

export function MenuItem({ icon, children, right, danger, onSelect, disabled }: { icon?: ReactNode; children: ReactNode; right?: ReactNode; danger?: boolean; onSelect?: (e: Event) => void; disabled?: boolean }) {
  return (
    <DropdownMenu.Item className={cx("menu-item", danger && "menu-item-danger")} onSelect={onSelect} disabled={disabled}>
      {icon}
      <span style={{ flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{children}</span>
      {right && <span className="menu-right">{right}</span>}
    </DropdownMenu.Item>
  );
}

export function MenuSubTrigger({ icon, children }: { icon?: ReactNode; children: ReactNode }) {
  return (
    <DropdownMenu.SubTrigger className="menu-item">
      {icon}
      <span style={{ flex: 1 }}>{children}</span>
      <span className="menu-right">›</span>
    </DropdownMenu.SubTrigger>
  );
}

export function MenuSubContent({ children }: { children: ReactNode }) {
  return (
    <DropdownMenu.Portal>
      <DropdownMenu.SubContent className="menu" sideOffset={4} collisionPadding={8}>
        {children}
      </DropdownMenu.SubContent>
    </DropdownMenu.Portal>
  );
}

/** One menu row of small choices side by side ("Select 10 · 25 · 50 · 100"); each is its own menu item for the keyboard. */
export function MenuChips({ icon, label, options }: { icon?: ReactNode; label: string; options: ReadonlyArray<{ label: string; ariaLabel?: string; onSelect: () => void }> }) {
  return (
    <div className="menu-chips" role="group" aria-label={label}>
      {icon}
      <span className="menu-chips-label">{label}</span>
      {options.map((o) => (
        <DropdownMenu.Item key={o.label} className="menu-chip tabular" aria-label={o.ariaLabel} onSelect={o.onSelect}>
          {o.label}
        </DropdownMenu.Item>
      ))}
    </div>
  );
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return <DropdownMenu.Label className="menu-label">{children}</DropdownMenu.Label>;
}

export function MenuSep() {
  return <DropdownMenu.Separator className="menu-sep" />;
}

// ───────────────────────────── dialog ──

/** The last element focused outside menus and dialogs: where the focus goes back to when a dialog closes. */
let lastFocus: HTMLElement | null = null;
if (typeof document !== "undefined") {
  document.addEventListener("focusin", (e) => {
    const el = e.target as HTMLElement;
    if (!el.closest?.('[role="menu"], [role="dialog"], [role="alertdialog"]')) lastFocus = el;
  });
}

/**
 * Dialogs opened from state have no trigger of their own, so closing one dropped the focus to the
 * page. It goes back to where it was, or to the list or message when that is gone.
 */
function useDialogOpener(open: boolean) {
  const opener = useRef<HTMLElement | null>(null);
  const was = useRef(false);
  if (open && !was.current) opener.current = lastFocus;
  was.current = open;
  return (e: Event) => {
    const back = opener.current?.isConnected && !opener.current.closest("[inert]") ? opener.current : document.querySelector<HTMLElement>(".list-scroll, [data-focus-home]");
    if (!back) return;
    e.preventDefault();
    back.focus({ preventScroll: true });
  };
}

export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  footer,
  wide,
  className,
  closeButton = true,
  outsideClose = true,
  locked = false,
  onSubmit,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description?: ReactNode;
  children?: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
  className?: string;
  /** The X in the corner. On by default; every dialog can be closed with it. */
  closeButton?: boolean;
  /** False for forms and multi-step flows: a stray click outside must not throw away what was typed. Esc and X still close. */
  outsideClose?: boolean;
  /** Only the dialog's own buttons close it (no X, no Esc, no outside click): for things that are shown once. */
  locked?: boolean;
  /** Makes the dialog a form: Enter in a field submits, and the footer's primary button should be type="submit". */
  onSubmit?: () => void;
}) {
  // While the dialog fades out, keep showing what it showed when it was open. Callers usually
  // clear the state behind `title` / `children` in the same breath as closing (a confirm
  // dialog's question, a temporary password), which would otherwise flash empty on the way out.
  const opener = useDialogOpener(open);
  const live = { title, description, children, footer };
  const lastOpen = useRef(live);
  if (open) lastOpen.current = live;
  ({ title, description, children, footer } = open ? live : lastOpen.current);
  const body = (
    <>
      {children && <div className="dialog-body">{children}</div>}
      {footer && <div className="dialog-footer">{footer}</div>}
    </>
  );
  const submit = (e: FormEvent) => {
    e.preventDefault();
    e.stopPropagation();
    onSubmit?.();
  };
  const showClose = closeButton && !locked;
  return (
    <RDialog.Root open={open} onOpenChange={onOpenChange}>
      <RDialog.Portal>
        <RDialog.Overlay className="dialog-overlay" />
        <RDialog.Content
          className={cx("dialog", wide && "dialog-wide", showClose && "has-close", className)}
          onInteractOutside={outsideClose && !locked ? undefined : (e) => e.preventDefault()}
          onEscapeKeyDown={locked ? (e) => e.preventDefault() : undefined}
          onCloseAutoFocus={opener}
        >
          <div className="dialog-header">
            <RDialog.Title className="dialog-title">{title}</RDialog.Title>
            {description ? <RDialog.Description className="dialog-desc">{description}</RDialog.Description> : <RDialog.Description className="sr-only">{typeof title === "string" ? title : ""}</RDialog.Description>}
          </div>
          {onSubmit ? (
            <form className="dialog-form" onSubmit={submit}>
              {body}
            </form>
          ) : (
            body
          )}
          {/* Last in the DOM so it is never the field that gets focus when the dialog opens. */}
          {showClose && (
            <RDialog.Close className="icon-btn dialog-close" aria-label={t("Close")}>
              <X aria-hidden />
            </RDialog.Close>
          )}
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}

export const DialogClose = RDialog.Close;

// ───────────────────────────── popover ──

export function Popover({ trigger, children, open, onOpenChange, align = "start", side, className }: { trigger: ReactNode; children: ReactNode; open?: boolean; onOpenChange?: (o: boolean) => void; align?: "start" | "end" | "center"; side?: "top" | "bottom" | "left" | "right"; className?: string }) {
  return (
    <RPopover.Root open={open} onOpenChange={onOpenChange}>
      <RPopover.Trigger asChild>{trigger}</RPopover.Trigger>
      <RPopover.Portal>
        <RPopover.Content className={cx("popover", className)} align={align} side={side} sideOffset={6} collisionPadding={8}>
          {children}
        </RPopover.Content>
      </RPopover.Portal>
    </RPopover.Root>
  );
}

// ───────────────────────────── switch ──

export function Switch({ checked, onChange, label, disabled, id }: { checked: boolean; onChange: (v: boolean) => void; label?: string; disabled?: boolean; id?: string }) {
  return <RSwitch.Root id={id} className="switch" checked={checked} onCheckedChange={onChange} aria-label={label} disabled={disabled} />;
}

// ───────────────────────────── misc ──

export function Spinner({ size = 16, label }: { size?: number; label?: string }) {
  return <span className="spinner" role="status" aria-label={label ?? t("Loading")} style={{ width: size, height: size }} />;
}

export function Segmented<T extends string>({ value, options, onChange, label }: { value: T; options: Array<{ value: T; label: ReactNode; icon?: ReactNode }>; onChange: (v: T) => void; label: string }) {
  return (
    <div className="segmented" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)}>
          {o.icon}
          {o.label}
        </button>
      ))}
    </div>
  );
}

export function Logo({ size = 28 }: { size?: number }) {
  // Postern: a small gate in the wall with a letter passing through; the flap's three
  // mailbox-coloured bands stand for many mailboxes, one private way in.
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden className="logo">
      <path d="M4 29.5V14a12 12 0 0 1 24 0v15.5h-4.2V14.2a7.8 7.8 0 0 0-15.6 0v15.3Z" fill="var(--logo-body, #17181c)" />
      <rect x="9.4" y="16.6" width="13.2" height="9.4" rx="2" fill="var(--logo-body, #17181c)" />
      <path d="M10.9 18.3 16 21.97l5.1-3.67" fill="none" stroke="#e0623f" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M12.8 18.3 16 20.6l3.2-2.3" fill="none" stroke="#4b63e6" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M14.6 18.3 16 19.31l1.4-1.01" fill="none" stroke="#169873" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

export function MailboxDot({ color, size = 8, title }: { color: string; size?: number; title?: string }) {
  return <span className="dot" title={title} style={{ "--dot": color, width: size, height: size } as React.CSSProperties} />;
}
