package plus

import "net/http"

func (s *Service) routes() {
	m := http.NewServeMux()
	pub := func(pattern string, h handler) { m.Handle(pattern, s.wrap(h)) }
	auth := func(pattern string, h func(http.ResponseWriter, *http.Request, *principal) error) {
		m.Handle(pattern, s.authed(h))
	}
	ops := func(pattern string, h func(http.ResponseWriter, *http.Request, *principal) error) {
		m.Handle(pattern, s.ops(h))
	}

	pub("GET /api/config", s.hConfig)
	auth("GET /api/session", s.hSession)

	pub("POST /api/signup/start", s.hSignupStart)
	pub("POST /api/signup/verify", s.hSignupVerify)
	pub("POST /api/signup/complete", s.hSignupComplete)
	pub("POST /api/signup/resend", s.hSignupResend)
	auth("POST /api/hub", s.hCreateHub)

	pub("POST /api/signin", s.hSignin)
	pub("POST /api/signin/mfa", s.hSigninMFA)
	pub("POST /api/signin/passkey/begin", s.hPasskeySigninBegin)
	pub("POST /api/signin/passkey/finish", s.hPasskeySigninFinish)
	pub("POST /api/signin/mfa/passkey/begin", s.hMFAPasskeyBegin)
	pub("POST /api/signin/mfa/passkey/finish", s.hMFAPasskeyFinish)
	pub("POST /api/signout", s.hSignout)
	pub("POST /api/password/forgot", s.hPasswordForgot)
	pub("POST /api/password/reset", s.hPasswordReset)

	auth("GET /api/account", s.hAccount)
	auth("PATCH /api/account", s.hAccountPatch)
	auth("POST /api/account/password", s.hChangePassword)
	auth("POST /api/account/email", s.hEmailChange)
	auth("POST /api/account/email/confirm", s.hEmailConfirm)
	auth("POST /api/account/totp/setup", s.hTOTPSetup)
	auth("POST /api/account/totp/enable", s.hTOTPEnable)
	auth("POST /api/account/totp/disable", s.hTOTPDisable)
	auth("POST /api/account/recovery-codes", s.hRecoveryCodes)
	auth("GET /api/account/passkeys", s.hPasskeys)
	auth("POST /api/account/passkeys/register/begin", s.hPasskeyRegisterBegin)
	auth("POST /api/account/passkeys/register/finish", s.hPasskeyRegisterFinish)
	auth("PATCH /api/account/passkeys/{id}", s.hPasskeyRename)
	auth("DELETE /api/account/passkeys/{id}", s.hPasskeyDelete)
	auth("GET /api/account/sessions", s.hSessions)
	auth("DELETE /api/account/sessions/{id}", s.hSessionDelete)
	auth("POST /api/account/signout-everywhere", s.hSignoutEverywhere)
	auth("GET /api/account/audit", func(w http.ResponseWriter, r *http.Request, p *principal) error {
		list, err := s.auditFor(r.Context(), p.acct.ID, 100)
		if err != nil {
			return err
		}
		return ok(w, list)
	})
	auth("POST /api/account/delete", s.hAccountDelete)

	auth("GET /api/encryption", s.hEncryption)
	auth("POST /api/encryption/setup", s.hEncryptionSetup)
	auth("POST /api/encryption/password", s.hEncryptionPassword)
	auth("POST /api/encryption/recover/begin", s.hEncryptionRecoverBegin)
	auth("POST /api/encryption/recover/finish", s.hEncryptionRecoverFinish)
	auth("GET /api/encryption/unlock-key", s.hUnlockKey)
	auth("POST /api/encryption/unlock", s.hUnlock)

	m.Handle("GET /api/subscription", s.paid(s.authed(s.hSubscription)))
	m.Handle("POST /api/subscription/checkout", s.paid(s.authed(s.hCheckout)))
	m.Handle("POST /api/subscription/change", s.paid(s.authed(s.hChangePlan)))
	m.Handle("POST /api/subscription/cancel", s.paid(s.authed(s.hCancel)))
	m.Handle("POST /api/subscription/resume", s.paid(s.authed(s.hResume)))
	m.Handle("POST /api/billing/payment-method", s.paid(s.authed(s.hPaymentMethod)))
	m.Handle("GET /api/billing/invoices", s.paid(s.authed(s.hInvoices)))
	m.Handle("GET /api/billing/invoices/{file}", s.paid(s.authed(s.hInvoiceFile)))
	m.Handle("GET /api/checkout/{id}", s.paid(s.wrap(s.hCheckoutGet)))
	m.Handle("POST /api/checkout/{id}/pay", s.paid(s.wrap(s.hCheckoutPay)))
	m.Handle("POST /webhooks/billing", s.paid(s.wrap(s.hWebhook)))

	auth("GET /api/family", s.hFamily)
	auth("POST /api/family/invites", s.hFamilyInvite)
	auth("DELETE /api/family/invites/{id}", s.hFamilyInviteDelete)
	auth("DELETE /api/family/members/{accountId}", s.hFamilyRemove)
	auth("POST /api/family/leave", s.hFamilyLeave)
	pub("GET /api/family/invite", s.hInviteInfo)
	auth("POST /api/family/invite/accept", s.hInviteAccept)

	auth("POST /api/data/exports", s.hExportCreate)
	auth("GET /api/data/exports", s.hExports)
	auth("GET /api/data/exports/{id}/download", s.hExportDownload)

	auth("POST /api/app/connect", s.hAppConnect)
	auth("GET /api/app/webapp", s.hWebApp)
	m.HandleFunc("GET /webmail", s.hWebmailStart)

	pub("GET /.well-known/openid-configuration", s.hDiscovery)
	m.HandleFunc("GET /oauth/authorize", s.hAuthorize)
	pub("POST /oauth/token", s.hToken)
	pub("GET /oauth/jwks", s.hJWKS)
	pub("GET /oauth/userinfo", s.hUserinfo)
	pub("POST /oauth/userinfo", s.hUserinfo)
	m.HandleFunc("GET /oauth/google/callback", s.oauthRelay("google"))
	m.HandleFunc("GET /oauth/microsoft/callback", s.oauthRelay("microsoft"))

	m.HandleFunc("GET /internal/caddy/ask", s.hCaddyAsk)
	m.Handle("POST /internal/v1/hubs/{id}/delete-account", s.hubAuthed(s.hHubDeleteAccount))
	m.Handle("POST /internal/v1/hubs/{id}/usage", s.hubAuthed(s.hHubUsage))

	ops("GET /api/ops/overview", s.hOpsOverview)
	ops("GET /api/ops/customers", s.hOpsCustomers)
	ops("GET /api/ops/customers/{id}", s.hOpsCustomer)
	ops("POST /api/ops/customers/{id}/suspend", s.hOpsSuspend)
	ops("POST /api/ops/customers/{id}/resume", s.hOpsResume)
	ops("POST /api/ops/customers/{id}/plan", s.hOpsPlan)
	ops("POST /api/ops/customers/{id}/resend-verification", s.hOpsResend)
	ops("GET /api/ops/hubs", s.hOpsHubs)
	ops("POST /api/ops/hubs/{id}/restart", s.hOpsRestart)
	ops("GET /api/ops/beta-codes", s.hOpsBetaCodes)
	ops("POST /api/ops/beta-codes", s.hOpsBetaCodeAdd)
	ops("DELETE /api/ops/beta-codes/{code}", s.hOpsBetaCodeDelete)
	ops("GET /api/ops/audit", s.hOpsAudit)
	ops("POST /api/ops/dev/clock", s.hOpsDevClock)

	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.PingContext(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	m.HandleFunc("/", s.servePortal)
	s.mux = m
}
