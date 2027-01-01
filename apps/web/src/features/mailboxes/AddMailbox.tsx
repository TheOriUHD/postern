import { ApiError, domainOf, isHubUnreachableError, isValidEmail } from "@postern/core";
import type { AuthMethod, DeviceFlowStart, DiscoverResult, ID, Mailbox, ServerConfig } from "@postern/protocol";
import { ArrowLeft, Check, ChevronDown, ChevronRight, Copy, ExternalLink, Globe, KeyRound, ShieldCheck, TriangleAlert } from "lucide-react";
import { useEffect, useState, type MouseEvent } from "react";
import { Link } from "react-router";
import { isDemo, openExternal, providerSignInInBrowser } from "../../app/client";
import { useCollection, useEntity, useHubOffline, useSingleton } from "../../app/hooks";
import { useEngine, useMC } from "../../app/session";
import { ui } from "../../app/ui";
import { cx, Dialog, Spinner } from "../../components/ui";
import { copyWithToast } from "../../lib/clipboard";
import { apiSentence, errorText as plainError, serverSentence } from "../../lib/errors";
import { GOOGLE_NEEDS_HUB } from "../../lib/hubStatus";
import { N_, t } from "../../lib/i18n";
import { BrandSignInButton, GoogleLogo, MicrosoftLogo, ProviderMark, providerInfo, ProviderTiles, type ProviderPick } from "./providers";

const ICLOUD_GUIDE = "https://docs.posternmail.app/providers/icloud/";

/** The provider's guide; Hubs before 0.11.2 name none, not even for iCloud. */
const guideOf = (d: DiscoverResult) => d.guideUrl ?? (d.providerLabel === "iCloud" ? ICLOUD_GUIDE : undefined);

type Step =
  | { kind: "email" }
  | { kind: "method"; d: DiscoverResult }
  | { kind: "password"; d: DiscoverResult }
  | { kind: "token"; d: DiscoverResult }
  | { kind: "device"; d: DiscoverResult; flow: DeviceFlowStart }
  /** Engine mode: Google sign-in runs in the system browser; the mailbox arrives via sync. */
  | { kind: "browser"; d: DiscoverResult; known: ID[] }
  | { kind: "done"; mailboxId: ID };

const METHOD_LABEL: Record<AuthMethod, string> = {
  oauth: N_("Sign in with Google"),
  oauth_device: N_("Sign in with Microsoft"),
  password: N_("Use a password"),
  token: N_("Use an API token"),
};

function methodLabel(d: DiscoverResult, m: AuthMethod): string {
  if (d.provider === "microsoft") {
    if (m === "oauth") return N_("Sign in with Microsoft");
    if (m === "oauth_device" && d.authMethods.includes("oauth")) return N_("Sign in with Microsoft using a code");
  }
  return METHOD_LABEL[m];
}

function errorText(e: unknown, isAdmin: boolean): { title: string; body: string; admin?: boolean } {
  if (isHubUnreachableError(e)) return { title: t("Your Hub can't be reached"), body: t("This step needs your Hub. Mail keeps working on this device. Try again once it's back.") };
  if (e instanceof ApiError) {
    if (e.code === "auth_failed") return { title: t("The sign-in was rejected"), body: apiSentence(e) ?? t("Check the password. Many providers need an app password when two-step verification is on.") };
    if (e.code === "provider_error") return { title: t("Couldn't connect to the mail server"), body: apiSentence(e) ?? t("Check the server settings below and try again.") };
    if (e.code === "not_configured")
      return { title: t("This way of signing in isn't set up on your Hub"), body: isAdmin ? t("Add the Google or Microsoft app details in Settings → Admin, then try again.") : t("Ask the admin of your Hub to set it up, or use an app password instead."), admin: isAdmin };
  }
  return { title: t("That didn't work"), body: plainError(e) };
}

function ServerFields({ label, value, onChange }: { label: string; value: ServerConfig; onChange: (v: ServerConfig) => void }) {
  return (
    <fieldset className="server-fields">
      <legend className="label">{label}</legend>
      <input className="input input-sm" value={value.host} onChange={(e) => onChange({ ...value, host: e.target.value })} aria-label={t("{label} host", { label })} placeholder="imap.example.com" />
      <input className="input input-sm" type="number" value={value.port} onChange={(e) => onChange({ ...value, port: Number(e.target.value) })} aria-label={t("{label} port", { label })} style={{ width: 90 }} />
      <select className="select select-sm" value={value.security} onChange={(e) => onChange({ ...value, security: e.target.value as ServerConfig["security"] })} aria-label={t("{label} security", { label })} style={{ width: 120 }}>
        <option value="tls">TLS</option>
        <option value="starttls">STARTTLS</option>
        <option value="none">{t("None")}</option>
      </select>
    </fieldset>
  );
}

function SyncProgress({ mailboxId }: { mailboxId: ID }) {
  const mb = useEntity("mailbox", mailboxId) as Mailbox | undefined;
  const pct = Math.round((mb?.backfill.progress ?? 0) * 100);
  const done = mb?.backfill.done || mb?.status === "live";
  return (
    <div className="added">
      <div className="added-icon">
        <Check />
      </div>
      <div className="added-title display">{t("{email} is connected", { email: mb?.email ?? "" })}</div>
      <p className="hint">{done ? t("All caught up. New mail arrives here and on your other devices.") : t("Your mail is downloading. You can start now; older messages keep arriving.")}</p>
      <div className="progress" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
        <span style={{ width: `${done ? 100 : pct}%`, background: mb?.color }} />
      </div>
      <div className="hint tabular">{done ? t("Up to date") : t("{pct}% downloaded", { pct })}</div>
    </div>
  );
}

/** Links that must open in the system browser when this app can't navigate to provider pages itself (desktop). */
function externalClick(engine: boolean, url: string) {
  return (e: MouseEvent<HTMLAnchorElement>) => {
    if (!engine) return;
    e.preventDefault();
    openExternal(url);
  };
}

export function AddMailboxDialog() {
  const open = ui.useStore((s) => s.addMailboxOpen);
  const startEmail = ui.useStore((s) => s.addMailboxEmail);
  const startProvider = ui.useStore((s) => s.addMailboxProvider);
  const mc = useMC();
  const engine = useEngine();
  const hubOffline = useHubOffline();
  const mailboxes = useCollection("mailbox");
  const user = useSingleton("user");
  const isAdmin = user?.role === "admin";
  const [step, setStep] = useState<Step>({ kind: "email" });
  /** Picked on the first screen; null shows the provider tiles. */
  const [provider, setProvider] = useState<ProviderPick | null>(null);
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ReturnType<typeof errorText> | null>(null);
  const [password, setPassword] = useState("");
  const [token, setToken] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [username, setUsername] = useState("");
  const [advanced, setAdvanced] = useState(false);
  const [imap, setImap] = useState<ServerConfig>({ host: "", port: 993, security: "tls" });
  const [smtp, setSmtp] = useState<ServerConfig>({ host: "", port: 587, security: "starttls" });
  const [sessionUrl, setSessionUrl] = useState("");
  const [deviceStatus, setDeviceStatus] = useState<string | null>(null);

  const reset = () => {
    setStep({ kind: "email" });
    setErr(null);
    setPassword("");
    setToken("");
    setBusy(false);
    setAdvanced(false);
    setDeviceStatus(null);
  };
  // Like reset, but also forgets the address: used for "Add another" and when
  // the dialog closes (Back keeps the typed address so it can be corrected).
  const startOver = () => {
    reset();
    setProvider(null);
    setEmail("");
    setDisplayName("");
    setUsername("");
  };
  const close = (o: boolean) => {
    if (!o) {
      ui.set({ addMailboxOpen: false, addMailboxEmail: null, addMailboxProvider: null });
      setTimeout(startOver, 200);
    }
  };

  /** Looks the address up. `prefer` goes straight to the first of those sign-in methods the provider offers. */
  const discover = async (address: string = email, prefer: readonly AuthMethod[] = []) => {
    const addr = address.trim();
    if (!isValidEmail(addr)) {
      setErr({ title: t("Enter a full email address"), body: t("For example name@example.com.") });
      return;
    }
    setBusy(true);
    setErr(null);
    try {
      const d = await mc.api.mailboxes.discover(addr);
      if (d.imap) setImap(d.imap);
      if (d.smtp) setSmtp(d.smtp);
      setUsername(d.usernameHint ?? d.email);
      setSessionUrl(d.jmapSessionUrl ?? "");
      const preferred = prefer.find((m) => d.authMethods.includes(m));
      if (preferred) void choose(d, preferred);
      else if (d.authMethods.length === 1) void choose(d, d.authMethods[0]!);
      else setStep({ kind: "method", d });
    } catch (e) {
      if (engine && isHubUnreachableError(e)) offlineManual(addr);
      else setErr(errorText(e, isAdmin));
    } finally {
      setBusy(false);
    }
  };

  // Opened to reconnect a Microsoft mailbox: the address is known, so go straight to the sign-in code.
  useEffect(() => {
    if (!open || !startEmail) return;
    ui.set({ addMailboxEmail: null });
    setEmail(startEmail);
    setProvider("microsoft");
    void discover(startEmail, ["oauth_device"]);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, startEmail]);

  // Opened from the welcome screen with a provider already picked.
  useEffect(() => {
    if (!open || !startProvider) return;
    ui.set({ addMailboxProvider: null });
    setProvider(startProvider);
  }, [open, startProvider]);

  /**
   * Engine mode, Hub away: the server lookup needs the Hub, but a password mailbox can still be
   * added on this device (the engine verifies it and syncs the credentials to the Hub later).
   */
  const offlineManual = (address: string) => {
    const domain = domainOf(address);
    if (/^(gmail|googlemail)\.com$/.test(domain)) {
      setErr({ title: t("Your Hub can't be reached"), body: `${t(GOOGLE_NEEDS_HUB)}.` });
      return;
    }
    setImap({ host: `imap.${domain}`, port: 993, security: "tls" });
    setSmtp({ host: `smtp.${domain}`, port: 587, security: "starttls" });
    setUsername(address);
    setAdvanced(true);
    setStep({
      kind: "password",
      d: {
        email: address,
        provider: "imap",
        providerLabel: domain,
        authMethods: ["password"],
        help: t("Your Hub can't be reached, so the server settings couldn't be looked up. Check them below. This device connects to the mail server itself and passes the sign-in on to your Hub later."),
      },
    });
  };

  const choose = async (d: DiscoverResult, m: AuthMethod) => {
    setErr(null);
    if (m === "password") return setStep({ kind: "password", d });
    if (m === "token") return setStep({ kind: "token", d });
    if (m === "oauth" && hubOffline) return setErr({ title: t("Your Hub can't be reached"), body: `${t(GOOGLE_NEEDS_HUB)}.` });
    setBusy(true);
    try {
      if (m === "oauth") {
        // The desktop app (and any device that gets its mail itself) can't leave for Google's page:
        // the sign-in runs in the system browser and returns to the Hub's own web app there.
        const inBrowser = providerSignInInBrowser(engine);
        const r = await mc.api.mailboxes.oauthStart({ provider: d.provider === "microsoft" ? "microsoft" : "gmail", loginHint: d.email, returnTo: inBrowser ? "/settings/mailboxes" : location.pathname });
        if (isDemo && !inBrowser) {
          const added = new URL(r.authUrl, location.origin).searchParams.get("mailboxAdded");
          if (added) setStep({ kind: "done", mailboxId: added });
        } else if (inBrowser) {
          setStep({ kind: "browser", d, known: [...mc.store.all("mailbox").keys()] });
          if (isDemo) {
            // The demo has no browser round-trip: pretend it finished.
            const added = new URL(r.authUrl, location.origin).searchParams.get("mailboxAdded");
            if (added) setTimeout(() => setStep({ kind: "done", mailboxId: added }), 1200);
          } else openExternal(r.authUrl);
        } else location.assign(r.authUrl);
      } else if (m === "oauth_device") {
        const flow = await mc.api.mailboxes.deviceStart({ provider: "microsoft", loginHint: d.email });
        setStep({ kind: "device", d, flow });
      }
    } catch (e) {
      setErr(errorText(e, isAdmin));
    } finally {
      setBusy(false);
    }
  };

  // Google in the system browser: the new mailbox shows up through sync once the sign-in is done there.
  useEffect(() => {
    if (step.kind !== "browser") return;
    const email = step.d.email.toLowerCase();
    const added = [...mailboxes.values()].find((mb) => !step.known.includes(mb.id) && mb.email.toLowerCase() === email);
    if (added) setStep({ kind: "done", mailboxId: added.id });
  }, [step, mailboxes]);

  // Poll the Microsoft device flow.
  useEffect(() => {
    if (step.kind !== "device") return;
    let stop = false;
    const tick = async () => {
      if (stop) return;
      try {
        const s = await mc.api.mailboxes.deviceStatus(step.flow.flowId);
        if (stop) return;
        if (s.status === "complete" && s.mailbox) {
          mc.store.upsert("mailbox", s.mailbox);
          setStep({ kind: "done", mailboxId: s.mailbox.id });
          return;
        }
        if (s.status === "expired") {
          setDeviceStatus(t("The code expired. Start again to get a new one."));
          return;
        }
        if (s.status === "error") {
          setDeviceStatus(serverSentence(s.message) ?? t("Microsoft didn't allow access. Start again to get a new code."));
          return;
        }
      } catch {
        /* keep polling */
      }
      setTimeout(tick, Math.max(2, step.flow.interval) * 1000);
    };
    const timer = setTimeout(tick, Math.max(2, step.flow.interval) * 1000);
    return () => {
      stop = true;
      clearTimeout(timer);
    };
  }, [step, mc]);

  const submitPassword = async (d: DiscoverResult) => {
    setBusy(true);
    setErr(null);
    try {
      const mb = await mc.api.mailboxes.add({ kind: "password", email: d.email, displayName: displayName || undefined, username: username || undefined, password, imap, smtp });
      mc.store.upsert("mailbox", mb);
      setStep({ kind: "done", mailboxId: mb.id });
    } catch (e) {
      setErr(errorText(e, isAdmin));
      if (e instanceof ApiError && e.code === "provider_error") setAdvanced(true);
    } finally {
      setBusy(false);
    }
  };

  const submitToken = async (d: DiscoverResult) => {
    setBusy(true);
    setErr(null);
    try {
      const mb = await mc.api.mailboxes.add({ kind: "jmap", email: d.email, displayName: displayName || undefined, sessionUrl, token });
      mc.store.upsert("mailbox", mb);
      setStep({ kind: "done", mailboxId: mb.id });
    } catch (e) {
      setErr(errorText(e, isAdmin));
    } finally {
      setBusy(false);
    }
  };

  const info = provider ? providerInfo(provider) : null;

  const back = step.kind !== "email" && step.kind !== "done" && (
    <button type="button" className="btn btn-ghost btn-sm" onClick={() => (step.kind === "method" ? reset() : "d" in step ? setStep(step.d.authMethods.length > 1 ? { kind: "method", d: step.d } : { kind: "email" }) : reset())}>
      <ArrowLeft /> {t("Back")}
    </button>
  );

  const title =
    step.kind === "email"
      ? info && provider !== "other"
        ? t("Connect {provider}", { provider: info.name })
        : t("Add a mailbox")
      : step.kind === "done"
        ? t("Mailbox added")
        : t("Connect {provider}", { provider: "d" in step ? step.d.providerLabel : "" });

  return (
    <Dialog
      open={open}
      onOpenChange={close}
      // A stray click outside must not throw away what was typed or abandon a sign-in that is under way.
      outsideClose={step.kind === "email" && !email}
      title={title}
      description={step.kind === "email" && !provider ? t("Where does your mail live? You can add more mailboxes later.") : undefined}
    >
      {err && (
        <div className="banner banner-danger" role="alert">
          <TriangleAlert />
          <div className="banner-body">
            <strong>{err.title}.</strong> {err.body}
            {err.admin && (
              <div className="banner-actions">
                <Link to="/settings/admin" className="btn btn-sm" onClick={() => close(false)}>
                  {t("Open provider settings")}
                </Link>
              </div>
            )}
          </div>
        </div>
      )}

      {step.kind === "email" && !provider && <ProviderTiles onPick={setProvider} />}

      {step.kind === "email" && info && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            void discover(email, info.prefer);
          }}
        >
          <div className="field">
            <label htmlFor="mb-email" className="field-label-with-mark">
              <ProviderMark provider={info.id} size={16} /> {t(info.field)}
            </label>
            <input id="mb-email" className="input" type="email" autoFocus value={email} onChange={(e) => setEmail(e.target.value)} placeholder={info.placeholder} autoComplete="email" />
          </div>
          <div className="row-between">
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={() => {
                setErr(null);
                setProvider(null);
              }}
            >
              <ArrowLeft /> {t("Back")}
            </button>
            {provider === "google" || provider === "microsoft" ? (
              <BrandSignInButton type="submit" brand={provider} disabled={busy || !email}>
                {busy ? <Spinner size={14} /> : null} {provider === "google" ? t("Sign in with Google") : t("Sign in with Microsoft")}
              </BrandSignInButton>
            ) : (
              <button type="submit" className="btn btn-primary" disabled={busy || !email}>
                {busy ? <Spinner size={14} /> : null} {t("Continue")}
              </button>
            )}
          </div>
        </form>
      )}

      {step.kind === "method" && (
        <div className="stack">
          {step.d.help && <p className="hint">{step.d.help}</p>}
          <div className="method-list" aria-busy={busy}>
            {step.d.authMethods.map((m, i) => {
              // Google's sign-in redirects back to the Hub, so it can't finish while the Hub is away.
              const needsHub = m === "oauth" && hubOffline;
              return (
                <button key={m} type="button" className={cx("method", i === 0 && !needsHub && "is-recommended")} onClick={() => void choose(step.d, m)} disabled={busy || needsHub}>
                  {m === "password" || m === "token" ? <KeyRound /> : step.d.provider === "microsoft" ? <MicrosoftLogo /> : step.d.provider === "gmail" || m === "oauth" ? <GoogleLogo /> : <ShieldCheck />}
                  <span className="method-text">
                    <span className="method-name">{t(methodLabel(step.d, m))}</span>
                    {needsHub ? <span className="method-note">{t(GOOGLE_NEEDS_HUB)}</span> : i === 0 && <span className="method-rec">{t("Recommended")}</span>}
                  </span>
                  <ChevronRight />
                </button>
              );
            })}
          </div>
          <div>{back}</div>
        </div>
      )}

      {step.kind === "device" && (
        <div className="stack device-flow">
          <p>{t("Open Microsoft's sign-in page and enter this code:")}</p>
          <div className="device-code mono" aria-label={t("Code")}>
            {step.flow.userCode}
          </div>
          <div className="row-center">
            <button type="button" className="btn" onClick={() => void copyWithToast(step.flow.userCode, t("Code copied"))}>
              <Copy /> {t("Copy code")}
            </button>
            <a className="btn btn-primary" href={step.flow.verificationUri} target="_blank" rel="noopener noreferrer" onClick={externalClick(providerSignInInBrowser(engine), step.flow.verificationUri)}>
              <ExternalLink /> {t("Open microsoft.com/devicelogin")}
            </a>
          </div>
          <div className="device-wait" aria-live="polite">
            {deviceStatus ? (
              <span className="error-text">{deviceStatus}</span>
            ) : (
              <>
                <Spinner size={14} /> {t("Waiting for you to finish on Microsoft's site…")}
              </>
            )}
          </div>
          <div>{back}</div>
        </div>
      )}

      {step.kind === "browser" && (
        <div className="stack device-flow">
          <Globe className="browser-flow-icon" aria-hidden />
          <p>{t("Finish signing in to {provider} in your browser.", { provider: step.d.providerLabel })}</p>
          <p className="hint">{t("Your Hub keeps the sign-in, and {email} appears here as soon as it's connected.", { email: step.d.email })}</p>
          <div className="device-wait" aria-live="polite">
            <Spinner size={14} /> {t("Waiting for your browser…")}
          </div>
          <div className="row-between">
            {back}
            <button type="button" className="btn btn-ghost" onClick={() => void choose(step.d, "oauth")} disabled={busy || hubOffline} title={hubOffline ? t(GOOGLE_NEEDS_HUB) : undefined}>
              {t("Open the sign-in page again")}
            </button>
          </div>
        </div>
      )}

      {step.kind === "password" && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            void submitPassword(step.d);
          }}
        >
          {step.d.help && (
            <div className="banner">
              <KeyRound />
              <div className="banner-body">
                {step.d.help}
                {(step.d.appPasswordUrl || guideOf(step.d)) && (
                  <div className="banner-actions">
                    {step.d.appPasswordUrl && (
                    <a className="btn btn-sm" href={step.d.appPasswordUrl} target="_blank" rel="noopener noreferrer" onClick={externalClick(providerSignInInBrowser(engine), step.d.appPasswordUrl)}>
                      <ExternalLink /> {t("Create an app password")}
                    </a>
                    )}
                    {guideOf(step.d) && (
                      <a className="btn btn-sm" href={guideOf(step.d)} target="_blank" rel="noopener noreferrer" onClick={externalClick(providerSignInInBrowser(engine), guideOf(step.d)!)}>
                        <ExternalLink /> {t("Step-by-step guide")}
                      </a>
                    )}
                  </div>
                )}
              </div>
            </div>
          )}
          <div className="field">
            <label htmlFor="mb-pass">{step.d.appPasswordUrl ? t("App password") : t("Password")}</label>
            <input id="mb-pass" className="input" type="password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="off" />
          </div>
          <div className="field">
            <label htmlFor="mb-name">{t("Your name on outgoing mail")}</label>
            <input id="mb-name" className="input" value={displayName} onChange={(e) => setDisplayName(e.target.value)} placeholder={user?.name} />
          </div>
          <button type="button" className="link-btn adv-toggle" onClick={() => setAdvanced((a) => !a)} aria-expanded={advanced}>
            {advanced ? <ChevronDown size={14} /> : <ChevronRight size={14} />} {t("Server settings")}
          </button>
          {advanced && (
            <div className="stack adv">
              <div className="field">
                <label htmlFor="mb-user">{t("Username")}</label>
                <input id="mb-user" className="input input-sm" value={username} onChange={(e) => setUsername(e.target.value)} />
              </div>
              <ServerFields label={t("Incoming (IMAP)")} value={imap} onChange={setImap} />
              <ServerFields label={t("Outgoing (SMTP)")} value={smtp} onChange={setSmtp} />
            </div>
          )}
          <div className="row-between">
            {back}
            <button type="submit" className="btn btn-primary" disabled={busy || !password}>
              {busy ? <Spinner size={14} /> : null} {busy ? t("Checking the connection…") : t("Connect")}
            </button>
          </div>
        </form>
      )}

      {step.kind === "token" && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            void submitToken(step.d);
          }}
        >
          {step.d.help && <p className="hint">{step.d.help}</p>}
          {step.d.appPasswordUrl && (
            <a className="btn btn-sm" href={step.d.appPasswordUrl} target="_blank" rel="noopener noreferrer" onClick={externalClick(providerSignInInBrowser(engine), step.d.appPasswordUrl)} style={{ justifySelf: "start" }}>
              <ExternalLink /> {t("Create a token")}
            </a>
          )}
          <div className="field">
            <label htmlFor="mb-token">{t("API token")}</label>
            <input id="mb-token" className="input input-mono" autoFocus value={token} onChange={(e) => setToken(e.target.value)} autoComplete="off" />
          </div>
          <button type="button" className="link-btn adv-toggle" onClick={() => setAdvanced((a) => !a)} aria-expanded={advanced}>
            {advanced ? <ChevronDown size={14} /> : <ChevronRight size={14} />} {t("Server address")}
          </button>
          {advanced && (
            <div className="field">
              <label htmlFor="mb-session">{t("Server address (JMAP session URL)")}</label>
              <input id="mb-session" className="input input-sm" value={sessionUrl} onChange={(e) => setSessionUrl(e.target.value)} />
            </div>
          )}
          <div className="row-between">
            {back}
            <button type="submit" className="btn btn-primary" disabled={busy || !token}>
              {busy ? <Spinner size={14} /> : null} {t("Connect")}
            </button>
          </div>
        </form>
      )}

      {step.kind === "done" && (
        <div className="stack">
          <SyncProgress mailboxId={step.mailboxId} />
          <div className="row-between">
            <button type="button" className="btn btn-ghost" onClick={startOver}>
              {t("Add another")}
            </button>
            <button type="button" className="btn btn-primary" onClick={() => close(false)}>
              {t("Done")}
            </button>
          </div>
        </div>
      )}
    </Dialog>
  );
}
