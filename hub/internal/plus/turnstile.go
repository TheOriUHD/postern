package plus

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// verifyTurnstile checks a Cloudflare Turnstile token when Turnstile is on
// (POSTERN_PLUS_TURNSTILE_SECRET).
func (s *Service) verifyTurnstile(ctx context.Context, tok, ip string) error {
	if s.cfg.TurnstileSecret == "" {
		return nil
	}
	fail := apiErr(400, "turnstile_failed", "The check that you're a person didn't pass. Try again.")
	if tok == "" {
		return fail
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	form := url.Values{"secret": {s.cfg.TurnstileSecret}, "response": {tok}, "remoteip": {ip}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://challenges.cloudflare.com/turnstile/v0/siteverify", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.log.Warn("turnstile unreachable", "err", err)
		return apiErr(503, "turnstile_failed", "The check that you're a person couldn't run. Try again in a moment.")
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil || !out.Success {
		return fail
	}
	return nil
}
