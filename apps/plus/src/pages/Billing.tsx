import { CreditCard, FileDown, FileText } from "lucide-react";
import { useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { useLoad } from "../app/hooks";
import { useSession, useSignedIn } from "../app/session";
import { LoadError } from "../components/layout";
import { Alert, Badge, Button, Loading, PageHeader, Section } from "../components/ui";
import { api } from "../lib/api";
import { errorText } from "../lib/errors";
import { date, money } from "../lib/format";
import { t } from "../lib/i18n";
import type { Invoice } from "../lib/types";

function brandName(brand: string): string {
  const b = brand.toLowerCase();
  if (b === "visa") return "Visa";
  if (b === "mastercard") return "Mastercard";
  if (b === "amex") return "American Express";
  return brand ? brand.charAt(0).toUpperCase() + brand.slice(1) : t("Card");
}

function invoiceStatus(s: Invoice["status"]) {
  switch (s) {
    case "paid":
      return <Badge tone="ok">{t("Paid")}</Badge>;
    case "open":
      return <Badge tone="warn">{t("Open")}</Badge>;
    case "failed":
      return <Badge tone="danger">{t("Failed")}</Badge>;
    case "refunded":
      return <Badge>{t("Refunded")}</Badge>;
  }
}

export function BillingPage() {
  const { hub, subscription: sub } = useSignedIn();
  const { refresh } = useSession();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const member = hub?.role === "member";
  const invoices = useLoad(() => (member ? Promise.resolve([] as Invoice[]) : api.get<Invoice[]>("/api/billing/invoices")), [member]);
  const success = params.get("checkout") === "success";

  // Back from the checkout: the plan and card changed; fetch them again.
  useEffect(() => {
    if (!success) return;
    refresh().catch(() => undefined);
  }, [success, refresh]);

  if (member) {
    return (
      <>
        <PageHeader title={t("Billing")} />
        <Section title={t("Billing is handled by your family plan's owner")} description={t("You don't pay anything yourself. Invoices go to the owner.")} />
      </>
    );
  }

  const pm = sub?.paymentMethod;
  return (
    <>
      <PageHeader title={t("Billing")} />
      {success && (
        <Alert kind="success" title={t("Payment details saved")}>
          <p>{t("Thanks. Your plan and payment method are up to date.")}</p>
          <button type="button" className="link-btn" onClick={() => setParams({}, { replace: true })}>
            {t("Dismiss")}
          </button>
        </Alert>
      )}
      {error && <Alert kind="error">{error}</Alert>}

      <Section title={t("Payment method")}>
        {pm ? (
          <p className="card-line">
            <CreditCard aria-hidden="true" />
            <span>
              {t("{brand} ending in {last4}", { brand: brandName(pm.brand), last4: pm.last4 })}
              <span className="muted"> · {t("Expires {month}/{year}", { month: String(pm.expMonth).padStart(2, "0"), year: pm.expYear })}</span>
            </span>
          </p>
        ) : (
          <p className="muted">{sub?.status === "trial" ? t("No card needed during your free trial.") : t("No payment method on file.")}</p>
        )}
        {sub && sub.status !== "deleted" && (
          <div className="button-row">
            <Button
              busy={busy}
              onClick={async () => {
                setBusy(true);
                setError(null);
                try {
                  const { url } = await api.post<{ url: string }>("/api/billing/payment-method");
                  navigate(url);
                } catch (e) {
                  setError(errorText(e));
                  setBusy(false);
                }
              }}
            >
              {pm ? t("Update payment method") : t("Add payment method")}
            </Button>
          </div>
        )}
      </Section>

      <Section title={t("Invoices")} description={t("We keep invoices as long as tax law requires, even after you delete your account.")}>
        {invoices.loading ? (
          <Loading />
        ) : invoices.error ? (
          <LoadError error={errorText(invoices.error)} retry={invoices.reload} />
        ) : !invoices.data?.length ? (
          <p className="muted">{t("No invoices yet.")}</p>
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th scope="col">{t("Date")}</th>
                  <th scope="col">{t("Invoice")}</th>
                  <th scope="col" className="num">
                    {t("Total")}
                  </th>
                  <th scope="col">{t("Status")}</th>
                  <th scope="col">
                    <span className="sr-only">{t("Download")}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {invoices.data.map((inv) => (
                  <tr key={inv.id}>
                    <td>{date(inv.issuedAt)}</td>
                    <td>
                      <span className="mono">{inv.number}</span>
                      <span className="cell-sub">{inv.description}</span>
                    </td>
                    <td className="num tabular">{money(inv.total, inv.currency)}</td>
                    <td>{invoiceStatus(inv.status)}</td>
                    <td className="cell-actions">
                      <a className="btn btn-sm btn-ghost" href={inv.htmlUrl} target="_blank" rel="noopener" aria-label={t("View invoice {number}", { number: inv.number })}>
                        <FileText aria-hidden="true" />
                        <span className="hide-narrow">{t("View")}</span>
                      </a>
                      <a className="btn btn-sm btn-ghost" href={inv.pdfUrl} download aria-label={t("Download invoice {number} as PDF", { number: inv.number })}>
                        <FileDown aria-hidden="true" />
                        <span className="hide-narrow">PDF</span>
                      </a>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Section>
    </>
  );
}
