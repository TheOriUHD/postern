package pcontacts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

const (
	googlePersonFields = "names,emailAddresses,phoneNumbers,organizations,addresses,birthdays,metadata"
	googleOtherMask    = "names,emailAddresses,phoneNumbers"
)

type googleCursor struct {
	C string `json:"c"`
	O string `json:"o"`
}

type gPerson struct {
	ResourceName string `json:"resourceName"`
	Metadata     struct {
		Deleted bool `json:"deleted"`
	} `json:"metadata"`
	Names []struct {
		Metadata struct {
			Primary bool `json:"primary"`
		} `json:"metadata"`
		DisplayName string `json:"displayName"`
	} `json:"names"`
	EmailAddresses []struct {
		Value string `json:"value"`
	} `json:"emailAddresses"`
	PhoneNumbers []struct {
		Value         string `json:"value"`
		Type          string `json:"type"`
		FormattedType string `json:"formattedType"`
	} `json:"phoneNumbers"`
	Organizations []struct {
		Name  string `json:"name"`
		Title string `json:"title"`
	} `json:"organizations"`
	Addresses []struct {
		FormattedValue string `json:"formattedValue"`
		Type           string `json:"type"`
		FormattedType  string `json:"formattedType"`
		StreetAddress  string `json:"streetAddress"`
		PostalCode     string `json:"postalCode"`
		City           string `json:"city"`
		Region         string `json:"region"`
		Country        string `json:"country"`
	} `json:"addresses"`
	Birthdays []struct {
		Date *struct {
			Year  int `json:"year"`
			Month int `json:"month"`
			Day   int `json:"day"`
		} `json:"date"`
		Text string `json:"text"`
	} `json:"birthdays"`
}

type gPage struct {
	Connections   []gPerson `json:"connections"`
	OtherContacts []gPerson `json:"otherContacts"`
	NextPageToken string    `json:"nextPageToken"`
	NextSyncToken string    `json:"nextSyncToken"`
}

var errExpiredSync = errors.New("pcontacts: sync token expired")

// Google reads connections and other contacts from the People API. base is
// normally "https://people.googleapis.com"; hc must add the OAuth token.
func Google(ctx context.Context, hc *http.Client, base, cursor string) (Result, error) {
	base = strings.TrimRight(base, "/")
	var cur googleCursor
	if cursor != "" && json.Unmarshal([]byte(cursor), &cur) != nil {
		cur = googleCursor{}
	}
	if cur.C == "" || cur.O == "" {
		cur = googleCursor{}
	}
	res, err := googleSync(ctx, hc, base, cur)
	if errors.Is(err, errExpiredSync) && cur != (googleCursor{}) {
		res, err = googleSync(ctx, hc, base, googleCursor{})
	}
	return res, err
}

func googleSync(ctx context.Context, hc *http.Client, base string, cur googleCursor) (Result, error) {
	full := cur == googleCursor{}
	conn, cTok, err := googleList(ctx, hc, base, false, cur.C)
	if err != nil {
		return Result{}, err
	}
	other, oTok, err := googleList(ctx, hc, base, true, cur.O)
	if err != nil {
		return Result{}, err
	}
	res := Result{Full: full}
	if cTok != "" && oTok != "" {
		b, _ := json.Marshal(googleCursor{C: cTok, O: oTok})
		res.Cursor = string(b)
	}
	for _, list := range [][]gPerson{conn, other} {
		for i := range list {
			p := &list[i]
			if p.ResourceName == "" {
				continue
			}
			var c Card
			if !p.Metadata.Deleted {
				c = googleCard(p)
				c.Other = strings.HasPrefix(p.ResourceName, "otherContacts/")
				if c.Other {
					c.WebURL = ""
				}
			}
			if len(c.Emails) == 0 {
				if !full {
					res.Deleted = append(res.Deleted, p.ResourceName)
				}
				continue
			}
			if len(res.Cards) < maxCards {
				res.Cards = append(res.Cards, c)
			}
		}
	}
	return res, nil
}

// googleList pages through one list and returns its persons and next sync token.
func googleList(ctx context.Context, hc *http.Client, base string, other bool, syncToken string) ([]gPerson, string, error) {
	var all []gPerson
	pageToken := ""
	for range 1000 {
		q := url.Values{}
		path := "/v1/people/me/connections"
		if other {
			path = "/v1/otherContacts"
			q.Set("readMask", googleOtherMask)
		} else {
			q.Set("personFields", googlePersonFields)
		}
		q.Set("pageSize", "1000")
		q.Set("requestSyncToken", "true")
		if syncToken != "" {
			q.Set("syncToken", syncToken)
		}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		req, err := http.NewRequest(http.MethodGet, base+path+"?"+q.Encode(), nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Accept", "application/json")
		status, _, body, err := fetch(ctx, hc, req, pageLimit)
		if err != nil {
			return nil, "", err
		}
		if !ok(status) {
			if syncToken != "" && googleExpired(status, body) {
				return nil, "", errExpiredSync
			}
			return nil, "", httpError(status, body)
		}
		var page gPage
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, "", err
		}
		all = append(all, page.Connections...)
		all = append(all, page.OtherContacts...)
		if page.NextPageToken == "" {
			return all, page.NextSyncToken, nil
		}
		pageToken = page.NextPageToken
	}
	return nil, "", errors.New("pcontacts: too many Google pages")
}

func googleExpired(status int, body []byte) bool {
	if status == http.StatusGone {
		return true
	}
	if status != http.StatusBadRequest {
		return false
	}
	s := string(body)
	return strings.Contains(s, "EXPIRED_SYNC_TOKEN") ||
		strings.Contains(strings.ToLower(s), "sync token is expired") ||
		httpError(status, body).Code == "FAILED_PRECONDITION"
}

func googleCard(p *gPerson) Card {
	c := Card{RemoteID: p.ResourceName}
	for _, n := range p.Names {
		if n.DisplayName != "" && (c.Name == "" || n.Metadata.Primary) {
			c.Name = strings.TrimSpace(n.DisplayName)
			if n.Metadata.Primary {
				break
			}
		}
	}
	var emails []string
	for _, e := range p.EmailAddresses {
		emails = append(emails, e.Value)
	}
	c.Emails = cleanEmails(emails)
	for _, ph := range p.PhoneNumbers {
		label := ph.Type
		if label == "" {
			label = ph.FormattedType
		}
		c.Phones = addLabeled(c.Phones, label, ph.Value)
	}
	if len(p.Organizations) > 0 {
		c.Company = strings.TrimSpace(p.Organizations[0].Name)
		c.JobTitle = strings.TrimSpace(p.Organizations[0].Title)
	}
	for _, a := range p.Addresses {
		line := oneLine(a.FormattedValue)
		if line == "" {
			line = joinNonEmpty(", ", a.StreetAddress, joinNonEmpty(" ", a.PostalCode, a.City), a.Region, a.Country)
		}
		label := a.Type
		if label == "" {
			label = a.FormattedType
		}
		c.Addresses = addLabeled(c.Addresses, label, line)
	}
	for _, b := range p.Birthdays {
		if b.Date != nil {
			if s := dateString(b.Date.Year, b.Date.Month, b.Date.Day); s != "" {
				c.Birthday = s
				break
			}
		}
		if s := normDate(b.Text); s != "" {
			c.Birthday = s
			break
		}
	}
	if id, found := strings.CutPrefix(p.ResourceName, "people/"); found && id != "" {
		c.WebURL = "https://contacts.google.com/person/" + id
	}
	return c
}
