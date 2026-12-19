package compose

import (
	"strings"
	"time"

	"postern/hub/internal/i18n"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
)

// plainQuoteBlock is quoteBlock for a plain-text draft (COMPOSE-HTML.md §7),
// in the same order: an empty line for the user's text, the signature as
// "-- \n<text>", then "On …, … wrote:" and the original with every line
// prefixed "> " (or, for a forward, the forward header and the original as
// it is). sig is the signature block as quoteBlock gets it ("" for none).
func plainQuoteBlock(mode string, loc i18n.Locale, zone *time.Location, sig string, below bool, msg *mailapi.Message, date time.Time, original string) string {
	tr := func(s string) string { return i18n.T(loc.Lang, s) }
	var b strings.Builder
	b.WriteString("\n\n")
	// HTMLToText already writes the "-- " line for a signature block.
	t := strings.TrimLeft(mimebuild.HTMLToText(sig), "\n")
	t = strings.TrimSpace(strings.TrimPrefix(t, "-- \n"))
	signature := func() {
		if t != "" {
			b.WriteString("-- \n")
			b.WriteString(t)
			b.WriteString("\n\n")
		}
	}
	if !below {
		signature()
	}
	if mode == "forward" {
		b.WriteString(tr("---------- Forwarded message ---------") + "\n")
		b.WriteString(tr("From:") + " " + formatPerson(msg.From) + "\n")
		if !date.IsZero() {
			b.WriteString(tr("Date:") + " " + loc.DateTime(date, zone) + "\n")
		}
		b.WriteString(tr("Subject:") + " " + msg.Subject + "\n")
		if len(msg.To) > 0 {
			b.WriteString(tr("To:") + " " + formatPeople(msg.To) + "\n")
		}
		if len(msg.Cc) > 0 {
			b.WriteString(tr("Cc:") + " " + formatPeople(msg.Cc) + "\n")
		}
		b.WriteString("\n")
		b.WriteString(original)
		b.WriteString("\n")
		if below {
			b.WriteString("\n")
			signature()
		}
		return b.String()
	}
	attribution := i18n.T(loc.Lang, "On %s, %s wrote:", loc.DateTime(date, zone), formatPerson(msg.From))
	if date.IsZero() {
		attribution = i18n.T(loc.Lang, "%s wrote:", formatPerson(msg.From))
	}
	b.WriteString(attribution + "\n")
	b.WriteString(quoteLines(original))
	if below {
		b.WriteString("\n\n")
		signature()
	}
	return b.String()
}

// quoteLines prefixes every line with "> " (">" alone on an empty line), so
// a line already quoted becomes "> > x".
func quoteLines(t string) string {
	if t == "" {
		return ""
	}
	var b strings.Builder
	for _, l := range strings.Split(t, "\n") {
		if l == "" {
			b.WriteString(">\n")
			continue
		}
		b.WriteString("> " + l + "\n")
	}
	return b.String()
}

// originalText returns the original body as plain text for quoting: its
// text part, or its HTML converted to text.
func originalText(c *mailapi.Content) string {
	t := c.Text
	if strings.TrimSpace(t) == "" && strings.TrimSpace(c.HTML) != "" {
		t = mimebuild.HTMLToText(c.HTML)
	}
	t = strings.ReplaceAll(strings.ReplaceAll(t, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(strings.Trim(t, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}
