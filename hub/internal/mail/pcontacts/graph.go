package pcontacts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const graphSelect = "id,displayName,givenName,surname,emailAddresses,businessPhones,homePhones,mobilePhone,companyName,jobTitle,homeAddress,businessAddress,otherAddress,birthday"

type graphAddress struct {
	Street          string `json:"street"`
	City            string `json:"city"`
	State           string `json:"state"`
	CountryOrRegion string `json:"countryOrRegion"`
	PostalCode      string `json:"postalCode"`
}

type graphContact struct {
	ID             string `json:"id"`
	DisplayName    string `json:"displayName"`
	GivenName      string `json:"givenName"`
	Surname        string `json:"surname"`
	EmailAddresses []struct {
		Address string `json:"address"`
	} `json:"emailAddresses"`
	BusinessPhones  []string      `json:"businessPhones"`
	HomePhones      []string      `json:"homePhones"`
	MobilePhone     string        `json:"mobilePhone"`
	CompanyName     string        `json:"companyName"`
	JobTitle        string        `json:"jobTitle"`
	HomeAddress     *graphAddress `json:"homeAddress"`
	BusinessAddress *graphAddress `json:"businessAddress"`
	OtherAddress    *graphAddress `json:"otherAddress"`
	Birthday        string        `json:"birthday"`
}

// Microsoft reads the whole contacts folder through Microsoft Graph. base is
// normally "https://graph.microsoft.com/v1.0", userPath "/me" or
// "/users/{email}"; hc must add the OAuth token. The result is always Full.
func Microsoft(ctx context.Context, hc *http.Client, base, userPath, cursor string) (Result, error) {
	_ = cursor // always a full read; the caller replaces what it stored
	base = strings.TrimRight(base, "/")
	bu, err := url.Parse(base)
	if err != nil || bu.Host == "" {
		return Result{}, fmt.Errorf("pcontacts: bad Graph base %q", base)
	}
	q := url.Values{}
	q.Set("$top", "500")
	q.Set("$select", graphSelect)
	next := base + userPath + "/contacts?" + q.Encode()
	res := Result{Full: true}
	for range 10000 {
		var page struct {
			Value    []graphContact `json:"value"`
			NextLink string         `json:"@odata.nextLink"`
		}
		if err := getJSON(ctx, hc, next, nil, &page); err != nil {
			return Result{}, err
		}
		for i := range page.Value {
			c := graphCard(&page.Value[i])
			if c.RemoteID != "" && len(c.Emails) > 0 && len(res.Cards) < maxCards {
				res.Cards = append(res.Cards, c)
			}
		}
		if page.NextLink == "" {
			return res, nil
		}
		nu, err := url.Parse(page.NextLink)
		if err != nil || !sameOrigin(nu, bu) {
			return Result{}, fmt.Errorf("pcontacts: refusing Graph nextLink to another origin (%s)", hostOf(nu))
		}
		next = page.NextLink
	}
	return Result{}, errors.New("pcontacts: too many Graph pages")
}

func hostOf(u *url.URL) string {
	if u == nil {
		return "?"
	}
	return u.Host
}

func graphCard(g *graphContact) Card {
	c := Card{RemoteID: g.ID, Company: strings.TrimSpace(g.CompanyName), JobTitle: strings.TrimSpace(g.JobTitle)}
	c.Name = strings.TrimSpace(g.DisplayName)
	if c.Name == "" {
		c.Name = joinNonEmpty(" ", g.GivenName, g.Surname)
	}
	var emails []string
	for _, e := range g.EmailAddresses {
		emails = append(emails, e.Address)
	}
	c.Emails = cleanEmails(emails)
	for _, p := range g.BusinessPhones {
		c.Phones = addLabeled(c.Phones, "work", p)
	}
	for _, p := range g.HomePhones {
		c.Phones = addLabeled(c.Phones, "home", p)
	}
	c.Phones = addLabeled(c.Phones, "mobile", g.MobilePhone)
	for _, a := range []struct {
		label string
		a     *graphAddress
	}{{"work", g.BusinessAddress}, {"home", g.HomeAddress}, {"other", g.OtherAddress}} {
		if a.a == nil {
			continue
		}
		line := joinNonEmpty(", ", oneLine(a.a.Street), joinNonEmpty(" ", a.a.PostalCode, a.a.City), a.a.State, a.a.CountryOrRegion)
		c.Addresses = addLabeled(c.Addresses, a.label, line)
	}
	c.Birthday = normDate(g.Birthday)
	return c
}
