import { Laptop, Monitor, Smartphone, TabletSmartphone, Globe } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { useSession } from "../app/session";
import { AuthLayout, BootScreen } from "../components/layout";
import { Alert, Button } from "../components/ui";
import { api } from "../lib/api";
import { cancelUrl, connectBody, parseConnect, type ConnectClient, type ConnectProblem } from "../lib/connect";
import { errorText } from "../lib/errors";
import { getLang, setLang, t } from "../lib/i18n";

function clientName(c: ConnectClient): string {
  switch (c) {
    case "ios":
      return t("Postern for iPhone and iPad");
    case "mac":
      return t("Postern for Mac");
    case "windows":
      return t("Postern for Windows");
    case "android":
      return t("Postern for Android");
    case "desktop":
      return t("Postern for desktop");
    case "web":
      return t("the Postern web app");
  }
}

function ClientIcon({ client }: { client: ConnectClient }) {
  if (client === "ios") return <Smartphone aria-hidden="true" />;
  if (client === "android") return <TabletSmartphone aria-hidden="true" />;
  if (client === "windows") return <Monitor aria-hidden="true" />;
  if (client === "web") return <Globe aria-hidden="true" />;
  return <Laptop aria-hidden="true" />;
}

function problemText(p: ConnectProblem): string {
  switch (p) {
    case "redirect_uri":
      return t("The app didn't say where to return to.");
    case "state":
      return t("The request from the app is incomplete.");
    case "client":
      return t("The app isn't one Postern+ knows.");
    case "code_challenge":
      return t("The app's security code is missing or malformed.");
    case "public_key":
      return t("The app's device key is malformed.");
  }
}

/**
 * /app/connect: an app's "Continue with Postern+" opens this in the browser. Sign in (or up) if
 * needed, confirm the device, then the Hub finishes the sign-in and sends the browser back to the app.
 */
export function AppConnectPage() {
  const { session } = useSession();
  const loc = useLocation();
  const navigate = useNavigate();
  const parsed = useMemo(() => parseConnect(loc.search), [loc.search]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const here = loc.pathname + loc.search;

  useEffect(() => {
    if (parsed.ok && parsed.params.lang && parsed.params.lang !== getLang()) setLang(parsed.params.lang);
  }, [parsed]);

  // An account that hasn't finished setting up does that first, then comes back here.
  useEffect(() => {
    if (parsed.ok && session && session.needs.length > 0) navigate(`/signup?next=${encodeURIComponent(here)}`, { replace: true });
  }, [parsed, session, navigate, here]);

  if (!parsed.ok) {
    return (
      <AuthLayout title={t("This sign-in link doesn't work")} subtitle={problemText(parsed.problem)}>
        <p className="muted">{t("Go back to the app and choose “Continue with Postern+” again. If it keeps happening, update the app.")}</p>
        {parsed.cancelUrl && (
          <a className="btn btn-primary btn-block" href={parsed.cancelUrl}>
            {t("Back to the app")}
          </a>
        )}
      </AuthLayout>
    );
  }
  const p = parsed.params;
  const device = p.device || t("this device");

  if (session === undefined) return <BootScreen />;

  const cancelHref = cancelUrl(p.redirectUri, p.state);
  const cancel = () => window.location.assign(cancelHref);

  if (!session) {
    return (
      <AuthLayout title={t("Sign in to continue")} subtitle={t("{app} on {device} wants to use your Postern+ account.", { app: clientName(p.client), device })}>
        <div className="connect-device">
          <ClientIcon client={p.client} />
          <span>{device}</span>
        </div>
        <Link className="btn btn-primary btn-block" to={`/signin?next=${encodeURIComponent(here)}`}>
          {t("Sign in")}
        </Link>
        <Link className="btn btn-block" to={`/signup?next=${encodeURIComponent(here)}`}>
          {t("Create an account")}
        </Link>
        <button type="button" className="link-btn center" onClick={cancel}>
          {t("Cancel and go back to the app")}
        </button>
      </AuthLayout>
    );
  }
  if (session.needs.length > 0) return <BootScreen />;

  if (!session.hub || session.hub.status !== "running") {
    return (
      <AuthLayout title={t("Your Hub isn't ready")} subtitle={session.hub ? t("Your Hub is starting or stopped. Try again in a minute.") : t("Your account doesn't have a Hub yet.")}>
        <Button variant="primary" block onClick={() => window.location.reload()}>
          {t("Try again")}
        </Button>
        <button type="button" className="link-btn center" onClick={cancel}>
          {t("Cancel and go back to the app")}
        </button>
      </AuthLayout>
    );
  }

  return (
    <AuthLayout title={t("Open Postern on {device}?", { device })} subtitle={t("{app} signs in as {email}. It will ask for your encryption password if this browser doesn't have it yet.", { app: clientName(p.client), email: session.account.email })}>
      <div className="connect-device">
        <ClientIcon client={p.client} />
        <span>{device}</span>
      </div>
      {error && <Alert kind="error">{error}</Alert>}
      <Button
        variant="primary"
        block
        busy={busy}
        onClick={async () => {
          setBusy(true);
          setError(null);
          try {
            const { url } = await api.post<{ url: string }>("/api/app/connect", connectBody(p));
            window.location.assign(url);
          } catch (e) {
            setError(errorText(e));
            setBusy(false);
          }
        }}
      >
        {t("Continue")}
      </Button>
      <Button block onClick={cancel} disabled={busy}>
        {t("Cancel")}
      </Button>
      <p className="fine-print">{t("Only continue if you started this on your own device just now.")}</p>
    </AuthLayout>
  );
}
