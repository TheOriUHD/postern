package gmail

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// Gmail's vacation responder (users.settings.getVacation / updateVacation).
// Reading works with the mail scope; changing it needs
// https://www.googleapis.com/auth/gmail.settings.basic (the "mailSettings"
// grant): without it Google answers 403 insufficientPermissions, which
// becomes provider.ErrNeedsPermission.

var _ provider.VacationResponder = (*Adapter)(nil)

type vacationSettings struct {
	EnableAutoReply       bool   `json:"enableAutoReply"`
	ResponseSubject       string `json:"responseSubject,omitempty"`
	ResponseBodyPlainText string `json:"responseBodyPlainText,omitempty"`
	ResponseBodyHTML      string `json:"responseBodyHtml,omitempty"`
	RestrictToContacts    bool   `json:"restrictToContacts"`
	RestrictToDomain      bool   `json:"restrictToDomain"`
	StartTime             string `json:"startTime,omitempty"` // ms since the epoch, as a string
	EndTime               string `json:"endTime,omitempty"`
}

// VacationVia implements provider.VacationResponder.
func (a *Adapter) VacationVia() string { return "gmail" }

// GetVacation implements provider.VacationResponder.
func (a *Adapter) GetVacation(ctx context.Context) (*provider.Vacation, error) {
	var vs vacationSettings
	if err := a.call(ctx, http.MethodGet, "/settings/vacation", nil, nil, &vs); err != nil {
		return nil, settingsError(err)
	}
	v := &provider.Vacation{
		Enabled:      vs.EnableAutoReply,
		Subject:      vs.ResponseSubject,
		Message:      vs.ResponseBodyPlainText,
		ContactsOnly: vs.RestrictToContacts,
		Start:        msTime(vs.StartTime),
		End:          msTime(vs.EndTime),
	}
	if v.Message == "" && vs.ResponseBodyHTML != "" {
		v.Message = mimebuild.HTMLToText(vs.ResponseBodyHTML)
	}
	return v, nil
}

// SetVacation implements provider.VacationResponder.
func (a *Adapter) SetVacation(ctx context.Context, v provider.Vacation) error {
	// restrictToDomain (Workspace) is kept as it was: Postern has no switch
	// for it.
	var cur vacationSettings
	if err := a.call(ctx, http.MethodGet, "/settings/vacation", nil, nil, &cur); err != nil {
		return settingsError(err)
	}
	vs := vacationSettings{
		EnableAutoReply:       v.Enabled,
		ResponseSubject:       v.Subject,
		ResponseBodyPlainText: v.Message,
		RestrictToContacts:    v.ContactsOnly,
		RestrictToDomain:      cur.RestrictToDomain,
	}
	if !v.Start.IsZero() {
		vs.StartTime = strconv.FormatInt(v.Start.UnixMilli(), 10)
	}
	if !v.End.IsZero() {
		vs.EndTime = strconv.FormatInt(v.End.UnixMilli(), 10)
	}
	if err := a.call(ctx, http.MethodPut, "/settings/vacation", nil, vs, nil); err != nil {
		return settingsError(err)
	}
	return nil
}

func msTime(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(n).UTC()
}

// settingsError turns Google's 403 for a missing scope into
// provider.ErrNeedsPermission (the mail grant is fine; only the settings
// scope is missing, so this must not look like a sign-in problem).
func settingsError(err error) error {
	var he *restutil.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusForbidden {
		switch he.Code {
		case "insufficientPermissions", "PERMISSION_DENIED", "ACCESS_TOKEN_SCOPE_INSUFFICIENT", "forbidden":
			return provider.ErrNeedsPermission
		}
	}
	return err
}
