import type { AuthMethod } from "@postern/protocol";
import { AtSign, ChevronRight, Cloud } from "lucide-react";
import type { ButtonHTMLAttributes, ReactNode } from "react";
import { cx } from "../../components/ui";
import { N_, t } from "../../lib/i18n";

/** Where a new mailbox lives, picked before the address is typed. */
export type ProviderPick = "google" | "microsoft" | "icloud" | "other";

/** Google's "G" in its four colours, as its sign-in branding asks for. */
export function GoogleLogo({ size = 18 }: { size?: number }) {
  return (
    <svg className="brand-logo" width={size} height={size} viewBox="0 0 48 48" aria-hidden focusable="false">
      <path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z" />
      <path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z" />
      <path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z" />
      <path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z" />
    </svg>
  );
}

/** Microsoft's four squares, as its sign-in branding asks for. */
export function MicrosoftLogo({ size = 18 }: { size?: number }) {
  return (
    <svg className="brand-logo" width={size} height={size} viewBox="0 0 21 21" aria-hidden focusable="false">
      <rect x="1" y="1" width="9" height="9" fill="#f25022" />
      <rect x="11" y="1" width="9" height="9" fill="#7fba00" />
      <rect x="1" y="11" width="9" height="9" fill="#00a4ef" />
      <rect x="11" y="11" width="9" height="9" fill="#ffb900" />
    </svg>
  );
}

export function ProviderMark({ provider, size = 22 }: { provider: ProviderPick; size?: number }) {
  if (provider === "google") return <GoogleLogo size={size} />;
  if (provider === "microsoft") return <MicrosoftLogo size={size - 2} />;
  if (provider === "icloud") return <Cloud className="provider-glyph is-icloud" aria-hidden />;
  return <AtSign className="provider-glyph" aria-hidden />;
}

interface ProviderInfo {
  id: ProviderPick;
  name: string;
  examples: string;
  /** Label and placeholder of the address field once this provider is picked. */
  field: string;
  placeholder: string;
  /** Sign-in methods to go straight to, in order, when the provider offers them. */
  prefer?: AuthMethod[];
}

export const PROVIDERS: readonly ProviderInfo[] = [
  { id: "google", name: "Google", examples: N_("Gmail, Google Workspace"), field: N_("Your Google address"), placeholder: "you@gmail.com", prefer: ["oauth"] },
  { id: "microsoft", name: "Microsoft", examples: N_("Outlook, Microsoft 365"), field: N_("Your Microsoft address"), placeholder: "you@outlook.com", prefer: ["oauth", "oauth_device"] },
  { id: "icloud", name: "iCloud", examples: N_("iCloud Mail, me.com"), field: N_("Your iCloud address"), placeholder: "you@icloud.com" },
  { id: "other", name: "Other", examples: N_("Fastmail, Yahoo, any IMAP"), field: N_("Email address"), placeholder: "you@example.com" },
];

export const providerInfo = (id: ProviderPick): ProviderInfo => PROVIDERS.find((p) => p.id === id)!;

/** Big provider tiles: the first thing to choose when adding a mailbox. */
export function ProviderTiles({ onPick, className }: { onPick: (p: ProviderPick) => void; className?: string }) {
  return (
    <div className={cx("provider-tiles", className)} role="list">
      {PROVIDERS.map((p) => (
        <div role="listitem" key={p.id}>
          <button type="button" className="provider-tile" onClick={() => onPick(p.id)}>
            <span className="provider-tile-mark">
              <ProviderMark provider={p.id} />
            </span>
            <span className="provider-tile-text">
              <span className="provider-tile-name">{p.name === "Other" ? t("Other") : p.name}</span>
              <span className="provider-tile-sub">{t(p.examples)}</span>
            </span>
            <ChevronRight className="provider-tile-chev" aria-hidden />
          </button>
        </div>
      ))}
    </div>
  );
}

/**
 * The providers' own sign-in buttons ("Sign in with Google", "Sign in with Microsoft"), drawn the
 * way their branding guidelines ask: logo on the left, neutral fill, their wording.
 */
export function BrandSignInButton({ brand, children, className, ...rest }: { brand: "google" | "microsoft"; children: ReactNode } & ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button type="button" className={cx("brand-btn", `brand-${brand}`, className)} {...rest}>
      {brand === "google" ? <GoogleLogo size={18} /> : <MicrosoftLogo size={17} />}
      <span>{children}</span>
    </button>
  );
}
