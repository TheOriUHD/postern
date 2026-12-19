import { ExternalLink, Laptop, Monitor, Smartphone, TabletSmartphone, Terminal } from "lucide-react";
import { useState, type ReactNode } from "react";
import { api } from "../lib/api";
import { errorText } from "../lib/errors";
import { t } from "../lib/i18n";
import type { Config } from "../lib/types";
import { Alert, Button } from "./ui";

const ORDER = ["ios", "mac", "windows", "android", "linux"] as const;

function label(k: (typeof ORDER)[number]): { name: string; icon: ReactNode } {
  switch (k) {
    case "ios":
      return { name: t("iPhone and iPad"), icon: <Smartphone aria-hidden="true" /> };
    case "mac":
      return { name: t("Mac"), icon: <Laptop aria-hidden="true" /> };
    case "windows":
      return { name: t("Windows"), icon: <Monitor aria-hidden="true" /> };
    case "android":
      return { name: t("Android"), icon: <TabletSmartphone aria-hidden="true" /> };
    case "linux":
      return { name: t("Linux"), icon: <Terminal aria-hidden="true" /> };
  }
}

export function Downloads({ config }: { config: Config }) {
  const links = ORDER.filter((k) => config.downloads?.[k]);
  if (!links.length) return null;
  return (
    <ul className="downloads">
      {links.map((k) => {
        const l = label(k);
        return (
          <li key={k}>
            <a className="download" href={config.downloads[k]} target="_blank" rel="noopener noreferrer">
              {l.icon}
              <span>{l.name}</span>
              <ExternalLink className="download-ext" aria-hidden="true" />
              <span className="sr-only">{t("(opens in a new tab)")}</span>
            </a>
          </li>
        );
      })}
    </ul>
  );
}

/** "Open the web app": the service hands out a sign-in link for this account's Hub. */
export function OpenWebApp({ variant = "primary", disabled }: { variant?: "primary" | "default"; disabled?: boolean }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  return (
    <>
      <Button
        variant={variant}
        busy={busy}
        disabled={disabled}
        onClick={async () => {
          setBusy(true);
          setError(null);
          try {
            const { url } = await api.get<{ url: string }>("/api/app/webapp");
            window.location.assign(url);
          } catch (e) {
            setError(errorText(e));
            setBusy(false);
          }
        }}
      >
        {t("Open the web app")}
      </Button>
      {error && <Alert kind="error">{error}</Alert>}
    </>
  );
}
