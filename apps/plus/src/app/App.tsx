import { useEffect } from "react";
import { BrowserRouter, Link, Navigate, Route, Routes, useLocation } from "react-router";
import { AuthLayout, BootScreen, PortalLayout, RequireSession } from "../components/layout";
import { t } from "../lib/i18n";
import { AppConnectPage } from "../pages/AppConnect";
import { BillingPage } from "../pages/Billing";
import { CheckoutPage } from "../pages/Checkout";
import { DataPage } from "../pages/Data";
import { DeletedPage, DeletePage } from "../pages/Delete";
import { EncryptionPage } from "../pages/Encryption";
import { FamilyJoinPage, FamilyPage } from "../pages/Family";
import { OpsAuditPage, OpsBetaPage, OpsCustomerPage, OpsCustomersPage, OpsHubsPage, OpsLayout, OpsOverviewPage } from "../pages/Ops";
import { OverviewPage } from "../pages/Overview";
import { PlanPage } from "../pages/Plan";
import { SecurityPage } from "../pages/Security";
import { ForgotPasswordPage, SignInPage } from "../pages/SignIn";
import { SignUpPage } from "../pages/SignUp";
import { VerifyPage } from "../pages/Verify";
import { SessionProvider, useSession } from "./session";
import { StepUpProvider } from "./stepup";

function NotFound() {
  return (
    <AuthLayout title={t("Page not found")} subtitle={t("This address doesn't lead anywhere in Postern+.")}>
      <Link className="btn btn-primary btn-block" to="/">
        {t("Go to your account")}
      </Link>
    </AuthLayout>
  );
}

/** The document title follows the page and the language. */
function useTitle() {
  const loc = useLocation();
  const { lang } = useSession();
  useEffect(() => {
    const first = loc.pathname.split("/")[1] ?? "";
    const names: Record<string, string> = {
      "": t("Overview"),
      signin: t("Sign in"),
      signup: t("Create account"),
      verify: t("Confirm your email"),
      plan: t("Plan"),
      billing: t("Billing"),
      family: t("Family"),
      security: t("Security"),
      encryption: t("Encryption"),
      data: t("Your data"),
      delete: t("Delete account"),
      deleted: t("Account deleted"),
      app: t("Sign in to the app"),
      checkout: t("Checkout"),
      ops: t("Operator console"),
    };
    const name = names[first];
    document.title = name ? `${name} · Postern+` : "Postern+";
  }, [loc.pathname, lang]);
}

function Routed() {
  const { config } = useSession();
  useTitle();
  // Everything below reads the config; until it's there, show the start screen.
  if (!config) return <BootScreen />;
  // Billing off: old links (emails, the website) to these pages land on the overview.
  const paid = (page: React.ReactNode) => (config.billing === false ? <Navigate to="/" replace /> : page);
  return (
    <Routes>
      <Route path="/signin" element={<SignInPage />} />
      <Route path="/signin/forgot" element={<ForgotPasswordPage />} />
      <Route path="/signup" element={<SignUpPage />} />
      <Route path="/verify" element={<VerifyPage />} />
      <Route path="/family/join" element={<FamilyJoinPage />} />
      <Route path="/app/connect" element={<AppConnectPage />} />
      <Route path="/checkout/:id" element={paid(<CheckoutPage />)} />
      <Route path="/deleted" element={<DeletedPage />} />
      <Route
        element={
          <RequireSession>
            <StepUpProvider>
              <PortalLayout />
            </StepUpProvider>
          </RequireSession>
        }
      >
        <Route index element={<OverviewPage />} />
        <Route path="/plan" element={paid(<PlanPage />)} />
        <Route path="/billing" element={paid(<BillingPage />)} />
        <Route path="/family" element={<FamilyPage />} />
        <Route path="/security" element={<SecurityPage />} />
        <Route path="/encryption" element={<EncryptionPage />} />
        <Route path="/data" element={<DataPage />} />
        <Route path="/delete" element={<DeletePage />} />
        <Route path="/ops" element={<OpsLayout />}>
          <Route index element={<OpsOverviewPage />} />
          <Route path="customers" element={<OpsCustomersPage />} />
          <Route path="customers/:id" element={<OpsCustomerPage />} />
          <Route path="hubs" element={<OpsHubsPage />} />
          <Route path="beta" element={<OpsBetaPage />} />
          <Route path="audit" element={<OpsAuditPage />} />
        </Route>
      </Route>
      <Route path="*" element={<NotFound />} />
    </Routes>
  );
}

export function App() {
  return (
    <SessionProvider>
      <BrowserRouter>
        <Routed />
      </BrowserRouter>
    </SessionProvider>
  );
}
