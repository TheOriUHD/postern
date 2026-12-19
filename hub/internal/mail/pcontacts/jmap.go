package pcontacts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	jmapCore     = "urn:ietf:params:jmap:core"
	jmapContacts = "urn:ietf:params:jmap:contacts"
)

// JMAP reads all ContactCards (RFC 9553 JSContact) of the session's primary
// contacts account. authorization is sent verbatim as the Authorization
// header, only to sessionURL's origin. The result is always Full.
func JMAP(ctx context.Context, hc *http.Client, sessionURL, authorization, cursor string) (Result, error) {
	_ = cursor // always a full read
	su, err := url.Parse(sessionURL)
	if err != nil || su.Host == "" {
		return Result{}, fmt.Errorf("pcontacts: bad JMAP session URL %q", sessionURL)
	}
	hdr := http.Header{}
	if authorization != "" {
		hdr.Set("Authorization", authorization)
	}
	var sess struct {
		Capabilities    map[string]json.RawMessage `json:"capabilities"`
		PrimaryAccounts map[string]string          `json:"primaryAccounts"`
		APIURL          string                     `json:"apiUrl"`
	}
	if err := getJSON(ctx, hc, sessionURL, hdr, &sess); err != nil {
		return Result{}, err
	}
	if _, has := sess.Capabilities[jmapContacts]; !has {
		return Result{}, ErrNoAddressBook
	}
	account := sess.PrimaryAccounts[jmapContacts]
	if account == "" {
		return Result{}, ErrNoAddressBook
	}
	au, err := su.Parse(sess.APIURL)
	if err != nil || sess.APIURL == "" || !sameOrigin(au, su) {
		return Result{}, fmt.Errorf("pcontacts: refusing JMAP apiUrl on another origin (%s)", hostOf(au))
	}
	call := map[string]any{
		"using":       []string{jmapCore, jmapContacts},
		"methodCalls": []any{[]any{"ContactCard/get", map[string]any{"accountId": account, "ids": nil}, "0"}},
	}
	var resp struct {
		MethodResponses [][]json.RawMessage `json:"methodResponses"`
	}
	if err := postJSON(ctx, hc, au.String(), hdr, call, &resp, davLimit); err != nil {
		return Result{}, err
	}
	for _, mr := range resp.MethodResponses {
		if len(mr) < 2 {
			continue
		}
		var name string
		_ = json.Unmarshal(mr[0], &name)
		if name == "error" {
			var e struct {
				Type        string `json:"type"`
				Description string `json:"description"`
			}
			_ = json.Unmarshal(mr[1], &e)
			if e.Type == "accountNotSupportedByMethod" || e.Type == "unknownMethod" {
				return Result{}, ErrNoAddressBook
			}
			return Result{}, fmt.Errorf("pcontacts: JMAP error %s %s", e.Type, e.Description)
		}
		if name != "ContactCard/get" {
			continue
		}
		var got struct {
			List []json.RawMessage `json:"list"`
		}
		if err := json.Unmarshal(mr[1], &got); err != nil {
			return Result{}, err
		}
		res := Result{Full: true}
		for _, raw := range got.List {
			c, err := jsContactCard(raw)
			if err != nil || c.RemoteID == "" || len(c.Emails) == 0 {
				continue
			}
			if len(res.Cards) < maxCards {
				res.Cards = append(res.Cards, c)
			}
		}
		return res, nil
	}
	return Result{}, errors.New("pcontacts: JMAP answer without ContactCard/get")
}

type jsComponent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// jsContactCard maps one JSContact Card.
func jsContactCard(raw json.RawMessage) (Card, error) {
	var j struct {
		ID   string `json:"id"`
		Name *struct {
			Full       string        `json:"full"`
			Components []jsComponent `json:"components"`
		} `json:"name"`
		Emails        json.RawMessage `json:"emails"`
		Phones        json.RawMessage `json:"phones"`
		Organizations json.RawMessage `json:"organizations"`
		Titles        json.RawMessage `json:"titles"`
		Addresses     json.RawMessage `json:"addresses"`
		Anniversaries json.RawMessage `json:"anniversaries"`
	}
	if err := json.Unmarshal(raw, &j); err != nil {
		return Card{}, err
	}
	c := Card{RemoteID: j.ID}
	if j.Name != nil {
		c.Name = strings.TrimSpace(j.Name.Full)
		if c.Name == "" {
			var parts []string
			for _, p := range j.Name.Components {
				if p.Kind != "separator" {
					parts = append(parts, p.Value)
				}
			}
			c.Name = joinNonEmpty(" ", parts...)
		}
	}
	var emails []string
	for _, v := range orderedValues(j.Emails) {
		var e struct {
			Address string `json:"address"`
		}
		if json.Unmarshal(v, &e) == nil {
			emails = append(emails, e.Address)
		}
	}
	c.Emails = cleanEmails(emails)
	for _, v := range orderedValues(j.Phones) {
		var p struct {
			Number   string          `json:"number"`
			Contexts map[string]bool `json:"contexts"`
			Features map[string]bool `json:"features"`
		}
		if json.Unmarshal(v, &p) == nil {
			c.Phones = addLabeled(c.Phones, jsLabel(p.Contexts, p.Features), strings.TrimPrefix(p.Number, "tel:"))
		}
	}
	for _, v := range orderedValues(j.Organizations) {
		var o struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(v, &o) == nil && strings.TrimSpace(o.Name) != "" {
			c.Company = strings.TrimSpace(o.Name)
			break
		}
	}
	for _, v := range orderedValues(j.Titles) {
		var t struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		}
		if json.Unmarshal(v, &t) == nil && strings.TrimSpace(t.Name) != "" {
			if c.JobTitle == "" || t.Kind == "title" {
				c.JobTitle = strings.TrimSpace(t.Name)
			}
			if t.Kind != "role" {
				break
			}
		}
	}
	for _, v := range orderedValues(j.Addresses) {
		var a struct {
			Full       string          `json:"full"`
			Components []jsComponent   `json:"components"`
			Contexts   map[string]bool `json:"contexts"`
		}
		if json.Unmarshal(v, &a) != nil {
			continue
		}
		line := oneLine(a.Full)
		if line == "" {
			line = jsAddressLine(a.Components)
		}
		c.Addresses = addLabeled(c.Addresses, jsLabel(a.Contexts, nil), line)
	}
	for _, v := range orderedValues(j.Anniversaries) {
		var a struct {
			Kind string          `json:"kind"`
			Date json.RawMessage `json:"date"`
		}
		if json.Unmarshal(v, &a) == nil && a.Kind == "birth" {
			if s := jsDate(a.Date); s != "" {
				c.Birthday = s
				break
			}
		}
	}
	return c, nil
}

func jsLabel(contexts, features map[string]bool) string {
	if features["mobile"] {
		return "mobile"
	}
	if contexts["work"] {
		return "work"
	}
	if contexts["private"] {
		return "home"
	}
	for _, f := range []string{"fax", "pager", "voice", "text"} {
		if features[f] {
			if f == "voice" || f == "text" {
				break
			}
			return f
		}
	}
	return ""
}

func jsAddressLine(comps []jsComponent) string {
	var street []string
	var postcode, locality, region, country string
	for _, p := range comps {
		switch p.Kind {
		case "postcode":
			postcode = p.Value
		case "locality":
			locality = p.Value
		case "region":
			region = p.Value
		case "country":
			country = p.Value
		case "separator", "district", "subdistrict", "landmark":
		default:
			street = append(street, p.Value)
		}
	}
	return joinNonEmpty(", ", joinNonEmpty(" ", street...), joinNonEmpty(" ", postcode, locality), region, country)
}

// jsDate accepts "YYYY-MM-DD", a PartialDate {year,month,day} or a Timestamp {utc}.
func jsDate(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return normDate(s)
	}
	var d struct {
		Year  int    `json:"year"`
		Month int    `json:"month"`
		Day   int    `json:"day"`
		UTC   string `json:"utc"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return ""
	}
	if d.UTC != "" {
		return normDate(d.UTC)
	}
	return dateString(d.Year, d.Month, d.Day)
}

// orderedValues returns the values of a JSON object in document order (JSContact
// uses id-keyed maps; keeping order keeps the user's first email first).
func orderedValues(raw json.RawMessage) []json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []json.RawMessage
	for dec.More() {
		if _, err := dec.Token(); err != nil {
			return out
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return out
		}
		out = append(out, v)
	}
	return out
}
