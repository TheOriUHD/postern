package imap

import (
	"context"
	"errors"
	"strings"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/sieve"
)

// Out-of-office and server filters over ManageSieve (managesieve.go).
//
// The responder is a marked block in the user's active script
// (internal/sieve): Postern edits only that block and never the rest. With
// no active script it creates and activates one named "postern". When the
// server's Sieve has "date" and "relational" the date range is part of the
// script; otherwise the block is written on or off and the Hub rewrites it
// at the range edges (mail/outofoffice.go calls SetVacation again).

var (
	_ provider.VacationResponder  = (*Adapter)(nil)
	_ provider.ServerFilterLister = (*Adapter)(nil)
)

// ownScriptName is the script Postern creates when none is active.
const ownScriptName = "postern"

// maxListedScripts bounds the scripts read for the server filters list.
const maxListedScripts = 10

// SetVacationAddresses sets the mailbox's own addresses for the Sieve
// vacation :addresses (the Hub passes its identities before SetVacation).
func (a *Adapter) SetVacationAddresses(addrs []string) { a.vacAddrs = addrs }

// VacationVia implements provider.VacationResponder.
func (a *Adapter) VacationVia() string { return "sieve" }

// GetVacation implements provider.VacationResponder.
func (a *Adapter) GetVacation(ctx context.Context) (*provider.Vacation, error) {
	c, err := a.openSieve(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if !c.caps.has("vacation") {
		return nil, &errNoSieve{"the server's Sieve has no vacation extension"}
	}
	scripts, err := c.listScripts()
	if err != nil {
		return nil, err
	}
	for _, s := range scripts {
		if !s.Active {
			continue
		}
		body, err := c.getScript(s.Name)
		if err != nil {
			return nil, err
		}
		st, ok := sieve.Read(body)
		if !ok {
			return &provider.Vacation{}, nil
		}
		return &provider.Vacation{Enabled: st.Enabled, Start: st.Start, End: st.End, Subject: st.Subject, Message: st.Message}, nil
	}
	return &provider.Vacation{}, nil
}

// SetVacation implements provider.VacationResponder.
func (a *Adapter) SetVacation(ctx context.Context, v provider.Vacation) error {
	c, err := a.openSieve(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if !c.caps.has("vacation") {
		return &errNoSieve{"the server's Sieve has no vacation extension"}
	}
	st := sieve.Settings{Enabled: v.Enabled, Start: v.Start.UTC(), End: v.End.UTC(), Subject: v.Subject, Message: v.Message}
	now := a.now()
	opts := sieve.BlockOptions{
		Addresses: a.vacAddrs,
		Dates:     c.caps.has("date", "relational"),
		Active:    v.Enabled && (v.Start.IsZero() || !now.Before(v.Start)) && (v.End.IsZero() || now.Before(v.End)),
	}
	scripts, err := c.listScripts()
	if err != nil {
		return err
	}
	for _, s := range scripts {
		if !s.Active {
			continue
		}
		body, err := c.getScript(s.Name)
		if err != nil {
			return err
		}
		if v.Enabled && sieve.HasOtherVacation(body) {
			return &provider.PermanentError{Err: errors.New("your active Sieve script \"" + s.Name +
				"\" already has a vacation rule of its own; turn that off at your mail provider first")}
		}
		opts.EOL = sieve.EOL(body)
		next := sieve.Insert(body, sieve.Block(st, opts))
		if next == body {
			return nil
		}
		return c.putScript(s.Name, next)
	}
	if !v.Enabled {
		return nil // no active script and nothing to answer: leave the account as it is
	}
	if err := c.putScript(ownScriptName, sieve.Block(st, opts)); err != nil {
		return err
	}
	return c.setActive(ownScriptName)
}

// ServerFilters implements provider.ServerFilterLister: the account's Sieve
// scripts with a rough summary of each. Hosts without ManageSieve: "none".
func (a *Adapter) ServerFilters(ctx context.Context) (string, []provider.ServerFilter, string, error) {
	c, err := a.openSieve(ctx)
	if errors.Is(err, provider.ErrNotSupported) {
		return "none", nil, "", nil
	}
	if err != nil {
		return "sieve", nil, "", err
	}
	defer c.Close()
	scripts, err := c.listScripts()
	if err != nil {
		return "sieve", nil, "", err
	}
	// The active script first.
	ordered := make([]sieveScript, 0, len(scripts))
	for _, s := range scripts {
		if s.Active {
			ordered = append(ordered, s)
		}
	}
	for _, s := range scripts {
		if !s.Active {
			ordered = append(ordered, s)
		}
	}
	out := make([]provider.ServerFilter, 0, len(ordered))
	for i, s := range ordered {
		sum := "Sieve script"
		if i < maxListedScripts {
			if body, err := c.getScript(s.Name); err == nil {
				sum = sieve.Summary(body)
			}
		}
		out = append(out, provider.ServerFilter{ID: s.Name, Name: s.Name, Summary: strings.TrimSpace(sum), Enabled: s.Active})
	}
	return "sieve", out, "", nil
}
