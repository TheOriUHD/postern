package platform

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

// QuietHours is AccountSettings.quietHours.
type QuietHours struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

// AccountSettings mirrors the protocol AccountSettings.
type AccountSettings struct {
	Theme                 string            `json:"theme"`
	Accent                string            `json:"accent"`
	Density               string            `json:"density"`
	ReadingPane           string            `json:"readingPane"`
	ConversationView      bool              `json:"conversationView"`
	MarkReadOnOpen        string            `json:"markReadOnOpen"`
	UndoSendSeconds       int               `json:"undoSendSeconds"`
	RemoteImages          string            `json:"remoteImages"`
	SplitInbox            bool              `json:"splitInbox"`
	Screener              bool              `json:"screener"`
	SwipeLeft             string            `json:"swipeLeft"`
	SwipeRight            string            `json:"swipeRight"`
	SwipeLeftLong         string            `json:"swipeLeftLong"`
	SwipeRightLong        string            `json:"swipeRightLong"`
	Shortcuts             string            `json:"shortcuts"`
	CustomShortcuts       map[string]string `json:"customShortcuts"`
	NotifyMode            string            `json:"notifyMode"`
	QuietHours            QuietHours        `json:"quietHours"`
	NotifyPreviewOnMobile bool              `json:"notifyPreviewOnMobile"`
	DefaultReply          string            `json:"defaultReply"`
	SendShortcut          string            `json:"sendShortcut"`
	AfterArchive          string            `json:"afterArchive"`
	Language              string            `json:"language"`
	TimeFormat            string            `json:"timeFormat"`
	AIEnabled             bool              `json:"aiEnabled"`
	// AIScreening: "off", "rate" or "spam" (automation/screen.go).
	AIScreening string `json:"aiScreening"`
	// HubMailCopy: "auto" keeps a full copy of the user's mail on the Hub only
	// while they use the web app; "always" keeps it (DIRECT-MODE.md §7).
	HubMailCopy string `json:"hubMailCopy"`
	// TimeZone is the IANA time zone the user is in ("" = not known yet:
	// the Hub's). The apps keep it current; quiet hours and rule times use
	// it.
	TimeZone string `json:"timeZone"`
	// StripLinkTracking removes tracking parameters from links in received mail.
	StripLinkTracking      bool   `json:"stripLinkTracking"`
	WarnExternalRecipients bool   `json:"warnExternalRecipients"`
	ConfirmBeforeSend      bool   `json:"confirmBeforeSend"`
	PhishingReportAddress  string `json:"phishingReportAddress"`
	// SendAndArchive: replies and forwards offer "Send and archive".
	SendAndArchive bool `json:"sendAndArchive"`
	// ReadReceipts: "ask" shows a prompt for read-receipt requests, "never"
	// ignores them. Receipts are never sent automatically.
	ReadReceipts string `json:"readReceipts"`
	// RequestReadReceipts: new messages start with a read receipt requested.
	RequestReadReceipts bool `json:"requestReadReceipts"`
	// Nudges: "No reply yet" suggestions for sent mail (GET /nudges).
	Nudges bool `json:"nudges"`
	// List power (capability "listPower").
	SortBy    string `json:"sortBy"`
	SortOrder string `json:"sortOrder"`
	// ListLayout ("rows", "columns") and the columns shown, in order (capability "listColumns").
	ListLayout   string      `json:"listLayout"`
	ListColumns  []string    `json:"listColumns"`
	DateGroups   bool        `json:"dateGroups"`
	PreviewLines int         `json:"previewLines"`
	ShowAvatars  bool        `json:"showAvatars"`
	SnoozeTimes  SnoozeTimes `json:"snoozeTimes"`
}

// SnoozeTimes is AccountSettings.snoozeTimes.
type SnoozeTimes struct {
	Morning     string `json:"morning"`
	Evening     string `json:"evening"`
	Weekend     string `json:"weekend"`
	WeekendTime string `json:"weekendTime"`
}

// DeviceSettings mirrors the protocol DeviceSettings.
type DeviceSettings struct {
	Notifications bool `json:"notifications"`
	Sound         bool `json:"sound"`
	CacheDays     int  `json:"cacheDays"`
	AppLock       bool `json:"appLock"`
	// ImagesThroughHub: a device engine (direct mode) loads remote images
	// through the Hub's proxy while it is reachable.
	ImagesThroughHub bool `json:"imagesThroughHub"`
}

// Settings is the protocol Settings.
type Settings struct {
	Account AccountSettings `json:"account"`
	Device  DeviceSettings  `json:"device"`
}

// DefaultAccountSettings mirrors DEFAULT_ACCOUNT_SETTINGS exactly.
func DefaultAccountSettings() AccountSettings {
	return AccountSettings{
		Theme:            "system",
		Accent:           "#3b6cf6",
		Density:          "comfortable",
		ReadingPane:      "right",
		ConversationView: true,
		MarkReadOnOpen:   "immediately",
		UndoSendSeconds:  10,
		RemoteImages:     "known",
		SplitInbox:       false,
		Screener:         false,
		SwipeLeft:        "archive",
		SwipeRight:       "read",
		SwipeLeftLong:    "same",
		SwipeRightLong:   "same",
		Shortcuts:        "default",
		CustomShortcuts:  map[string]string{},
		NotifyMode:       "all",
		QuietHours:       QuietHours{Enabled: false, Start: "22:00", End: "07:00"},
		// On: a notification that says only "New mail" is of little use. The
		// sender, subject and first words then pass through Apple or Google
		// (never the message itself); users can turn it off.
		NotifyPreviewOnMobile: true,
		DefaultReply:          "reply",
		SendShortcut:          "mod+enter",
		AfterArchive:          "next",
		Language:              "system",
		TimeFormat:            "system",
		AIEnabled:             false,
		AIScreening:           "off",
		HubMailCopy:           "auto",
		TimeZone:              "",
		StripLinkTracking:     true,
		// On: a cheap check that catches the most common misdirected mail.
		WarnExternalRecipients: false,
		SendAndArchive:         false,
		ReadReceipts:           "ask",
		RequestReadReceipts:    false,
		Nudges:                 true,
		SortBy:                 "date",
		SortOrder:              "desc",
		ListLayout:             "rows",
		ListColumns:            []string{"flag", "attachment", "from", "subject", "tags", "date", "mailbox"},
		DateGroups:             true,
		PreviewLines:           2,
		ShowAvatars:            true,
		SnoozeTimes:            SnoozeTimes{Morning: "08:00", Evening: "18:00", Weekend: "sat", WeekendTime: "09:00"},
	}
}

// DefaultDeviceSettings mirrors DEFAULT_DEVICE_SETTINGS exactly.
func DefaultDeviceSettings() DeviceSettings {
	return DeviceSettings{Notifications: true, Sound: true, CacheDays: 90, AppLock: false}
}

// ─── validation ───

// optionalEmail accepts "" or one plain email address.
func optionalEmail(raw json.RawMessage) (json.RawMessage, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("must be a string")
	}
	s = strings.TrimSpace(s)
	if s != "" {
		a, err := mail.ParseAddress(s)
		if err != nil || a.Name != "" || a.Address != s || len(s) > 254 {
			return nil, fmt.Errorf("must be an email address or empty")
		}
	}
	return json.Marshal(s)
}

type validator func(raw json.RawMessage) (json.RawMessage, error)

func enumOf(values ...string) validator {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("must be a string")
		}
		for _, v := range values {
			if s == v {
				return json.Marshal(s)
			}
		}
		return nil, fmt.Errorf("must be one of %v", values)
	}
}

func boolean(raw json.RawMessage) (json.RawMessage, error) {
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, fmt.Errorf("must be true or false")
	}
	return json.Marshal(b)
}

func intRange(lo, hi int) validator {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var n int
		if err := json.Unmarshal(raw, &n); err != nil || n < lo || n > hi {
			return nil, fmt.Errorf("must be an integer between %d and %d", lo, hi)
		}
		return json.Marshal(n)
	}
}

func intOneOf(values ...int) validator {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var n int
		if err := json.Unmarshal(raw, &n); err == nil {
			for _, v := range values {
				if n == v {
					return json.Marshal(n)
				}
			}
		}
		return nil, fmt.Errorf("must be one of %v", values)
	}
}

func matching(re *regexp.Regexp, what string) validator {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil || !re.MatchString(s) {
			return nil, fmt.Errorf("must be %s", what)
		}
		return json.Marshal(s)
	}
}

var (
	reHexColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
	reLanguage = regexp.MustCompile(`^(?:system|[A-Za-z]{2,3}(?:-[A-Za-z0-9]{2,8}){0,3})$`)
	reClock    = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)
)

var swipeActions = []string{"archive", "trash", "read", "flag", "snooze", "none"}

func customShortcuts(raw json.RawMessage) (json.RawMessage, error) {
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("must be an object of action → key combo strings")
	}
	if len(m) > 200 {
		return nil, fmt.Errorf("has too many entries")
	}
	for k, v := range m {
		if k == "" || len(k) > 64 || len(v) > 64 {
			return nil, fmt.Errorf("has an invalid entry %q", k)
		}
	}
	if m == nil {
		m = map[string]string{}
	}
	return json.Marshal(m)
}

func quietHours(current QuietHours) validator {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		qh := current
		if err := json.Unmarshal(raw, &qh); err != nil {
			return nil, fmt.Errorf("must be {enabled, start, end}")
		}
		if !reClock.MatchString(qh.Start) || !reClock.MatchString(qh.End) {
			return nil, fmt.Errorf("start and end must be HH:MM (24h)")
		}
		return json.Marshal(qh)
	}
}

// listColumns accepts a list of known columns; repeated and unknown ones
// (from a newer app) are dropped, and the subject is always shown.
func listColumns(raw json.RawMessage) (json.RawMessage, error) {
	var in []string
	if err := json.Unmarshal(raw, &in); err != nil || in == nil {
		return nil, fmt.Errorf("must be a list of columns")
	}
	out, subject := []string{}, false
	for _, c := range in {
		switch c {
		case "flag", "attachment", "from", "subject", "tags", "date", "mailbox", "size":
			if !slices.Contains(out, c) {
				out = append(out, c)
				subject = subject || c == "subject"
			}
		}
	}
	if !subject {
		out = append(out, "subject")
	}
	return json.Marshal(out)
}

// timeZone accepts "" or an IANA zone name the Hub knows ("Europe/Berlin").
func timeZone(raw json.RawMessage) (json.RawMessage, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || len(s) > 64 {
		return nil, fmt.Errorf("must be an IANA time zone like Europe/Berlin")
	}
	if s != "" {
		if _, err := time.LoadLocation(s); err != nil || s == "Local" {
			return nil, fmt.Errorf("must be an IANA time zone like Europe/Berlin")
		}
	}
	return json.Marshal(s)
}

// snoozeTimes validates {morning, evening, weekend, weekendTime}; missing keys keep their current value.
func snoozeTimes(current SnoozeTimes) validator {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		st := current
		if err := json.Unmarshal(raw, &st); err != nil {
			return nil, fmt.Errorf("must be {morning, evening, weekend, weekendTime}")
		}
		if !reClock.MatchString(st.Morning) || !reClock.MatchString(st.Evening) || !reClock.MatchString(st.WeekendTime) {
			return nil, fmt.Errorf("times must be HH:MM (24h)")
		}
		if st.Weekend != "sat" && st.Weekend != "sun" {
			return nil, fmt.Errorf("weekend must be sat or sun")
		}
		return json.Marshal(st)
	}
}

func accountValidators(cur AccountSettings) map[string]validator {
	return map[string]validator{
		"theme":                  enumOf("system", "light", "dark"),
		"accent":                 matching(reHexColor, "a hex color like #3b6cf6"),
		"density":                enumOf("comfortable", "compact"),
		"readingPane":            enumOf("right", "bottom", "off"),
		"conversationView":       boolean,
		"markReadOnOpen":         enumOf("immediately", "delay", "never"),
		"undoSendSeconds":        intOneOf(0, 5, 10, 20, 30),
		"remoteImages":           enumOf("block", "known", "allow"),
		"splitInbox":             boolean,
		"screener":               boolean,
		"swipeLeft":              enumOf(swipeActions...),
		"swipeRight":             enumOf(swipeActions...),
		"swipeLeftLong":          enumOf(append([]string{"same"}, swipeActions...)...),
		"swipeRightLong":         enumOf(append([]string{"same"}, swipeActions...)...),
		"shortcuts":              enumOf("default", "outlook", "off"),
		"sortBy":                 enumOf("date", "from", "subject", "size"),
		"sortOrder":              enumOf("desc", "asc"),
		"listLayout":             enumOf("rows", "columns"),
		"listColumns":            listColumns,
		"dateGroups":             boolean,
		"previewLines":           intOneOf(0, 1, 2, 3),
		"showAvatars":            boolean,
		"snoozeTimes":            snoozeTimes(cur.SnoozeTimes),
		"customShortcuts":        customShortcuts,
		"notifyMode":             enumOf("all", "vip", "people", "none"),
		"quietHours":             quietHours(cur.QuietHours),
		"notifyPreviewOnMobile":  boolean,
		"defaultReply":           enumOf("reply", "replyAll"),
		"sendShortcut":           enumOf("mod+enter", "enter"),
		"afterArchive":           enumOf("next", "previous", "list"),
		"language":               matching(reLanguage, `"system" or a BCP 47 language tag`),
		"timeFormat":             enumOf("system", "12h", "24h"),
		"aiEnabled":              boolean,
		"aiScreening":            enumOf("off", "rate", "spam"),
		"hubMailCopy":            enumOf("auto", "always"),
		"timeZone":               timeZone,
		"stripLinkTracking":      boolean,
		"warnExternalRecipients": boolean,
		"confirmBeforeSend":      boolean,
		"phishingReportAddress":  optionalEmail,
		"sendAndArchive":         boolean,
		"readReceipts":           enumOf("ask", "never"),
		"requestReadReceipts":    boolean,
		"nudges":                 boolean,
	}
}

var deviceValidators = map[string]validator{
	"notifications":    boolean,
	"sound":            boolean,
	"cacheDays":        intRange(1, 3650),
	"appLock":          boolean,
	"imagesThroughHub": boolean,
}

// applyPatch validates patch keys and merges them into overrides. Unknown
// keys are ignored (forward compatibility); null removes an override.
func applyPatch(overrides map[string]json.RawMessage, patch map[string]json.RawMessage, vs map[string]validator, scope string) error {
	keys := make([]string, 0, len(patch))
	for k := range patch {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, ok := vs[k]
		if !ok {
			continue
		}
		raw := patch[k]
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			delete(overrides, k)
			continue
		}
		norm, err := v(raw)
		if err != nil {
			return httpx.BadRequest("%s.%s %v", scope, k, err)
		}
		overrides[k] = norm
	}
	return nil
}

// mergeOverrides applies stored overrides on top of defaults. Invalid stored
// values (e.g. from an older version) are skipped.
func mergeOverrides[T any](def T, overrides map[string]json.RawMessage) T {
	out := def
	for k, raw := range overrides {
		patch, err := json.Marshal(map[string]json.RawMessage{k: raw})
		if err != nil {
			continue
		}
		tmp := out
		if err := json.Unmarshal(patch, &tmp); err == nil {
			out = tmp
		}
	}
	return out
}

func parseOverrides(s string) map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	if s != "" {
		_ = json.Unmarshal([]byte(s), &m)
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	return m
}

func accountOverrides(ctx context.Context, q queryer, userID string) (map[string]json.RawMessage, error) {
	var data string
	err := q.QueryRowContext(ctx, `SELECT data FROM account_settings WHERE user_id = ?`, userID).Scan(&data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return parseOverrides(data), nil
}

func deviceOverrides(ctx context.Context, q queryer, userID, deviceID string) (map[string]json.RawMessage, error) {
	var data string
	err := q.QueryRowContext(ctx, `SELECT settings FROM devices WHERE id = ? AND user_id = ?`, deviceID, userID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return parseOverrides(data), nil
}

func normalizeAccount(s AccountSettings) AccountSettings {
	if s.CustomShortcuts == nil {
		s.CustomShortcuts = map[string]string{}
	}
	return s
}

// accountSettings returns the merged account settings (cached).
func (p *Platform) accountSettings(ctx context.Context, userID string) (AccountSettings, error) {
	p.settingsMu.Lock()
	s, ok := p.settingsCache[userID]
	p.settingsMu.Unlock()
	if ok {
		return s, nil
	}
	ov, err := accountOverrides(ctx, p.d.Store.R, userID)
	if err != nil {
		return AccountSettings{}, err
	}
	s = normalizeAccount(mergeOverrides(DefaultAccountSettings(), ov))
	p.settingsMu.Lock()
	if len(p.settingsCache) > 10_000 {
		clear(p.settingsCache)
	}
	p.settingsCache[userID] = s
	p.settingsMu.Unlock()
	return s, nil
}

func (p *Platform) invalidateSettings(userID string) {
	p.settingsMu.Lock()
	delete(p.settingsCache, userID)
	p.settingsMu.Unlock()
}

func (p *Platform) deviceSettings(ctx context.Context, q queryer, userID, deviceID string) (DeviceSettings, error) {
	ov, err := deviceOverrides(ctx, q, userID, deviceID)
	if err != nil {
		return DeviceSettings{}, err
	}
	return mergeOverrides(DefaultDeviceSettings(), ov), nil
}

// AccountSetting implements core.SettingsReader: it decodes one account
// setting (by protocol key, e.g. "notifyMode") into dst, defaults applied.
func (p *Platform) AccountSetting(ctx context.Context, userID, key string, dst any) (bool, error) {
	s, err := p.accountSettings(ctx, userID)
	if err != nil {
		return false, err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return false, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return false, err
	}
	raw, ok := m[key]
	if !ok {
		return false, nil
	}
	if dst == nil {
		return true, nil
	}
	return true, json.Unmarshal(raw, dst)
}

// ─── handlers ───

func (p *Platform) settingsFor(ctx context.Context, userID, deviceID string) (Settings, error) {
	acct, err := p.accountSettings(ctx, userID)
	if err != nil {
		return Settings{}, err
	}
	dev, err := p.deviceSettings(ctx, p.d.Store.R, userID, deviceID)
	if err != nil {
		return Settings{}, err
	}
	return Settings{Account: acct, Device: dev}, nil
}

func (p *Platform) handleGetSettings(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	s, err := p.settingsFor(r.Context(), pr.UserID, pr.DeviceID)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, s)
}

func (p *Platform) handlePatchSettings(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Account map[string]json.RawMessage `json:"account"`
		Device  map[string]json.RawMessage `json:"device"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	var out Settings
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		aov, err := accountOverrides(ctx, tx, pr.UserID)
		if err != nil {
			return err
		}
		acct := normalizeAccount(mergeOverrides(DefaultAccountSettings(), aov))
		if len(req.Account) > 0 {
			if err := applyPatch(aov, req.Account, accountValidators(acct), "account"); err != nil {
				return err
			}
			b, _ := json.Marshal(aov)
			if _, err := tx.Exec(`INSERT INTO account_settings(user_id, data, updated_at) VALUES (?, ?, ?)
				ON CONFLICT(user_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`,
				pr.UserID, string(b), store.Now()); err != nil {
				return err
			}
			acct = normalizeAccount(mergeOverrides(DefaultAccountSettings(), aov))
			if err := p.d.Changes.Upsert(tx, pr.UserID, "settings", "account", acct); err != nil {
				return err
			}
			tx.OnCommit(func() { p.invalidateSettings(pr.UserID) })
		}
		dov, err := deviceOverrides(ctx, tx, pr.UserID, pr.DeviceID)
		if err != nil {
			return err
		}
		if len(req.Device) > 0 {
			if err := applyPatch(dov, req.Device, deviceValidators, "device"); err != nil {
				return err
			}
			b, _ := json.Marshal(dov)
			if _, err := tx.Exec(`UPDATE devices SET settings = ? WHERE id = ? AND user_id = ?`, string(b), pr.DeviceID, pr.UserID); err != nil {
				return err
			}
			if err := p.d.Changes.Upsert(tx, pr.UserID, "deviceSettings", pr.DeviceID, mergeOverrides(DefaultDeviceSettings(), dov)); err != nil {
				return err
			}
		}
		out = Settings{Account: acct, Device: mergeOverrides(DefaultDeviceSettings(), dov)}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}
