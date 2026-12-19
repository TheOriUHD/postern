package automation

import (
	"context"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
)

// "Test against recent mail" (RULES-PLAN.md §3.2).

// ruleTestRequest is protocol RuleTestRequest: a rule definition (saved or
// not). Only query and mailboxIds are required by old clients.
type ruleTestRequest struct {
	Query          string                  `json:"query"`
	MailboxIDs     []string                `json:"mailboxIds"`
	Conditions     []mailapi.RuleCondition `json:"conditions"`
	Exceptions     []mailapi.RuleCondition `json:"exceptions"`
	Match          string                  `json:"match"`
	Mode           string                  `json:"mode"`
	Actions        mailapi.RuleActions     `json:"actions"`
	Steps          []mailapi.RuleStep      `json:"steps"`
	StopProcessing bool                    `json:"stopProcessing"`
	// Trigger (batch 2I): "older" age conditions are fine on periodic and
	// manual rules.
	Trigger string `json:"trigger"`
}

// RuleTestMessage is protocol RuleTestMessage.
type RuleTestMessage struct {
	MessageID string          `json:"messageId"`
	ThreadID  string          `json:"threadId"`
	MailboxID string          `json:"mailboxId"`
	Subject   string          `json:"subject"`
	From      mailapi.Address `json:"from"`
	Date      string          `json:"date"`
	Matched   bool            `json:"matched"`
	// Undecided: the rule needs the body, which could not be loaded.
	Undecided bool             `json:"undecided,omitempty"`
	Actions   []RuleTestAction `json:"actions"`
}

// RuleTestAction is protocol RuleTestAction.
type RuleTestAction struct {
	Action  string `json:"action"`
	Summary string `json:"summary"`
	Outcome string `json:"outcome"` // simulated | skipped
	Detail  string `json:"detail,omitempty"`
}

// testBodyBudget bounds body fetches of one test request.
const testBodyBudget = 15 * time.Second

func (s *Service) handleTestRule(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in ruleTestRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	rule := mailapi.Rule{ID: "test", Name: "Test", Enabled: true, Query: strings.TrimSpace(in.Query), MailboxIDs: in.MailboxIDs,
		Conditions: in.Conditions, Exceptions: in.Exceptions, Match: in.Match, Mode: in.Mode, Actions: in.Actions, Steps: in.Steps,
		StopProcessing: in.StopProcessing, Trigger: in.Trigger}
	rule.Normalize()
	if in.Mode == "" {
		rule.Mode = mailapi.RuleModeLive
	}
	if err := rulematch.ValidateRule(&rule); err != nil {
		return httpx.BadRequest("%s", err.Error())
	}
	hasConds := len(rule.Conditions) > 0 || len(rule.Exceptions) > 0
	if rule.Query == "" && len(rule.Conditions) == 0 {
		return httpx.BadRequest("A rule needs a search query or a condition")
	}
	out := map[string]any{"count": 0, "sample": []mailapi.ThreadSummary{}}
	if rule.Query != "" {
		total, threads, _, err := s.core.SearchThreads(r.Context(), p.UserID, rule.Query, rule.MailboxIDs, testSampleSize)
		if err != nil {
			return queryError(err)
		}
		if threads == nil {
			threads = []mailapi.ThreadSummary{}
		}
		if len(threads) > testSampleSize {
			threads = threads[:testSampleSize]
		}
		if !hasConds {
			out["count"], out["sample"] = total, threads
		}
	}
	msgs, err := s.testRecent(r.Context(), p.UserID, &rule)
	if err != nil {
		return err
	}
	if hasConds {
		n := 0
		for _, m := range msgs {
			if m.Matched {
				n++
			}
		}
		out["count"] = n
	}
	out["messages"], out["scanned"] = msgs, len(msgs)
	return httpx.OK(w, out)
}

// testRecent evaluates a rule against the newest testRecentSize messages
// and lists, for each, whether it matches and what would run. Nothing is
// changed and nothing is logged.
func (s *Service) testRecent(ctx context.Context, userID string, rule *mailapi.Rule) ([]RuleTestMessage, error) {
	ids, err := s.core.RecentMessageIDs(ctx, userID, rule.MailboxIDs, testRecentSize)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	rms, err := s.core.RuleMessages(ctx, userID, ids)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	byID := make(map[string]*mailapi.RuleMessage, len(rms))
	for i := range rms {
		byID[rms[i].Message.ID] = &rms[i]
	}
	crs := s.compileRulesUncached([]mailapi.Rule{*rule})
	if len(crs) == 0 {
		return nil, httpx.BadRequest("The rule's conditions are invalid")
	}
	cr := crs[0]
	loc := s.location(ctx, userID)
	bodyCtx, cancel := context.WithTimeout(ctx, testBodyBudget)
	defer cancel()
	out := make([]RuleTestMessage, 0, len(ids))
	for _, id := range ids {
		rm := byID[id]
		if rm == nil {
			continue
		}
		m := &rm.Message
		tm := RuleTestMessage{MessageID: m.ID, ThreadID: m.ThreadID, MailboxID: m.MailboxID, Subject: m.Subject, From: m.From,
			Date: m.Date, Actions: []RuleTestAction{}}
		in := rulematch.NewInput(rm, loc)
		res := cr.c.Eval(in)
		if res == rulematch.Unknown && bodyCtx.Err() == nil {
			if c, err := s.core.MessageContent(bodyCtx, userID, m.ID); err == nil {
				in.SetBody(c)
				res = cr.c.Eval(in)
			}
		}
		if res == rulematch.Unknown {
			tm.Undecided = true
			out = append(out, tm)
			continue
		}
		if res == rulematch.True && rule.Query != "" {
			ok, err := s.core.MatchMessage(ctx, userID, rule.Query, m.ID)
			if err != nil {
				return nil, queryError(err)
			}
			if !ok {
				res = rulematch.False
			}
		}
		if res == rulematch.True {
			tm.Matched = true
			b := s.newBatch(userID)
			b.preview = true
			p := &msgPlan{prefix: "test:"}
			s.planRule(ctx, b, p, rule, rm, func(ctx context.Context) (*mailapi.Content, error) {
				return s.core.MessageContent(ctx, userID, m.ID)
			})
			for _, e := range b.acts {
				tm.Actions = append(tm.Actions, RuleTestAction{Action: e.row.Action, Summary: e.row.Summary, Outcome: e.row.Outcome, Detail: e.row.Detail})
			}
		}
		out = append(out, tm)
	}
	return out, nil
}

// compileRulesUncached compiles without touching the cache (unsaved rules).
func (s *Service) compileRulesUncached(rules []mailapi.Rule) []*compiledRule {
	out := make([]*compiledRule, 0, len(rules))
	for i := range rules {
		c, err := rulematch.Compile(&rules[i])
		if err != nil {
			continue
		}
		out = append(out, &compiledRule{rule: &rules[i], c: c})
	}
	return out
}
