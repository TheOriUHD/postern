package mail

import (
	"context"
	"net/http"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
	"postern/hub/internal/mail/mailapi"
)

// userLang is the language of text the Hub writes for a user on its own
// (security warnings): the account's language, else what their devices sent.
func (s *Service) userLang(ctx context.Context, userID string) i18n.Lang {
	l, _ := i18n.ForUser(ctx, s.d.Settings, s.d.Store.R, userID, i18n.Device{})
	return l.Lang
}

// localWarnings puts security warnings (written in English by phish.Check)
// into lang. They are stored that way: a later language change applies to
// new mail.
func localWarnings(lang i18n.Lang, ws []mailapi.SecurityWarning) []mailapi.SecurityWarning {
	if lang == i18n.EN {
		return ws
	}
	for i := range ws {
		ws[i].Message = i18n.Translate(lang, ws[i].Message)
	}
	return ws
}

// warnLang is userLang for one batch of new mail, read once.
func (s *Service) warnLang(ctx context.Context, env *mbxEnv) i18n.Lang {
	if !env.langLoaded {
		env.lang, env.langLoaded = s.userLang(ctx, env.mbx.UserID), true
	}
	return env.lang
}

// requestLanguage is the language of a signed-in user's request: the
// account's setting, else the Accept-Language of the device asking.
func (s *Service) requestLanguage(r *http.Request, p *core.Principal) i18n.Lang {
	l, _ := i18n.ForUser(r.Context(), s.d.Settings, s.d.Store.R, p.UserID, i18n.FromRequest(r))
	return l.Lang
}

// localMailbox puts Mailbox.statusMessage (stored in English, syncerror.go)
// into the language of the request ctx belongs to, else the user's.
func (s *Service) localMailbox(ctx context.Context, userID string, m Mailbox) Mailbox {
	if m.StatusMessage == "" {
		return m
	}
	lang, ok := httpx.LanguageFrom(ctx)
	if !ok {
		lang = s.userLang(ctx, userID)
	}
	m.StatusMessage = i18n.Translate(lang, m.StatusMessage)
	return m
}

// emittedMailbox is localMailbox for the change feed, which all of the
// user's devices share: always the user's language, not one request's.
func (s *Service) emittedMailbox(ctx context.Context, userID string, m Mailbox) Mailbox {
	if m.StatusMessage != "" {
		m.StatusMessage = i18n.Translate(s.userLang(ctx, userID), m.StatusMessage)
	}
	return m
}
