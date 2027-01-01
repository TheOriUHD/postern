package compose

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"

	"github.com/emersion/go-smtp"

	"postern/hub/internal/provider"
)

// refusal is an API provider's answer (restutil.HTTPError).
type refusal interface {
	error
	Refusal() (status int, message string)
}

// failureText says why a message did not go out, for the person who wrote it:
// what happened and what to do, with the server's own words where it gave any.
// Never the text of a Go error. (English; translated by the caller.)
func failureText(err error) string {
	reason, status := "", 0
	var se *smtp.SMTPError
	if errors.As(err, &se) {
		reason = serverWords(se.Message)
	} else if r, ok := errors.AsType[refusal](err); ok {
		st, msg := r.Refusal()
		reason, status = serverWords(msg), st
	}
	low := strings.ToLower(reason)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(low, w) {
				return true
			}
		}
		return false
	}
	var re *provider.RecipientError
	var ne net.Error
	switch {
	case errors.As(err, &re) && se != nil && se.Code >= 500:
		if reason == "" {
			return fmt.Sprintf("The mail server doesn't accept %s. Nothing was sent to anyone. Correct the address and send again.", re.Address)
		}
		return fmt.Sprintf("The mail server doesn't accept %s (%s). Nothing was sent to anyone. Correct the address and send again.", re.Address, reason)
	case se != nil && (se.Code == 552 && !has("quota", "full") || se.EnhancedCode == smtp.EnhancedCode{5, 3, 4}),
		status == http.StatusRequestEntityTooLarge, has("message size exceeds", "message too large", "exceeds the size", "exceeds size limit"):
		return "This message is too large for your mail provider. Remove attachments or send them as links, then send again."
	case has("quota", "mailbox full", "mailbox is full", "over quota"):
		return "Your mailbox is full, so your mail provider doesn't send anything. Free up space and send again."
	case isRateLimit(err), has("too many messages", "sending limit", "limit exceeded", "rate limit"):
		return "Your mail provider limits how much you can send right now."
	case has("spam", "blocked", "blacklist", "blocklist", "policy", "reputation"):
		return fmt.Sprintf("Your mail provider refused this message as suspicious (%s).", reason)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "Your mail server didn't answer in time."
	case isConnection(err):
		return "Your mail server can't be reached right now."
	case reason != "" && provider.IsPermanent(err):
		return fmt.Sprintf("Your mail provider refused this message: %s", reason)
	case provider.IsPermanent(err):
		return "Your mail provider refused this message."
	case reason != "":
		return fmt.Sprintf("Your mail provider can't take this message right now: %s", reason)
	}
	return "Your mail provider can't take this message right now."
}

func isRateLimit(err error) bool {
	var rl *provider.RateLimitError
	return errors.As(err, &rl)
}

func isConnection(err error) bool {
	var op *net.OpError
	var dns *net.DNSError
	return errors.As(err, &op) || errors.As(err, &dns) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// serverWords is what a server wrote, on one short line without the codes and
// links that say nothing to a person.
func serverWords(s string) string {
	fields := strings.Fields(s)
	out := fields[:0]
	for _, f := range fields {
		if strings.HasPrefix(f, "http://") || strings.HasPrefix(f, "https://") {
			continue
		}
		if len(out) == 0 && strings.Trim(f, "0123456789.-") == "" {
			continue
		}
		out = append(out, f)
	}
	return truncate(strings.Trim(strings.Join(out, " "), " .;,"), 160)
}
