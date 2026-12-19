package i18n

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"
)

// TimeZoneHeader carries the device's IANA time zone ("Europe/Berlin") on
// every request of the apps; the Hub writes dates in it.
const TimeZoneHeader = "X-MC-Time-Zone"

// SettingsReader is core.SettingsReader (kept local so this package has no
// dependencies on the rest of the Hub).
type SettingsReader interface {
	AccountSetting(ctx context.Context, userID, key string, dst any) (found bool, err error)
}

// Querier runs one read query (*sql.DB, *sql.Tx).
type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Device is what a device told the Hub about itself: its Accept-Language and
// its time zone. Empty fields are unknown.
type Device struct {
	Languages string
	TimeZone  string
}

// FromRequest reads the device's language and time zone from a request.
func FromRequest(r *http.Request) Device {
	if r == nil {
		return Device{}
	}
	return Device{
		Languages: strings.TrimSpace(r.Header.Get("Accept-Language")),
		TimeZone:  CleanZone(r.Header.Get(TimeZoneHeader)),
	}
}

// CleanZone returns name when it is a known IANA zone, else "".
func CleanZone(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > 64 || LoadZone(name) == nil {
		return ""
	}
	return name
}

// LastDevice is the language and time zone the user's most recently seen
// device sent (devices.locale / devices.time_zone), each from the newest
// device that sent one. Errors give an empty Device.
func LastDevice(ctx context.Context, db Querier, userID string) Device {
	var d Device
	if db == nil || userID == "" {
		return d
	}
	_ = db.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT locale FROM devices WHERE user_id = ? AND locale != '' ORDER BY last_seen_at DESC LIMIT 1), ''),
		COALESCE((SELECT time_zone FROM devices WHERE user_id = ? AND time_zone != '' ORDER BY last_seen_at DESC LIMIT 1), '')`,
		userID, userID).Scan(&d.Languages, &d.TimeZone)
	return d
}

// ForUser resolves the locale and time zone for text the Hub writes for a
// user. dev is the device asking (FromRequest), empty for background work;
// what it lacks comes from the user's devices (LastDevice). The zone is nil
// when nothing is known: callers then keep a date's own zone.
func ForUser(ctx context.Context, settings SettingsReader, db Querier, userID string, dev Device) (Locale, *time.Location) {
	setting, timeFormat := "system", "system"
	if settings != nil {
		_, _ = settings.AccountSetting(ctx, userID, "language", &setting)
		_, _ = settings.AccountSetting(ctx, userID, "timeFormat", &timeFormat)
	}
	if dev.Languages == "" || dev.TimeZone == "" {
		last := LastDevice(ctx, db, userID)
		if dev.Languages == "" {
			dev.Languages = last.Languages
		}
		if dev.TimeZone == "" {
			dev.TimeZone = last.TimeZone
		}
	}
	return Resolve(setting, dev.Languages, timeFormat), LoadZone(dev.TimeZone)
}
