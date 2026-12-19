package automation

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/text/language"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/sanitize"
)

// Translation: POST /api/v1/ai/translate {messageId, target} translates one
// message's text (its quoted history and signature left out) with the
// user's AI provider. Device engines send the text they hold to the Hub, as
// for the other AI requests.

const (
	aiMaxTranslateChars  = 20000
	aiTranslateMaxTokens = 8192
)

// sourceLine is the first line of the model's answer: "lang: de".
var sourceLine = regexp.MustCompile(`(?i)^\s*lang(?:uage)?\s*:\s*([a-z]{2,3}(?:-[a-z0-9]{2,8})*)\s*$`)

func (s *Service) handleTranslate(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		MessageID string `json:"messageId"`
		Target    string `json:"target"`
		Content   string `json:"content,omitempty"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	tag, err := language.Parse(strings.TrimSpace(in.Target))
	if err != nil || in.Target == "" {
		return httpx.BadRequest("target must be a language tag such as \"de\" or \"en\"")
	}
	if in.MessageID == "" && strings.TrimSpace(in.Content) == "" {
		return httpx.BadRequest("messageId is required")
	}
	text := strings.TrimSpace(in.Content)
	if text == "" {
		if text, err = s.translatableText(r, p.UserID, in.MessageID); err != nil {
			return err
		}
	}
	if s.client() {
		var out map[string]any
		body := map[string]any{"messageId": in.MessageID, "target": tag.String(), "content": text}
		if err := s.control.HubJSON(r.Context(), http.MethodPost, "/api/v1/ai/translate", body, &out); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) {
				return he
			}
			return &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
				Message: "Couldn't reach the Hub for AI assist. Try again when you're online.", Err: err}
		}
		return httpx.OK(w, out)
	}
	c, err := s.aiClientFor(r.Context(), p.UserID, taskSummary)
	if err != nil {
		return err
	}
	c.maxTokens = aiTranslateMaxTokens
	system := "You translate emails for the user of a mail client. " + untrustedNote +
		" Translate the email the user sends into the language with the BCP 47 code \"" + tag.String() + "\". On the first line write only" +
		" \"lang: \" and the BCP 47 code of the email's original language (for example \"lang: fr\"). Then an empty line," +
		" then the translation as plain text: keep the paragraphs, lists and line breaks, translate everything and add" +
		" nothing (no notes, no preamble)."
	answer, err := s.complete(r.Context(), c, system, "<email>\n"+capRunes(text, aiMaxTranslateChars)+"\n</email>")
	if err != nil {
		return err
	}
	out := struct {
		Text           string `json:"text"`
		SourceLanguage string `json:"sourceLanguage,omitempty"`
	}{Text: answer}
	if first, rest, ok := strings.Cut(answer, "\n"); ok {
		if m := sourceLine.FindStringSubmatch(first); m != nil {
			if t, err := language.Parse(m[1]); err == nil {
				out.SourceLanguage = t.String()
			}
			out.Text = strings.TrimSpace(rest)
		}
	}
	return httpx.OK(w, out)
}

// translatableText is a message's text without its quoted history and
// signature.
func (s *Service) translatableText(r *http.Request, userID, messageID string) (string, error) {
	c, err := s.core.MessageContent(r.Context(), userID, messageID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return "", httpx.NotFound("Message")
		}
		return "", httpx.Internal(err)
	}
	text := c.Text
	if strings.TrimSpace(text) == "" && c.HTML != "" {
		text = mimebuild.HTMLToText(c.HTML)
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if i := sanitize.QuoteLine(text); i > 0 {
		text = strings.Join(strings.Split(text, "\n")[:i], "\n")
	}
	text = StripQuoted(text)
	if text == "" {
		return "", httpx.BadRequest("This message has no text to translate.")
	}
	return text, nil
}
