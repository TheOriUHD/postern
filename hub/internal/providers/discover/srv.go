package discover

import (
	"context"
	"strings"
	"sync"

	"postern/hub/internal/provider"
)

// srvRecord is one usable SRV answer.
type srvRecord struct {
	host string
	port int
}

// lookupSRV returns the first usable target for _service._tcp.domain. A
// single target of "." means the service is explicitly unavailable.
func (d *Discoverer) lookupSRV(ctx context.Context, service, domain string) (srvRecord, bool) {
	ctx, cancel := d.stepContext(ctx)
	defer cancel()
	_, addrs, err := d.resolver.LookupSRV(ctx, service, "tcp", domain)
	if err != nil || len(addrs) == 0 {
		return srvRecord{}, false
	}
	// net.Resolver orders by priority and randomizes by weight; keep the
	// order but make sure the lowest priority comes first for fake resolvers.
	best := -1
	for i, a := range addrs {
		host := strings.ToLower(strings.TrimSuffix(a.Target, "."))
		if host == "" || a.Port == 0 || !validServerHost(host) {
			continue
		}
		if best < 0 || a.Priority < addrs[best].Priority {
			best = i
		}
	}
	if best < 0 {
		return srvRecord{}, false
	}
	return srvRecord{host: strings.ToLower(strings.TrimSuffix(addrs[best].Target, ".")), port: int(addrs[best].Port)}, true
}

// srv implements RFC 6186 (and RFC 8314 implicit-TLS submission) lookups.
func (d *Discoverer) srv(ctx context.Context, domain string) (provider.DiscoverResult, bool) {
	services := []string{"imaps", "imap", "submissions", "submission"}
	found := make([]srvRecord, len(services))
	ok := make([]bool, len(services))
	var wg sync.WaitGroup
	for i, s := range services {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found[i], ok[i] = d.lookupSRV(ctx, s, domain)
		}()
	}
	wg.Wait()

	var imapCfg, smtpCfg *provider.ServerConfig
	switch {
	case ok[0]:
		imapCfg = &provider.ServerConfig{Host: found[0].host, Port: found[0].port, Security: provider.SecurityTLS}
	case ok[1]:
		imapCfg = &provider.ServerConfig{Host: found[1].host, Port: found[1].port, Security: provider.SecurityStartTLS}
	default:
		return provider.DiscoverResult{}, false
	}
	help := "Settings from the domain's DNS service records."
	switch {
	case ok[2]:
		smtpCfg = &provider.ServerConfig{Host: found[2].host, Port: found[2].port, Security: provider.SecurityTLS}
	case ok[3]:
		sec := provider.SecurityStartTLS
		if found[3].port == 465 {
			sec = provider.SecurityTLS
		}
		smtpCfg = &provider.ServerConfig{Host: found[3].host, Port: found[3].port, Security: sec}
	default:
		smtpCfg = &provider.ServerConfig{Host: "smtp." + domain, Port: 587, Security: provider.SecurityStartTLS}
		help += " No submission record was found; the SMTP server is a guess."
	}
	if imapCfg.Port == 993 {
		imapCfg.Security = provider.SecurityTLS
	}
	return applyHostKind(provider.DiscoverResult{
		Kind:         provider.KindIMAP,
		Label:        "IMAP",
		AuthMethods:  []provider.AuthMethod{provider.AuthPassword},
		IMAP:         imapCfg,
		SMTP:         smtpCfg,
		UsernameHint: phEmail,
		Help:         help,
		Source:       "srv",
	}), true
}
