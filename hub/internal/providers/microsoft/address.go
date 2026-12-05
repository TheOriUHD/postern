package microsoft

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/oauth2"
)

// GraphMeURL is Microsoft Graph's profile of the signed-in user.
const GraphMeURL = "https://graph.microsoft.com/v1.0/me"

// guidRe matches a work or school (Entra ID) object id. Personal Microsoft
// accounts have a 16-digit hex id instead.
var guidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// consumerDomain: personal Microsoft mailboxes live on these domains.
func consumerDomain(addr string) bool {
	at := strings.LastIndexByte(addr, '@')
	if at < 0 {
		return false
	}
	d := addr[at+1:]
	for _, p := range []string{"outlook.", "hotmail.", "live.", "msn.", "windowslive.", "passport."} {
		if strings.HasPrefix(d, p) {
			return true
		}
	}
	return false
}

// generatedAlias: Microsoft gives accounts that sign in with a non-Microsoft
// address an alias like outlook_ef959a049f700fbf@outlook.com, often the
// primary one, that nobody writes to.
var generatedAlias = regexp.MustCompile(`^outlook_[0-9a-f]{16}@`)

type graphAddress struct {
	EmailAddress struct {
		Address string `json:"address"`
	} `json:"emailAddress"`
}

// MailboxAddress returns the address of the signed-in user's mailbox.
//
// Work and school accounts: Graph's mail (primary SMTP address), else the
// user principal name. Personal accounts: their sign-in name can be any
// address (often a Gmail one) while the mailbox is an Outlook.com address,
// and Graph reports only the sign-in name. There the Outlook.com address the
// newest inbox mail is sent to wins; then the From address of the newest sent
// message; the sign-in name is the last resort. Microsoft's generated
// outlook_<hex> alias only wins when nothing else is found.
func MailboxAddress(ctx context.Context, client *http.Client, tok *oauth2.Token, meURL string) (string, error) {
	if meURL == "" {
		meURL = GraphMeURL
	}
	var me struct {
		ID   string `json:"id"`
		Mail string `json:"mail"`
		UPN  string `json:"userPrincipalName"`
	}
	if err := getJSON(ctx, client, tok, meURL, &me); err != nil {
		return "", fmt.Errorf("graph /me: %w", err)
	}
	signIn := strings.ToLower(strings.TrimSpace(me.Mail))
	if !strings.Contains(signIn, "@") {
		signIn = strings.ToLower(strings.TrimSpace(me.UPN))
	}
	if !strings.Contains(signIn, "@") {
		signIn = ""
	}
	if guidRe.MatchString(me.ID) {
		return signIn, nil
	}
	base := strings.TrimRight(meURL, "/")

	// 1. The Outlook.com address the newest inbox mail is addressed to.
	var inbox struct {
		Value []struct {
			To []graphAddress `json:"toRecipients"`
			Cc []graphAddress `json:"ccRecipients"`
		} `json:"value"`
	}
	q := url.Values{"$top": {"50"}, "$select": {"toRecipients,ccRecipients"}, "$orderby": {"receivedDateTime desc"}}
	counts := map[string]int{}
	if getJSON(ctx, client, tok, base+"/mailFolders/inbox/messages?"+q.Encode(), &inbox) == nil {
		for _, m := range inbox.Value {
			for _, r := range append(m.To, m.Cc...) {
				if a := strings.ToLower(strings.TrimSpace(r.EmailAddress.Address)); consumerDomain(a) {
					counts[a]++
				}
			}
		}
	}
	// 2. The From addresses of the newest sent mail.
	var sent struct {
		Value []struct {
			From graphAddress `json:"from"`
		} `json:"value"`
	}
	q = url.Values{"$top": {"10"}, "$select": {"from"}, "$orderby": {"sentDateTime desc"}}
	var sentFrom []string
	if getJSON(ctx, client, tok, base+"/mailFolders/sentitems/messages?"+q.Encode(), &sent) == nil {
		for _, m := range sent.Value {
			if a := strings.ToLower(strings.TrimSpace(m.From.EmailAddress.Address)); strings.Contains(a, "@") {
				sentFrom = append(sentFrom, a)
			}
		}
	}
	pick := func(generated bool) string {
		best, n := "", 0
		for a, c := range counts {
			if generatedAlias.MatchString(a) != generated {
				continue
			}
			if c > n || (c == n && a < best) {
				best, n = a, c
			}
		}
		if best != "" {
			return best
		}
		for _, a := range sentFrom {
			if generatedAlias.MatchString(a) == generated {
				return a
			}
		}
		return ""
	}
	if a := pick(false); a != "" {
		return a, nil
	}
	if signIn != "" {
		return signIn, nil
	}
	return pick(true), nil
}

func getJSON(ctx context.Context, client *http.Client, tok *oauth2.Token, u string, out any) error {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	tok.SetAuthHeader(req)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
