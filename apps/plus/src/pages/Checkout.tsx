import { CreditCard, Lock } from "lucide-react";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useNavigate, useParams } from "react-router";
import { go } from "../app/navigation";
import { LanguageSwitch } from "../components/layout";
import { Alert, Button, Field, Loading } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { brandOf, formatCardNumber, formatExpiry, isCardEmpty, parseExpiry, testCardFill, validateCard, digitsOnly, type CardField, type CardInput } from "../lib/cards";
import { errorText } from "../lib/errors";
import { money, periodLabel } from "../lib/format";
import { t } from "../lib/i18n";
import { returnPath } from "../lib/next";
import type { Checkout } from "../lib/types";

function checkoutReturn(url: string | undefined | null): string {
  return returnPath(url, window.location.origin, "/billing");
}

function fieldError(field: CardField, problem: "required" | "invalid" | "expired" | undefined): string | null {
  if (!problem) return null;
  if (problem === "required") {
    switch (field) {
      case "name":
        return t("Enter the name on the card.");
      case "number":
        return t("Enter the card number.");
      case "expiry":
        return t("Enter the expiry date.");
      case "cvc":
        return t("Enter the security code.");
    }
  }
  if (problem === "expired") return t("This card has expired.");
  switch (field) {
    case "number":
      return t("This card number isn't valid.");
    case "expiry":
      return t("Use the format MM/YY.");
    case "cvc":
      return t("The security code has 3 or 4 digits.");
    default:
      return null;
  }
}

/**
 * The test payment provider's hosted checkout. A real merchant of record hosts this page itself;
 * it looks neutral on purpose, like a provider's page, not like Postern.
 */
export function CheckoutPage() {
  const { id = "" } = useParams();
  const navigate = useNavigate();
  const [co, setCo] = useState<Checkout | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [card, setCard] = useState<CardInput>({ name: "", number: "", expiry: "", cvc: "" });
  const [errors, setErrors] = useState<Partial<Record<CardField, "required" | "invalid" | "expired">>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api
      .get<Checkout>(`/api/checkout/${encodeURIComponent(id)}`)
      .then(setCo)
      .catch((e) => setLoadError(ApiError.is(e, "not_found") ? t("This checkout link doesn't exist.") : errorText(e)));
  }, [id]);

  const set = (field: CardField, value: string) => {
    setCard((c) => ({ ...c, [field]: value }));
    if (errors[field]) setErrors((e) => ({ ...e, [field]: undefined }));
  };

  if (loadError) {
    return (
      <CheckoutShell>
        <Alert kind="error">{loadError}</Alert>
      </CheckoutShell>
    );
  }
  if (!co) {
    return (
      <CheckoutShell>
        <Loading />
      </CheckoutShell>
    );
  }

  const optional = co.mode === "subscribe" && co.total === 0;
  const back = checkoutReturn(co.returnUrl);

  if (co.status !== "open") {
    return (
      <CheckoutShell>
        <h1 className="checkout-title">{co.status === "complete" ? t("This payment is already complete") : t("This checkout has expired")}</h1>
        <p className="muted">{co.status === "complete" ? t("Nothing more to do here.") : t("Start again from your Postern+ account.")}</p>
        <Button variant="primary" block onClick={() => go(navigate, co.status === "complete" ? back : "/plan")}>
          {t("Back to Postern+")}
        </Button>
      </CheckoutShell>
    );
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    const skip = optional && isCardEmpty(card);
    if (!skip) {
      const v = validateCard(card);
      setErrors(v);
      if (Object.keys(v).length) return;
    }
    setBusy(true);
    try {
      const exp = parseExpiry(card.expiry);
      const body = skip ? {} : { cardNumber: digitsOnly(card.number), expMonth: exp!.month, expYear: exp!.year, cvc: card.cvc.trim(), name: card.name.trim() };
      const r = await api.post<{ status: string; returnUrl?: string }>(`/api/checkout/${encodeURIComponent(co.id)}/pay`, body);
      go(navigate, checkoutReturn(r.returnUrl ?? co.returnUrl));
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  };

  const brand = brandOf(card.number);
  return (
    <CheckoutShell test={!!co.testCards?.length}>
      <div className="checkout-grid">
        <section className="checkout-summary" aria-labelledby="summary-title">
          <p className="checkout-merchant">Postern+</p>
          <h1 id="summary-title" className="checkout-title">
            {co.mode === "update" ? t("Update payment method") : t("Subscribe to {plan}", { plan: co.planName })}
          </h1>
          <p className="checkout-total tabular">{money(co.total, co.currency)}</p>
          <dl className="checkout-lines">
            <div>
              <dt>
                {co.planName} · {periodLabel(co.period)}
              </dt>
              <dd className="tabular">{money(co.subtotal, co.currency)}</dd>
            </div>
            {co.discount > 0 && (
              <div>
                <dt>{co.couponCode ? t("Discount ({code})", { code: co.couponCode }) : t("Discount")}</dt>
                <dd className="tabular">−{money(co.discount, co.currency)}</dd>
              </div>
            )}
            <div className="checkout-due">
              <dt>{t("Due today")}</dt>
              <dd className="tabular">{money(co.total, co.currency)}</dd>
            </div>
          </dl>
          <p className="hint">{co.mode === "update" ? t("Your card is saved for future renewals. Nothing is charged now.") : t("Renews automatically. Cancel any time in your Postern+ account.")}</p>
          <p className="hint">{t("Billed to {email}", { email: co.email })}</p>
        </section>

        <section className="checkout-pay" aria-labelledby="pay-title">
          <h2 id="pay-title" className="checkout-subtitle">
            <CreditCard aria-hidden="true" />
            {t("Card details")}
          </h2>
          {optional && <Alert kind="info">{t("Nothing is charged today, so a card is optional. Add one now to keep your plan running after the discount ends.")}</Alert>}
          {co.testCards && co.testCards.length > 0 && (
            <div className="test-cards">
              <p className="hint">{t("Test mode: no real payments. Fill in a test card:")}</p>
              <div className="button-row">
                {co.testCards.map((c) => (
                  <Button
                    key={c.number}
                    size="sm"
                    onClick={() => {
                      setCard((x) => ({ ...x, ...testCardFill(c.number), name: x.name || "Test Customer" }));
                      setErrors({});
                    }}
                  >
                    {c.label}
                  </Button>
                ))}
              </div>
            </div>
          )}
          {error && <Alert kind="error">{error}</Alert>}
          <form className="stack" onSubmit={submit} noValidate>
            <Field label={t("Name on card")} error={fieldError("name", errors.name)} optional={optional}>
              {(id, d) => <input id={id} className="input" value={card.name} onChange={(e) => set("name", e.target.value)} autoComplete="cc-name" aria-describedby={d} aria-invalid={!!errors.name || undefined} />}
            </Field>
            <Field label={t("Card number")} error={fieldError("number", errors.number)} optional={optional}>
              {(id, d) => (
                <span className="card-number">
                  <input
                    id={id}
                    className="input tabular"
                    value={card.number}
                    onChange={(e) => set("number", formatCardNumber(e.target.value))}
                    inputMode="numeric"
                    autoComplete="cc-number"
                    placeholder="1234 1234 1234 1234"
                    aria-describedby={d}
                    aria-invalid={!!errors.number || undefined}
                  />
                  {brand !== "unknown" && <span className="card-brand">{brand === "visa" ? "Visa" : brand === "mastercard" ? "Mastercard" : "Amex"}</span>}
                </span>
              )}
            </Field>
            <div className="grid-2 tight">
              <Field label={t("Expiry (MM/YY)")} error={fieldError("expiry", errors.expiry)} optional={optional}>
                {(id, d) => <input id={id} className="input tabular" value={card.expiry} onChange={(e) => set("expiry", formatExpiry(e.target.value))} inputMode="numeric" autoComplete="cc-exp" placeholder="MM/YY" aria-describedby={d} aria-invalid={!!errors.expiry || undefined} />}
              </Field>
              <Field label={t("Security code")} error={fieldError("cvc", errors.cvc)} optional={optional}>
                {(id, d) => <input id={id} className="input tabular" value={card.cvc} onChange={(e) => set("cvc", digitsOnly(e.target.value).slice(0, 4))} inputMode="numeric" autoComplete="cc-csc" placeholder="CVC" aria-describedby={d} aria-invalid={!!errors.cvc || undefined} />}
              </Field>
            </div>
            <Button type="submit" variant="primary" block size="lg" busy={busy}>
              {busy ? t("Processing…") : co.mode === "update" ? t("Save card") : co.total === 0 ? (isCardEmpty(card) ? t("Subscribe without a card") : t("Subscribe")) : t("Pay {amount}", { amount: money(co.total, co.currency) })}
            </Button>
            <button type="button" className="link-btn center" onClick={() => go(navigate, co.mode === "update" ? "/billing" : "/plan")} disabled={busy}>
              {t("Cancel and go back")}
            </button>
          </form>
        </section>
      </div>
    </CheckoutShell>
  );
}

function CheckoutShell({ children, test }: { children: ReactNode; test?: boolean }) {
  return (
    <div className="checkout">
      <header className="checkout-head">
        <span className="checkout-provider">
          <Lock aria-hidden="true" />
          {t("Secure checkout")}
        </span>
        {test && <span className="badge badge-warn">{t("Test mode")}</span>}
        <LanguageSwitch compact />
      </header>
      <main id="main" className="checkout-main">
        {children}
      </main>
    </div>
  );
}
