import { useEffect, useState, type FormEvent } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";
import { useLoad } from "../app/hooks";
import { useFree, useSession, useSignedIn } from "../app/session";
import { actionError, useStepUp } from "../app/stepup";
import { AuthLayout, BootScreen, LoadError } from "../components/layout";
import { Alert, Badge, Button, Dialog, Field, Loading, PageHeader, Section, Spinner } from "../components/ui";
import { api } from "../lib/api";
import { errorText } from "../lib/errors";
import { date } from "../lib/format";
import { t } from "../lib/i18n";
import type { Family, FamilyMember, InviteInfo, Session } from "../lib/types";

export function FamilyPage() {
  const { hub, subscription: sub, account } = useSignedIn();
  const { signOut } = useSession();
  const stepUp = useStepUp();
  const navigate = useNavigate();
  const owner = hub?.role === "owner";
  const family = useLoad(() => api.get<Family>("/api/family"), []);
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [removing, setRemoving] = useState<FamilyMember | null>(null);
  const [leaving, setLeaving] = useState(false);
  const { refresh } = useSession();
  const free = useFree();

  if (free && sub?.plan !== "family" && hub?.role !== "member") return <Navigate to="/" replace />;
  if (sub?.plan !== "family" && hub?.role !== "member") {
    return (
      <>
        <PageHeader title={t("Family")} />
        <Section title={t("Postern+ Family")} description={t("Share Postern+ with up to 5 more people. Everyone gets their own private account on your Hub.")}>
          <Link className="btn btn-primary" to="/plan">
            {t("Switch to Postern+ Family")}
          </Link>
        </Section>
      </>
    );
  }

  const act = async (key: string, fn: () => Promise<void>) => {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      await fn();
    } catch (e) {
      const text = actionError(e);
      if (text) setError(text);
    } finally {
      setBusy(null);
    }
  };

  const invite = (e: FormEvent) => {
    e.preventDefault();
    void act("invite", async () => {
      await api.post("/api/family/invites", { email: email.trim() });
      setNotice(t("Invite sent to {email}. It's valid for 7 days.", { email: email.trim() }));
      setEmail("");
      family.reload();
      void refresh();
    });
  };

  const data = family.data;
  const used = data ? data.members.length + data.invites.length : 0;
  const full = !!data && used >= data.seats;

  return (
    <>
      <PageHeader title={t("Family")} description={owner ? t("Everyone you invite gets their own private account on your Hub. You can't see their mail, and they can't see yours.") : free ? t("You share this Hub. Your mail and settings are private to you.") : t("You're a member of a Postern+ Family plan. Your mail and settings are private to you.")} />
      {error && !removing && !leaving && <Alert kind="error">{error}</Alert>}
      {notice && <Alert kind="success">{notice}</Alert>}

      {family.loading && !data ? (
        <Loading />
      ) : family.error ? (
        <LoadError error={errorText(family.error)} retry={family.reload} />
      ) : data ? (
        <>
          <Section title={t("People")} description={t("{used} of {max} places used", { used, max: data.seats })}>
            <ul className="list">
              {data.members.map((m) => (
                <li key={m.accountId} className="list-row">
                  <div className="list-main">
                    <span className="list-title">
                      {m.name || m.email} {m.role === "owner" && <Badge>{t("Owner")}</Badge>} {m.email === account.email && <Badge tone="accent">{t("You")}</Badge>}
                    </span>
                    <span className="list-sub">
                      {m.email} · {t("Joined {date}", { date: date(m.joinedAt) })}
                    </span>
                  </div>
                  {owner && m.role !== "owner" && (
                    <Button size="sm" variant="ghost" onClick={() => (setError(null), setRemoving(m))}>
                      {t("Remove")}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          </Section>

          {owner && (
            <Section title={t("Invites")} description={t("Invites expire after 7 days.")}>
              {data.invites.length > 0 && (
                <ul className="list">
                  {data.invites.map((i) => (
                    <li key={i.id} className="list-row">
                      <div className="list-main">
                        <span className="list-title">{i.email}</span>
                        <span className="list-sub">{t("Expires {date}", { date: date(i.expiresAt) })}</span>
                      </div>
                      <Button
                        size="sm"
                        variant="ghost"
                        busy={busy === `revoke-${i.id}`}
                        onClick={() =>
                          act(`revoke-${i.id}`, async () => {
                            await api.del(`/api/family/invites/${encodeURIComponent(i.id)}`);
                            setNotice(t("Invite for {email} cancelled.", { email: i.email }));
                            family.reload();
                          })
                        }
                      >
                        {t("Cancel invite")}
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
              {full ? (
                <p className="muted">{free ? t("Your Hub is full. Remove someone or cancel an invite to invite someone else.") : t("Your family plan is full. Remove a member or cancel an invite to invite someone else.")}</p>
              ) : (
                <form className="inline-form" onSubmit={invite}>
                  <Field label={t("Invite by email")}>
                    {(id) => <input id={id} className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="off" required placeholder={t("name@example.com")} />}
                  </Field>
                  <Button type="submit" variant="primary" busy={busy === "invite"}>
                    {t("Send invite")}
                  </Button>
                </form>
              )}
            </Section>
          )}

          {!owner && (
            <Section title={free ? t("Leave this shared Hub") : t("Leave this family plan")} description={free ? t("Your user on the shared Hub and its data are deleted. You keep your Postern+ account.") : t("Your account on the family Hub and its data are deleted. You keep your Postern+ account and can start your own plan.")}>
              <Button variant="danger" onClick={() => (setError(null), setLeaving(true))}>
                {free ? t("Leave shared Hub") : t("Leave family plan")}
              </Button>
            </Section>
          )}
        </>
      ) : null}

      <Dialog open={!!removing} onClose={() => setRemoving(null)} title={t("Remove {name}?", { name: removing?.name || removing?.email || "" })}>
        <div className="stack">
          {error && <Alert kind="error">{error}</Alert>}
          <p>{t("Their account on your Hub and all of its data are deleted. They keep a Postern+ account without a Hub and get an email about it.")}</p>
          <div className="dialog-actions">
            <Button onClick={() => setRemoving(null)}>{t("Cancel")}</Button>
            <Button
              variant="danger"
              busy={busy === "remove"}
              onClick={() =>
                act("remove", async () => {
                  const m = removing!;
                  await stepUp((cred) => api.del(`/api/family/members/${encodeURIComponent(m.accountId)}`, cred));
                  setRemoving(null);
                  setNotice(t("{name} was removed.", { name: m.name || m.email }));
                  family.reload();
                  void refresh();
                })
              }
            >
              {t("Remove")}
            </Button>
          </div>
        </div>
      </Dialog>

      <Dialog open={leaving} onClose={() => setLeaving(false)} title={free ? t("Leave the shared Hub?") : t("Leave the family plan?")}>
        <div className="stack">
          {error && <Alert kind="error">{error}</Alert>}
          <p>{free ? t("Your user on the shared Hub, your mailbox connections and settings there are deleted. Export your data first if you want to keep it.") : t("Your account on the family Hub, your mailbox connections and settings there are deleted. Export your data first if you want to keep it.")}</p>
          <div className="dialog-actions">
            <Button onClick={() => setLeaving(false)}>{t("Cancel")}</Button>
            <Button
              variant="danger"
              busy={busy === "leave"}
              onClick={() =>
                act("leave", async () => {
                  await stepUp((cred) => api.post("/api/family/leave", cred));
                  setLeaving(false);
                  const s = await refresh().catch(() => null);
                  if (!s) {
                    await signOut();
                    navigate("/signin", { replace: true });
                  } else navigate("/", { replace: true });
                })
              }
            >
              {t("Leave")}
            </Button>
          </div>
        </div>
      </Dialog>
    </>
  );
}

/** /family/join?token=…: accept an invite with the signed-in account, or sign up / sign in first. */
export function FamilyJoinPage() {
  const { session, setSession, signOut } = useSession();
  const free = useFree();
  const [params] = useSearchParams();
  const token = params.get("token") ?? "";
  const navigate = useNavigate();
  const [info, setInfo] = useState<InviteInfo | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!token) return;
    api
      .get<InviteInfo>(`/api/family/invite?token=${encodeURIComponent(token)}`)
      .then(setInfo)
      .catch((e) => setLoadError(errorText(e)));
  }, [token]);

  if (session === undefined) return <BootScreen />;
  const here = `/family/join?token=${encodeURIComponent(token)}`;
  if (!token || loadError || (info && !info.valid)) {
    return (
      <AuthLayout title={t("This invite isn't valid anymore")} subtitle={loadError ?? t("Invites expire after 7 days. Ask the person who invited you for a new one.")}>
        <Link className="btn btn-block" to="/">
          {t("Go to Postern+")}
        </Link>
      </AuthLayout>
    );
  }
  if (!info) {
    return (
      <AuthLayout title={free ? t("Join Postern+") : t("Join Postern+ Family")}>
        <Spinner label={t("Loading the invite")} />
      </AuthLayout>
    );
  }
  if (!session) {
    return <Navigate to={info.accountExists ? `/signin?email=${encodeURIComponent(info.email)}&next=${encodeURIComponent(here)}` : `/signup?invite=${encodeURIComponent(token)}`} replace />;
  }
  if (session.account.email.toLowerCase() !== info.email.toLowerCase()) {
    return (
      <AuthLayout title={t("This invite is for another address")} subtitle={t("{owner} invited {email}, but you're signed in as {current}.", { owner: info.ownerName, email: info.email, current: session.account.email })}>
        <Button
          variant="primary"
          block
          onClick={async () => {
            await signOut();
            navigate(`/signin?email=${encodeURIComponent(info.email)}&next=${encodeURIComponent(here)}`, { replace: true });
          }}
        >
          {t("Sign in as {email}", { email: info.email })}
        </Button>
      </AuthLayout>
    );
  }
  if (session.hub) {
    return (
      <AuthLayout title={t("You already have a Hub")} subtitle={free ? t("To join {owner}'s Hub, first delete your own Hub or leave the one you share.", { owner: info.ownerName }) : t("To join {owner}'s family plan, first delete your own Postern+ plan or leave your current family plan.", { owner: info.ownerName })}>
        <Link className="btn btn-block" to="/">
          {t("Go to your account")}
        </Link>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title={free ? t("Join {owner}'s Hub", { owner: info.ownerName }) : t("Join {owner}'s family plan", { owner: info.ownerName })} subtitle={t("You get your own private account on their Hub. They can't read your mail, and you can't read theirs.")}>
      {error && <Alert kind="error">{error}</Alert>}
      <Button
        variant="primary"
        block
        busy={busy}
        onClick={async () => {
          setBusy(true);
          setError(null);
          try {
            const s = await api.post<Session>("/api/family/invite/accept", { token });
            setSession(s);
            navigate(s.needs.length ? "/signup" : "/", { replace: true });
          } catch (e) {
            setError(errorText(e));
            setBusy(false);
          }
        }}
      >
        {t("Join")}
      </Button>
    </AuthLayout>
  );
}
