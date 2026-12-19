package mail

import (
	"context"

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
