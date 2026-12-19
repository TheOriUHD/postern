import { RefreshCw, Search } from "lucide-react";
import { useState, type FormEvent, type ReactNode } from "react";
import { Link, NavLink, Navigate, Outlet, useParams } from "react-router";
import { useLoad } from "../app/hooks";
import { useFree, useSignedIn } from "../app/session";
import { AuditList } from "../components/audit";
import { LoadError } from "../components/layout";
import { planName } from "../components/plans";
import { HubStatusBadge, SubStatusBadge } from "../components/status";
import { Alert, Badge, Button, cx, Dialog, Facts, Field, Loading, PageHeader, Section } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { errorText } from "../lib/errors";
import { bytes, count, date, dateTime, money } from "../lib/format";
import { t } from "../lib/i18n";
import type { AuditEntry, BetaCode, FamilyMember, OpsCustomer, OpsCustomerDetail, OpsHub, OpsOverview, Page, Period, PlanId, SubStatus } from "../lib/types";

/** Shown instead of the console when the operator hasn't turned on 2FA. */
function OpsError({ error, retry }: { error: unknown; retry: () => void }) {
  if (ApiError.is(error, "operator_2fa_required")) {
    return (
      <Section title={t("Two-factor authentication needed")} description={t("The operator console shows customer accounts, so it needs two-factor authentication on your own account first.")}>
        <Link className="btn btn-primary" to="/security#two-factor">
          {t("Turn on two-factor authentication")}
        </Link>
      </Section>
    );
  }
  if (ApiError.is(error, "forbidden")) return <Alert kind="error">{t("This account isn't an operator.")}</Alert>;
  return <LoadError error={errorText(error)} retry={retry} />;
}

function useOps<T>(fn: () => Promise<T>, deps: unknown[] = []) {
  return useLoad(fn, deps);
}

export function OpsLayout() {
  const { account } = useSignedIn();
  const free = useFree();
  if (!account.operator) return <Navigate to="/" replace />;
  const tabs: [string, string][] = [
    ["/ops", t("Overview")],
    ["/ops/customers", t("Customers")],
    ["/ops/hubs", t("Hubs")],
    ["/ops/beta", t("Access codes")],
    ["/ops/audit", t("Audit log")],
  ];
  return (
    <>
      <PageHeader title={t("Operator console")} description={free ? t("Accounts and Hubs. Mail data is never shown here.") : t("Accounts, Hubs and billing state. Mail data is never shown here.")} />
      <nav className="tabs" aria-label={t("Operator console")}>
        {tabs.map(([to, label]) => (
          <NavLink key={to} to={to} end={to === "/ops"} className={({ isActive }) => cx("tab", isActive && "is-active")}>
            {label}
          </NavLink>
        ))}
      </nav>
      <Outlet />
    </>
  );
}

export function OpsOverviewPage() {
  const free = useFree();
  const o = useOps(() => api.get<OpsOverview>("/api/ops/overview"));
  if (o.loading && !o.data) return <Loading />;
  if (o.error || !o.data) return <OpsError error={o.error} retry={o.reload} />;
  const d = o.data;
  const stats: [string, number, string?][] = [
    [t("Customers"), d.customers],
    ...(free ? [] : ([[t("In trial"), d.trials], [t("Active"), d.active], [t("Payment due"), d.pastDue, d.pastDue ? "warn" : undefined]] as [string, number, string?][])),
    [t("Read-only"), d.readOnly, d.readOnly ? "warn" : undefined],
    [t("Hubs running"), d.hubs.running],
    [t("Hubs stopped"), d.hubs.stopped],
    [t("Hubs failed"), d.hubs.failed, d.hubs.failed ? "danger" : undefined],
    [t("Access codes"), d.betaCodes],
  ];
  return (
    <>
      <ul className="stats">
        {stats.map(([label, n, tone]) => (
          <li key={label} className={cx("stat", tone && `stat-${tone}`)}>
            <span className="stat-n display tabular">{count(n)}</span>
            <span className="stat-label">{label}</span>
          </li>
        ))}
      </ul>
      <p className="hint">{t("Service version {version}", { version: d.version })}</p>
    </>
  );
}

const STATUSES: SubStatus[] = ["trial", "active", "past_due", "canceled", "read_only", "deleted"];

export function OpsCustomersPage() {
  const { config } = useSignedIn();
  const free = useFree();
  const [q, setQ] = useState("");
  const [status, setStatus] = useState("");
  const [applied, setApplied] = useState({ q: "", status: "" });
  const [pages, setPages] = useState<OpsCustomer[]>([]);
  const [next, setNext] = useState<string | null>(null);
  const [more, setMore] = useState(false);
  const list = useOps(async () => {
    const r = await api.get<Page<OpsCustomer>>(`/api/ops/customers?${new URLSearchParams({ q: applied.q, status: applied.status })}`);
    setPages(r.items);
    setNext(r.next);
    return r;
  }, [applied.q, applied.status]);

  const search = (e: FormEvent) => {
    e.preventDefault();
    setApplied({ q: q.trim(), status });
  };
  const loadMore = async () => {
    if (!next) return;
    setMore(true);
    try {
      const r = await api.get<Page<OpsCustomer>>(`/api/ops/customers?${new URLSearchParams({ q: applied.q, status: applied.status, cursor: next })}`);
      setPages((p) => [...p, ...r.items]);
      setNext(r.next);
    } finally {
      setMore(false);
    }
  };

  return (
    <>
      <form className="inline-form" onSubmit={search} role="search">
        <Field label={t("Search")}>{(id) => <input id={id} className="input" type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("Email, name, account or Hub ID")} />}</Field>
        {!free && (
          <Field label={t("Status")}>
            {(id) => (
              <select id={id} className="select" value={status} onChange={(e) => setStatus(e.target.value)}>
                <option value="">{t("All")}</option>
                {STATUSES.map((s) => (
                  <option key={s} value={s}>
                    {s}
                  </option>
                ))}
              </select>
            )}
          </Field>
        )}
        <Button type="submit" variant="primary">
          <Search aria-hidden="true" />
          {t("Search")}
        </Button>
      </form>
      {list.loading && !list.data ? (
        <Loading />
      ) : list.error ? (
        <OpsError error={list.error} retry={list.reload} />
      ) : !pages.length ? (
        <p className="muted">{t("No customers match.")}</p>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th scope="col">{t("Customer")}</th>
                {!free && <th scope="col">{t("Plan")}</th>}
                <th scope="col">{t("Hub")}</th>
                <th scope="col" className="num">
                  {t("Mailboxes")}
                </th>
                <th scope="col">{t("Last seen")}</th>
              </tr>
            </thead>
            <tbody>
              {pages.map((c) => (
                <tr key={c.accountId}>
                  <td>
                    <Link to={`/ops/customers/${encodeURIComponent(c.accountId)}`}>{c.email}</Link>
                    <span className="cell-sub">
                      {c.name} {c.suspended && <Badge tone="danger">{t("Suspended")}</Badge>}
                    </span>
                  </td>
                  {!free && (
                    <td>
                      {c.plan ? planName(config.plans, c.plan) : "—"} {c.status && <SubStatusBadge status={c.status} />}
                    </td>
                  )}
                  <td>
                    {c.hubId ? <span className="mono">{c.hubId}</span> : "—"} {c.hubStatus && <HubStatusBadge status={c.hubStatus} />}
                  </td>
                  <td className="num tabular">{count(c.mailboxes)}</td>
                  <td>{c.lastSeenAt ? dateTime(c.lastSeenAt) : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {next && (
        <Button onClick={loadMore} busy={more}>
          {t("Load more")}
        </Button>
      )}
    </>
  );
}

export function OpsCustomerPage() {
  const { id = "" } = useParams();
  const { config } = useSignedIn();
  const free = useFree();
  const c = useOps(() => api.get<OpsCustomerDetail>(`/api/ops/customers/${encodeURIComponent(id)}`), [id]);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [suspending, setSuspending] = useState(false);
  const [reason, setReason] = useState("");
  const [editPlan, setEditPlan] = useState(false);

  if (c.loading && !c.data) return <Loading />;
  if (c.error || !c.data) return <OpsError error={c.error} retry={c.reload} />;
  const d = c.data;
  const members: FamilyMember[] = Array.isArray(d.members) ? d.members : [];
  const memberCount = Array.isArray(d.members) ? d.members.length : d.members;

  const act = async (key: string, fn: () => Promise<void>) => {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      await fn();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <>
      <p>
        <Link to="/ops/customers">← {t("All customers")}</Link>
      </p>
      {error && <Alert kind="error">{error}</Alert>}
      {notice && <Alert kind="success">{notice}</Alert>}
      <Section title={d.email} description={d.name} actions={d.suspended ? <Badge tone="danger">{t("Suspended")}</Badge> : undefined}>
        <Facts
          items={[
            [t("Account ID"), <span className="mono">{d.accountId}</span>],
            [t("Created"), dateTime(d.createdAt)],
            ...(free
              ? []
              : ([
                  [t("Plan"), d.plan ? `${planName(config.plans, d.plan)} · ${d.period === "year" ? t("Yearly") : t("Monthly")}` : "—"],
                  [t("Status"), d.status ? <SubStatusBadge status={d.status} /> : "—"],
                ] as [string, React.ReactNode][])),
            [t("Hub"), d.hubId ? <><span className="mono">{d.hubId}</span> <HubStatusBadge status={d.hubStatus} /></> : "—"],
            [t("People"), count(memberCount)],
            [t("Mailboxes"), count(d.mailboxes)],
            [t("Storage"), bytes(d.storageBytes)],
            [t("Last seen"), d.lastSeenAt ? dateTime(d.lastSeenAt) : "—"],
          ]}
        />
        <div className="button-row">
          {d.suspended ? (
            <Button
              busy={busy === "resume"}
              onClick={() =>
                act("resume", async () => {
                  await api.post(`/api/ops/customers/${encodeURIComponent(d.accountId)}/resume`);
                  setNotice(t("Account resumed."));
                  c.reload();
                })
              }
            >
              {t("Resume account")}
            </Button>
          ) : (
            <Button variant="danger" onClick={() => (setReason(""), setSuspending(true))}>
              {t("Suspend account")}
            </Button>
          )}
          {!free && <Button onClick={() => setEditPlan(true)}>{t("Change plan or trial")}</Button>}
          <Button
            busy={busy === "resend"}
            onClick={() =>
              act("resend", async () => {
                await api.post(`/api/ops/customers/${encodeURIComponent(d.accountId)}/resend-verification`);
                setNotice(t("Verification email sent."));
              })
            }
          >
            {t("Resend verification email")}
          </Button>
          {d.hubId && (
            <Button
              busy={busy === "restart"}
              onClick={() =>
                act("restart", async () => {
                  await api.post(`/api/ops/hubs/${encodeURIComponent(d.hubId!)}/restart`);
                  setNotice(t("Hub restart requested."));
                  c.reload();
                })
              }
            >
              <RefreshCw aria-hidden="true" />
              {t("Restart Hub")}
            </Button>
          )}
        </div>
      </Section>

      {config.env === "development" && d.subscriptionId && <DevClock subscriptionId={d.subscriptionId} onDone={(msg) => (setNotice(msg), c.reload())} onError={setError} />}

      {members.length > 0 && (
        <Section title={t("Family members")}>
          <ul className="list">
            {members.map((m) => (
              <li key={m.accountId} className="list-row">
                <div className="list-main">
                  <span className="list-title">
                    <Link to={`/ops/customers/${encodeURIComponent(m.accountId)}`}>{m.email}</Link> {m.role === "owner" && <Badge>{t("Owner")}</Badge>}
                  </span>
                  <span className="list-sub">
                    {m.name} · {t("Joined {date}", { date: date(m.joinedAt) })}
                  </span>
                </div>
              </li>
            ))}
          </ul>
        </Section>
      )}

      {!free && (
        <Section title={t("Invoices")}>
          {d.invoices.length ? (
            <ul className="list">
              {d.invoices.map((i) => (
                <li key={i.id} className="list-row">
                  <div className="list-main">
                    <span className="list-title">
                      <span className="mono">{i.number}</span> · {money(i.total, i.currency)} <Badge tone={i.status === "paid" ? "ok" : i.status === "failed" ? "danger" : "neutral"}>{i.status}</Badge>
                    </span>
                    <span className="list-sub">
                      {date(i.issuedAt)} · {i.description}
                    </span>
                  </div>
                  <a className="btn btn-sm btn-ghost" href={i.htmlUrl} target="_blank" rel="noopener">
                    {t("View")}
                  </a>
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">{t("No invoices yet.")}</p>
          )}
        </Section>
      )}

      <Section title={t("Audit log")}>
        <AuditList entries={d.audit} />
      </Section>

      <Dialog open={suspending} onClose={() => setSuspending(false)} title={t("Suspend {email}?", { email: d.email })}>
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            void act("suspend", async () => {
              await api.post(`/api/ops/customers/${encodeURIComponent(d.accountId)}/suspend`, { reason: reason.trim() });
              setSuspending(false);
              setNotice(t("Account suspended. Its Hub is stopping."));
              c.reload();
            });
          }}
        >
          <p>{t("They can't sign in to Postern+ and their Hub stops. Their data stays until you resume or delete the account.")}</p>
          <Field label={t("Reason (kept in the audit log)")}>{(id) => <textarea id={id} className="textarea" rows={3} value={reason} onChange={(e) => setReason(e.target.value)} required />}</Field>
          <div className="dialog-actions">
            <Button onClick={() => setSuspending(false)}>{t("Cancel")}</Button>
            <Button type="submit" variant="danger" busy={busy === "suspend"} disabled={!reason.trim()}>
              {t("Suspend")}
            </Button>
          </div>
        </form>
      </Dialog>

      <PlanDialog
        open={editPlan}
        customer={d}
        onClose={() => setEditPlan(false)}
        onSaved={() => {
          setEditPlan(false);
          setNotice(t("Plan updated."));
          c.reload();
        }}
      />
    </>
  );
}

function PlanDialog({ open, customer, onClose, onSaved }: { open: boolean; customer: OpsCustomerDetail; onClose: () => void; onSaved: () => void }) {
  const { config } = useSignedIn();
  const [plan, setPlan] = useState<PlanId | "">(customer.plan ?? "");
  const [period, setPeriod] = useState<Period | "">(customer.period ?? "");
  const [status, setStatus] = useState<SubStatus | "">("");
  const [trialEnds, setTrialEnds] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  return (
    <Dialog open={open} onClose={onClose} title={t("Change plan or trial")}>
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          setError(null);
          try {
            const body: Record<string, string> = {};
            if (plan && plan !== customer.plan) body.plan = plan;
            if (period && period !== customer.period) body.period = period;
            if (status) body.status = status;
            if (trialEnds) body.trialEndsAt = new Date(`${trialEnds}T23:59:59Z`).toISOString();
            await api.post(`/api/ops/customers/${encodeURIComponent(customer.accountId)}/plan`, body);
            onSaved();
          } catch (err) {
            setError(errorText(err));
          } finally {
            setBusy(false);
          }
        }}
      >
        {error && <Alert kind="error">{error}</Alert>}
        <Field label={t("Plan")}>
          {(id) => (
            <select id={id} className="select" value={plan} onChange={(e) => setPlan(e.target.value as PlanId)}>
              {config.plans.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t("Billing period")}>
          {(id) => (
            <select id={id} className="select" value={period} onChange={(e) => setPeriod(e.target.value as Period)}>
              <option value="month">{t("Monthly")}</option>
              <option value="year">{t("Yearly")}</option>
            </select>
          )}
        </Field>
        <Field label={t("Status")} hint={t("Leave unchanged unless you comp a plan (active) or end access.")}>
          {(id, d) => (
            <select id={id} className="select" value={status} onChange={(e) => setStatus(e.target.value as SubStatus)} aria-describedby={d}>
              <option value="">{t("Unchanged")}</option>
              {STATUSES.filter((s) => s !== "deleted").map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t("Trial ends on")} optional>
          {(id) => <input id={id} className="input" type="date" value={trialEnds} onChange={(e) => setTrialEnds(e.target.value)} />}
        </Field>
        <div className="dialog-actions">
          <Button onClick={onClose}>{t("Cancel")}</Button>
          <Button type="submit" variant="primary" busy={busy}>
            {t("Save")}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

const CLOCK_EVENTS = ["trial_end", "renewal", "period_end", "grace_end", "read_only_end"] as const;

/** Development only: run a lifecycle step now. */
function DevClock({ subscriptionId, onDone, onError }: { subscriptionId: string; onDone: (msg: string) => void; onError: (e: string) => void }) {
  const [busy, setBusy] = useState<string | null>(null);
  return (
    <Section title={t("Development clock")} description={t("Runs a subscription lifecycle step now. Only in development.")}>
      <div className="button-row">
        {CLOCK_EVENTS.map((ev) => (
          <Button
            key={ev}
            size="sm"
            busy={busy === ev}
            onClick={async () => {
              setBusy(ev);
              try {
                await api.post("/api/ops/dev/clock", { subscriptionId, event: ev });
                onDone(t("Ran {event}.", { event: ev }));
              } catch (e) {
                onError(errorText(e));
              } finally {
                setBusy(null);
              }
            }}
          >
            {ev}
          </Button>
        ))}
      </div>
    </Section>
  );
}

export function OpsHubsPage() {
  const hubs = useOps(() => api.get<OpsHub[]>("/api/ops/hubs"));
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  if (hubs.loading && !hubs.data) return <Loading />;
  if (hubs.error || !hubs.data) return <OpsError error={hubs.error} retry={hubs.reload} />;
  return (
    <>
      {error && <Alert kind="error">{error}</Alert>}
      <div className="button-row">
        <Button size="sm" onClick={hubs.reload}>
          <RefreshCw aria-hidden="true" />
          {t("Refresh")}
        </Button>
      </div>
      {!hubs.data.length ? (
        <p className="muted">{t("No Hubs yet.")}</p>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th scope="col">{t("Hub")}</th>
                <th scope="col">{t("Health")}</th>
                <th scope="col" className="num">
                  {t("Users")}
                </th>
                <th scope="col" className="num">
                  {t("Mailboxes")}
                </th>
                <th scope="col" className="num">
                  {t("Storage")}
                </th>
                <th scope="col">
                  <span className="sr-only">{t("Actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {hubs.data.map((h) => (
                <tr key={h.id}>
                  <td>
                    <span className="mono">{h.id}</span> <HubStatusBadge status={h.status} />
                    <span className="cell-sub">{h.ownerEmail}</span>
                  </td>
                  <td>
                    {h.health ? (
                      <>
                        {h.health.ok ? <Badge tone="ok">{t("Healthy")}</Badge> : <Badge tone="danger">{t("Unhealthy")}</Badge>} {h.health.indexLocked && <Badge tone="warn">{t("Locked")}</Badge>}
                        <span className="cell-sub">
                          {h.health.version} · {dateTime(h.health.checkedAt)}
                          {h.health.error ? ` · ${h.health.error}` : ""}
                        </span>
                      </>
                    ) : (
                      "—"
                    )}
                  </td>
                  <td className="num tabular">{h.health ? count(h.health.users) : "—"}</td>
                  <td className="num tabular">{h.health ? count(h.health.mailboxes) : "—"}</td>
                  <td className="num tabular">{h.health ? bytes(h.health.storageBytes) : "—"}</td>
                  <td className="cell-actions">
                    <Button
                      size="sm"
                      variant="ghost"
                      busy={busy === h.id}
                      aria-label={t("Restart {hub}", { hub: h.id })}
                      onClick={async () => {
                        setBusy(h.id);
                        setError(null);
                        try {
                          await api.post(`/api/ops/hubs/${encodeURIComponent(h.id)}/restart`);
                          hubs.reload();
                        } catch (e) {
                          setError(errorText(e));
                        } finally {
                          setBusy(null);
                        }
                      }}
                    >
                      {t("Restart")}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}

export function OpsBetaPage() {
  const codes = useOps(() => api.get<BetaCode[]>("/api/ops/beta-codes"));
  const [code, setCode] = useState("");
  const [note, setNote] = useState("");
  const [maxUses, setMaxUses] = useState("1");
  const [expires, setExpires] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const create = async (e: FormEvent) => {
    e.preventDefault();
    setBusy("create");
    setError(null);
    try {
      await api.post("/api/ops/beta-codes", {
        code: code.trim() || undefined,
        note: note.trim(),
        maxUses: Math.max(1, Number(maxUses) || 1),
        expiresAt: expires ? new Date(`${expires}T23:59:59Z`).toISOString() : undefined,
      });
      setCode("");
      setNote("");
      setMaxUses("1");
      setExpires("");
      codes.reload();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(null);
    }
  };

  let body: ReactNode;
  if (codes.loading && !codes.data) body = <Loading />;
  else if (codes.error || !codes.data) body = <OpsError error={codes.error} retry={codes.reload} />;
  else if (!codes.data.length) body = <p className="muted">{t("No access codes yet.")}</p>;
  else
    body = (
      <div className="table-wrap">
        <table className="table">
          <thead>
            <tr>
              <th scope="col">{t("Code")}</th>
              <th scope="col">{t("Note")}</th>
              <th scope="col" className="num">
                {t("Used")}
              </th>
              <th scope="col">{t("Expires")}</th>
              <th scope="col">
                <span className="sr-only">{t("Actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {codes.data.map((c) => (
              <tr key={c.code}>
                <td className="mono">{c.code}</td>
                <td>{c.note}</td>
                <td className="num tabular">
                  {count(c.uses)} / {count(c.maxUses)}
                </td>
                <td>{c.expiresAt ? date(c.expiresAt) : t("Never")}</td>
                <td className="cell-actions">
                  <Button
                    size="sm"
                    variant="ghost"
                    busy={busy === c.code}
                    aria-label={t("Delete {code}", { code: c.code })}
                    onClick={async () => {
                      setBusy(c.code);
                      setError(null);
                      try {
                        await api.del(`/api/ops/beta-codes/${encodeURIComponent(c.code)}`);
                        codes.reload();
                      } catch (err) {
                        setError(errorText(err));
                      } finally {
                        setBusy(null);
                      }
                    }}
                  >
                    {t("Delete")}
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );

  return (
    <>
      {error && <Alert kind="error">{error}</Alert>}
      <Section title={t("New access code")}>
        <form className="grid-form" onSubmit={create}>
          <Field label={t("Code")} hint={t("Leave empty to generate one.")} optional>
            {(id, d) => <input id={id} className="input input-mono" value={code} onChange={(e) => setCode(e.target.value)} aria-describedby={d} autoCapitalize="characters" />}
          </Field>
          <Field label={t("Note")}>{(id) => <input id={id} className="input" value={note} onChange={(e) => setNote(e.target.value)} required placeholder={t("Who it's for")} />}</Field>
          <Field label={t("Uses")}>{(id) => <input id={id} className="input" type="number" min={1} value={maxUses} onChange={(e) => setMaxUses(e.target.value)} required />}</Field>
          <Field label={t("Expires on")} optional>
            {(id) => <input id={id} className="input" type="date" value={expires} onChange={(e) => setExpires(e.target.value)} />}
          </Field>
          <div>
            <Button type="submit" variant="primary" busy={busy === "create"}>
              {t("Create code")}
            </Button>
          </div>
        </form>
      </Section>
      <Section title={t("Access codes")}>{body}</Section>
    </>
  );
}

export function OpsAuditPage() {
  const [items, setItems] = useState<AuditEntry[]>([]);
  const [next, setNext] = useState<string | null>(null);
  const [more, setMore] = useState(false);
  const log = useOps(async () => {
    const r = await api.get<Page<AuditEntry>>("/api/ops/audit");
    setItems(r.items);
    setNext(r.next);
    return r;
  });
  if (log.loading && !log.data) return <Loading />;
  if (log.error) return <OpsError error={log.error} retry={log.reload} />;
  return (
    <Section title={t("Audit log")}>
      <AuditList entries={items} showAccount />
      {next && (
        <Button
          busy={more}
          onClick={async () => {
            setMore(true);
            try {
              const r = await api.get<Page<AuditEntry>>(`/api/ops/audit?cursor=${encodeURIComponent(next)}`);
              setItems((x) => [...x, ...r.items]);
              setNext(r.next);
            } finally {
              setMore(false);
            }
          }}
        >
          {t("Load more")}
        </Button>
      )}
    </Section>
  );
}
