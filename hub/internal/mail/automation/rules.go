package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/store"
)

// rulesDeviceID is the device ID rule actions are executed with.
const rulesDeviceID = "rules"

const (
	maxRuleQueryLen = 2000
	applyLimit      = 10000
	applyChunk      = 100
	testSampleSize  = 20
	testRecentSize  = 50
)

var validCategories = map[string]bool{"": true, "people": true, "notifications": true, "newsletters": true}

type rulePatch struct {
	ID             string                   `json:"id"` // client-generated id (create only)
	Name           *string                  `json:"name"`
	Enabled        *bool                    `json:"enabled"`
	Query          *string                  `json:"query"`
	MailboxIDs     *[]string                `json:"mailboxIds"`
	Conditions     *[]mailapi.RuleCondition `json:"conditions"`
	Exceptions     *[]mailapi.RuleCondition `json:"exceptions"`
	Match          *string                  `json:"match"`
	Mode           *string                  `json:"mode"`
	Actions        *mailapi.RuleActions     `json:"actions"`
	Steps          *[]mailapi.RuleStep      `json:"steps"`
	StopProcessing *bool                    `json:"stopProcessing"`
	SortOrder      *int                     `json:"sortOrder"`
	// Batch 2I (triggers.go).
	Trigger         *string      `json:"trigger"`
	IntervalMinutes *int         `json:"intervalMinutes"`
	FolderIDs       *[]string    `json:"folderIds"`
	QuickStep       optQuickStep `json:"quickStep"`
}

const ruleCols = `id, name, enabled, query, mailbox_ids, actions, stop_processing, sort_order, match_count, last_matched_at, created_at,
	conditions, exceptions, match_mode, mode, steps, updated_at, trigger_kind, interval_minutes, folder_ids, last_run_at, quick_step`

func scanRule(sc interface{ Scan(...any) error }) (*mailapi.Rule, error) {
	var r mailapi.Rule
	var enabled, stop int
	var mbx, acts, conds, excs, steps string
	var last, lastRun, quick sql.NullString
	var folders string
	if err := sc.Scan(&r.ID, &r.Name, &enabled, &r.Query, &mbx, &acts, &stop, &r.SortOrder, &r.MatchCount, &last, &r.CreatedAt,
		&conds, &excs, &r.Match, &r.Mode, &steps, &r.UpdatedAt, &r.Trigger, &r.IntervalMinutes, &folders, &lastRun, &quick); err != nil {
		return nil, err
	}
	scanTriggerCols(&r, folders, lastRun, quick)
	r.Enabled, r.StopProcessing, r.LastMatchedAt = enabled != 0, stop != 0, last.String
	_ = json.Unmarshal([]byte(mbx), &r.MailboxIDs)
	_ = json.Unmarshal([]byte(acts), &r.Actions)
	_ = json.Unmarshal([]byte(conds), &r.Conditions)
	_ = json.Unmarshal([]byte(excs), &r.Exceptions)
	_ = json.Unmarshal([]byte(steps), &r.Steps)
	r.Normalize()
	// The compiled-matcher cache key: exactly what Compile reads.
	r.Fingerprint = r.Match + "\x00" + conds + "\x00" + excs
	return &r, nil
}

// ruleJSONCols returns the JSON columns of a rule.
func ruleJSONCols(r *mailapi.Rule) (mbx, acts, conds, excs, steps string) {
	b1, _ := json.Marshal(r.MailboxIDs)
	b2, _ := json.Marshal(r.Actions)
	b3, _ := json.Marshal(r.Conditions)
	b4, _ := json.Marshal(r.Exceptions)
	b5, _ := json.Marshal(r.Steps)
	return string(b1), string(b2), string(b3), string(b4), string(b5)
}

func (s *Service) listRules(ctx context.Context, userID string) ([]mailapi.Rule, error) {
	return s.queryRules(ctx, `SELECT `+ruleCols+` FROM automation_rules WHERE user_id = ? ORDER BY sort_order, created_at`, userID)
}

func (s *Service) enabledRules(ctx context.Context, userID string) ([]mailapi.Rule, error) {
	if s.client() {
		// Device engine (the Hub is away, DIRECT-MODE.md §11.3): the rules
		// mirrored from the Hub.
		src, ok := s.control.(mailapi.RulesSource)
		if !ok {
			return []mailapi.Rule{}, nil
		}
		all, err := src.MirroredRules(ctx)
		if err != nil {
			return nil, err
		}
		out := []mailapi.Rule{}
		for _, r := range all {
			if r.Enabled {
				r.Normalize()
				out = append(out, r)
			}
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].SortOrder != out[j].SortOrder {
				return out[i].SortOrder < out[j].SortOrder
			}
			return out[i].CreatedAt < out[j].CreatedAt
		})
		return out, nil
	}
	// The Hub keeps each user's enabled rules in memory: the new-mail path
	// does no rules query. Every rule write invalidates (invalidateRules);
	// the generation check keeps a load that raced a write out of the cache.
	s.rulesMu.Lock()
	if rules, ok := s.rulesCache[userID]; ok {
		s.rulesMu.Unlock()
		return rules, nil
	}
	gen := s.rulesGen[userID]
	s.rulesMu.Unlock()
	rules, err := s.queryRules(ctx, `SELECT `+ruleCols+` FROM automation_rules WHERE user_id = ? AND enabled = 1 ORDER BY sort_order, created_at`, userID)
	if err != nil {
		return nil, err
	}
	s.rulesMu.Lock()
	if s.rulesGen[userID] == gen {
		s.rulesCache[userID] = rules
	}
	s.rulesMu.Unlock()
	return rules, nil
}

// invalidateRules drops a user's cached rules (after any rule write).
func (s *Service) invalidateRules(userID string) {
	s.rulesMu.Lock()
	s.rulesGen[userID]++
	delete(s.rulesCache, userID)
	s.rulesMu.Unlock()
}

func (s *Service) queryRules(ctx context.Context, q string, args ...any) ([]mailapi.Rule, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []mailapi.Rule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Service) loadRule(ctx context.Context, q querier, userID, id string) (*mailapi.Rule, error) {
	r, err := scanRule(q.QueryRowContext(ctx, `SELECT `+ruleCols+` FROM automation_rules WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.NotFound("Rule")
	}
	if err != nil {
		return nil, httpx.Internal(err)
	}
	return r, nil
}

// validateQuery parses the query through Core (SearchThreads with limit 0).
// An empty query is allowed when the rule has conditions.
func (s *Service) validateQuery(ctx context.Context, userID, query string, mailboxIDs []string, hasConditions bool) error {
	q := strings.TrimSpace(query)
	if q == "" {
		if hasConditions {
			return nil
		}
		return httpx.BadRequest("A rule needs a search query or a condition")
	}
	if len(q) > maxRuleQueryLen {
		return httpx.BadRequest("The query is too long")
	}
	if _, _, _, err := s.core.SearchThreads(ctx, userID, q, mailboxIDs, 0); err != nil {
		return queryError(err)
	}
	return nil
}

// queryError maps a SearchThreads error: parser errors become 400 with the
// parser's message; API errors of 500 and above pass through.
func queryError(err error) error {
	var he *httpx.Error
	if errors.As(err, &he) {
		if he.Status >= 500 {
			return he
		}
		return httpx.BadRequest("Invalid query: %s", he.Message)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return httpx.Internal(err)
	}
	return httpx.BadRequest("Invalid query: %v", err)
}

func (s *Service) validateRule(ctx context.Context, userID string, r *mailapi.Rule) error {
	r.Name = strings.TrimSpace(r.Name)
	r.Query = strings.TrimSpace(r.Query)
	if r.Name == "" {
		return httpx.BadRequest("A rule needs a name")
	}
	if len(r.Name) > 200 {
		return httpx.BadRequest("The rule name is too long")
	}
	seen := map[string]bool{}
	mbx := []string{}
	for _, id := range r.MailboxIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := s.core.MailboxEmail(ctx, userID, id); err != nil {
			if errors.Is(err, mailapi.ErrNotFound) {
				return httpx.BadRequest("Unknown mailbox %q", id)
			}
			return httpx.Internal(err)
		}
		mbx = append(mbx, id)
	}
	r.MailboxIDs = mbx
	a := &r.Actions
	if !validCategories[a.Category] {
		return httpx.BadRequest("Invalid category %q", a.Category)
	}
	if a.Notify != "" && a.Notify != "always" && a.Notify != "never" {
		return httpx.BadRequest("notify must be \"always\" or \"never\"")
	}
	tags := []string{}
	seenTag := map[string]bool{}
	for _, t := range a.AddTagIDs {
		if t != "" && !seenTag[t] {
			seenTag[t] = true
			tags = append(tags, t)
		}
	}
	a.AddTagIDs = tags
	if len(a.AddTagIDs) == 0 {
		a.AddTagIDs = nil
	}
	r.Normalize()
	if r.Mode == "" {
		r.Mode = mailapi.RuleModeLive
	}
	if err := s.validateTrigger(ctx, userID, r); err != nil {
		return err
	}
	if err := rulematch.ValidateRule(r); err != nil {
		return httpx.BadRequest("%s", err.Error())
	}
	if !rulematch.HasLegacyAction(*a) && len(r.Steps) == 0 {
		return httpx.BadRequest("A rule needs at least one action")
	}
	if err := s.checkOwnTargets(ctx, userID, r); err != nil {
		return err
	}
	// Manual rules (Quick Steps) need no query or condition.
	return s.validateQuery(ctx, userID, r.Query, r.MailboxIDs, len(r.Conditions) > 0 || r.Trigger == mailapi.TriggerManual)
}

func (s *Service) handleListRules(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	rules, err := s.listRules(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, map[string]any{"rules": rules})
}

func (s *Service) handleCreateRule(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in rulePatch
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	id := in.ID
	if id != "" {
		if !ids.Valid(id, ids.Rule) {
			return httpx.BadRequest("Invalid id %q", id)
		}
		var owner string
		if err := s.d.Store.R.QueryRowContext(r.Context(), `SELECT user_id FROM automation_rules WHERE id = ?`, id).Scan(&owner); err == nil {
			if owner != p.UserID {
				return httpx.Conflict("This id is already in use", nil)
			}
			existing, err := s.loadRule(r.Context(), s.d.Store.R, p.UserID, id)
			if err != nil {
				return err
			}
			return httpx.OK(w, existing) // repeated create (offline-first replay)
		}
	} else {
		id = s.newID(ids.Rule)
	}
	rule := mailapi.Rule{ID: id, Enabled: true, MailboxIDs: []string{}}
	applyPatch(&rule, &in)
	if in.Mode == nil {
		// New rules that send start in test mode (RULES-PLAN.md §2.6).
		rule.Mode = mailapi.RuleModeLive
		if rulematch.HasSending(rule.Steps) && rule.Trigger != mailapi.TriggerManual {
			// (New manual rules start live: the user starts them by hand.)
			rule.Mode = mailapi.RuleModeTest
		}
	}
	if err := s.validateRule(r.Context(), p.UserID, &rule); err != nil {
		return err
	}
	if err := s.insertRule(r.Context(), p.UserID, &rule, in.SortOrder == nil); err != nil {
		return txErr(err)
	}
	return httpx.OK(w, rule)
}

// insertRule stores a validated new rule (appended after the user's rules
// when appendLast) and records the change for sync.
func (s *Service) insertRule(ctx context.Context, userID string, rule *mailapi.Rule, appendLast bool) error {
	rule.CreatedAt = store.FormatTime(s.now())
	rule.UpdatedAt = rule.CreatedAt
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if appendLast {
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort_order) + 1, 0) FROM automation_rules WHERE user_id = ?`,
				userID).Scan(&rule.SortOrder); err != nil {
				return err
			}
		}
		mbx, acts, conds, excs, steps := ruleJSONCols(rule)
		folders, quick := triggerJSONCols(rule)
		if _, err := tx.Exec(`INSERT INTO automation_rules(id, user_id, name, enabled, query, mailbox_ids, actions, stop_processing,
			sort_order, match_count, last_matched_at, created_at, updated_at, conditions, exceptions, match_mode, mode, steps,
			trigger_kind, interval_minutes, folder_ids, quick_step)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rule.ID, userID, rule.Name, boolInt(rule.Enabled), rule.Query, mbx, acts, boolInt(rule.StopProcessing),
			rule.SortOrder, rule.CreatedAt, rule.UpdatedAt, conds, excs, rule.Match, rule.Mode, steps,
			rule.Trigger, rule.IntervalMinutes, folders, quick); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, userID, "rule", rule.ID, *rule)
	})
	s.invalidateRules(userID)
	return err
}

func applyPatch(r *mailapi.Rule, in *rulePatch) {
	if in.Name != nil {
		r.Name = *in.Name
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	if in.Query != nil {
		r.Query = *in.Query
	}
	if in.MailboxIDs != nil {
		r.MailboxIDs = append([]string{}, (*in.MailboxIDs)...)
	}
	if in.Actions != nil {
		r.Actions = *in.Actions
	}
	if in.Conditions != nil {
		r.Conditions = append([]mailapi.RuleCondition{}, (*in.Conditions)...)
	}
	if in.Exceptions != nil {
		r.Exceptions = append([]mailapi.RuleCondition{}, (*in.Exceptions)...)
	}
	if in.Match != nil {
		r.Match = *in.Match
	}
	if in.Mode != nil {
		r.Mode = *in.Mode
	}
	if in.Steps != nil {
		r.Steps = append([]mailapi.RuleStep{}, (*in.Steps)...)
	}
	if in.StopProcessing != nil {
		r.StopProcessing = *in.StopProcessing
	}
	if in.SortOrder != nil {
		r.SortOrder = *in.SortOrder
	}
	applyTriggerPatch(r, in)
}

func (s *Service) handleUpdateRule(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in rulePatch
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	cur, err := s.loadRule(r.Context(), s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	wasSending := rulematch.HasSending(cur.Steps)
	applyPatch(cur, &in)
	if in.Mode == nil && !wasSending && rulematch.HasSending(cur.Steps) && cur.Trigger != mailapi.TriggerManual {
		// Adding a sending step puts the rule into test mode until the
		// user switches it to live on purpose.
		cur.Mode = mailapi.RuleModeTest
	}
	if err := s.validateRule(r.Context(), p.UserID, cur); err != nil {
		return err
	}
	var out mailapi.Rule
	err = s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		mbx, acts, conds, excs, steps := ruleJSONCols(cur)
		folders, quick := triggerJSONCols(cur)
		res, err := tx.Exec(`UPDATE automation_rules SET name = ?, enabled = ?, query = ?, mailbox_ids = ?, actions = ?, stop_processing = ?,
			sort_order = ?, updated_at = ?, conditions = ?, exceptions = ?, match_mode = ?, mode = ?, steps = ?,
			trigger_kind = ?, interval_minutes = ?, folder_ids = ?, quick_step = ? WHERE id = ? AND user_id = ?`,
			cur.Name, boolInt(cur.Enabled), cur.Query, mbx, acts, boolInt(cur.StopProcessing), cur.SortOrder, store.FormatTime(s.now()),
			conds, excs, cur.Match, cur.Mode, steps, cur.Trigger, cur.IntervalMinutes, folders, quick, cur.ID, p.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.NotFound("Rule")
		}
		rr, err := s.loadRule(r.Context(), tx, p.UserID, cur.ID)
		if err != nil {
			return err
		}
		out = *rr
		return s.d.Changes.Upsert(tx, p.UserID, "rule", out.ID, out)
	})
	s.invalidateRules(p.UserID)
	if err != nil {
		return txErr(err)
	}
	return httpx.OK(w, out)
}

func (s *Service) handleDeleteRule(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM automation_rules WHERE id = ? AND user_id = ?`, id, p.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // already gone: deletes are idempotent
		}
		return s.d.Changes.Delete(tx, p.UserID, "rule", id)
	})
	s.invalidateRules(p.UserID)
	if err != nil {
		return txErr(err)
	}
	return httpx.NoContent(w)
}

func (s *Service) handleApplyRule(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	out, err := s.applyRule(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

// ApplyResult is the answer of POST /rules/{id}/apply.
type ApplyResult struct {
	// Matched is the number of conversations the rule matched.
	Matched int `json:"matched"`
	// Simulated: the rule is in Test mode; nothing was changed.
	Simulated bool `json:"simulated,omitempty"`
	// NotRun lists the actions and step types of the rule that never run on
	// mail you already have (sending, calling out, removing for good, inbox
	// tab, notifications), in rule order.
	NotRun []string `json:"notRun"`
	// NothingToApply: none of the rule's actions runs on existing mail, so
	// nothing was matched or changed.
	NothingToApply bool `json:"nothingToApply,omitempty"`
}

// runsOnExistingMail reports the steps "Apply to mail I already have" runs:
// the ones that only change the mailbox and can be undone. Steps that send,
// call out, notify or remove mail for good run only on new mail, where the
// user watches them happen one message at a time.
func runsOnExistingMail(st mailapi.RuleStep) bool {
	switch st.Type {
	case mailapi.StepMarkUnread, mailapi.StepUnflag, mailapi.StepCopy:
		return true
	case mailapi.StepDelete:
		return !st.Permanent
	}
	return false
}

// hasMailboxAction reports legacy actions that change the mailbox (all but
// the inbox tab and the notification choice).
func hasMailboxAction(a mailapi.RuleActions) bool {
	return a.Archive || a.MarkRead || a.Flag || a.Trash || a.Spam || len(a.AddTagIDs) > 0 || a.MoveToFolderID != ""
}

// notRunOnExisting lists what of a rule doesn't run on existing mail.
func notRunOnExisting(r *mailapi.Rule) []string {
	out := []string{}
	add := func(k string) {
		if !contains(out, k) {
			out = append(out, k)
		}
	}
	if r.Actions.Category != "" {
		add("category")
	}
	if r.Actions.Notify != "" {
		add("notify")
	}
	for _, st := range r.Steps {
		if !runsOnExistingMail(st) {
			add(rulematch.StepKey(st))
		}
	}
	return out
}

// applyRule runs a rule on existing matching mail ("Save and apply to mail
// I already have"): its legacy mailbox actions on the matching
// conversations, and its mailbox steps (mark unread, remove star, move to
// Trash, copy) on each matching message through the rule engine, so they
// show in Rule activity with Undo. Steps that send, call out, notify or
// remove mail for good never run on old mail; they are listed in NotRun.
// When nothing of the rule runs on old mail, nothing is matched and
// NothingToApply says so. A rule in test mode only counts. Rules with
// conditions are matched message by message over the newest applyLimit
// candidates; conditions that need a body that is not stored count as no
// match.
func (s *Service) applyRule(ctx context.Context, userID, id string) (*ApplyResult, error) {
	var rule *mailapi.Rule
	var err error
	if s.client() {
		rule, err = s.hubRule(ctx, id)
	} else {
		rule, err = s.loadRule(ctx, s.d.Store.R, userID, id)
	}
	if err != nil {
		return nil, err
	}
	rule.Normalize()
	out := &ApplyResult{Simulated: rule.Mode == mailapi.RuleModeTest, NotRun: notRunOnExisting(rule)}
	steps := false
	for _, st := range rule.Steps {
		steps = steps || runsOnExistingMail(st)
	}
	legacy := hasMailboxAction(rule.Actions)
	if !legacy && !steps {
		out.NothingToApply = true
		return out, nil
	}
	threadIDs, msgIDs, err := s.existingMatches(ctx, userID, rule, applyLimit)
	if err != nil {
		return nil, err
	}
	out.Matched = len(threadIDs)
	if out.Simulated || len(threadIDs) == 0 {
		return out, nil
	}
	if legacy {
		nonce := s.newID("rap")
		for i := 0; i < len(threadIDs); i += applyChunk {
			end := min(i+applyChunk, len(threadIDs))
			cmds := threadCommands(fmt.Sprintf("%s:%d", nonce, i/applyChunk), rule.Actions, threadIDs[i:end])
			if len(cmds) == 0 {
				break
			}
			results, err := s.core.Exec(ctx, userID, rulesDeviceID, cmds)
			if err != nil {
				return nil, httpx.Internal(err)
			}
			logFailures(s, results)
		}
	}
	if steps {
		if err := s.applySteps(ctx, userID, rule, msgIDs); err != nil {
			return nil, err
		}
	}
	if !s.client() {
		err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			return s.recordMatchesTx(ctx, tx, userID, map[string]int{rule.ID: len(threadIDs)})
		})
		if err != nil {
			s.log.Warn("record rule matches", "err", err)
		}
	}
	return out, nil
}

// triggerExistingMail marks activity of "Apply to mail I already have".
const triggerExistingMail = "existingMail"

// applySteps runs a rule's existing-mail steps on matched messages through
// the engine (activity, undo, idempotent per message and step: a message
// the step already ran on when it arrived is not handled twice).
func (s *Service) applySteps(ctx context.Context, userID string, rule *mailapi.Rule, msgIDs []string) error {
	r := *rule
	r.Actions = mailapi.RuleActions{} // ran thread by thread above
	runID := s.newID("rap")
	for i := 0; i < len(msgIDs); i += applyChunk {
		rms, err := s.core.RuleMessages(ctx, userID, msgIDs[i:min(i+applyChunk, len(msgIDs))])
		if err != nil {
			return httpx.Internal(err)
		}
		b := s.newBatch(userID)
		b.trigger, b.existing, b.runID = triggerExistingMail, true, runID
		for j := range rms {
			rm := &rms[j]
			mid := rm.Message.ID
			getContent := func(ctx context.Context) (*mailapi.Content, error) { return s.core.MessageContent(ctx, userID, mid) }
			p := &msgPlan{prefix: "rules:" + mid + ":"}
			s.planRule(ctx, b, p, &r, rm, getContent)
			s.finishMessage(b, p, rm)
		}
		s.commit(ctx, b, nil)
	}
	return nil
}

// existingMatches returns the conversations (newest first, at most limit)
// and the messages in them that match the rule's query and conditions.
func (s *Service) existingMatches(ctx context.Context, userID string, rule *mailapi.Rule, limit int) ([]string, []string, error) {
	if len(rule.Conditions) > 0 || len(rule.Exceptions) > 0 {
		return s.matchingMessages(ctx, userID, rule, limit)
	}
	_, threads, mids, err := s.core.SearchThreads(ctx, userID, rule.Query, rule.MailboxIDs, limit)
	if err != nil {
		return nil, nil, queryError(err)
	}
	threadIDs := make([]string, 0, len(threads))
	for _, t := range threads {
		threadIDs = append(threadIDs, t.ID)
	}
	if len(rule.Steps) == 0 {
		return threadIDs, nil, nil
	}
	keep := make(map[string]bool, len(threadIDs))
	for _, t := range threadIDs {
		keep[t] = true
	}
	var msgIDs []string
	for i := 0; i < len(mids); i += 500 {
		rms, err := s.core.RuleMessages(ctx, userID, mids[i:min(i+500, len(mids))])
		if err != nil {
			return nil, nil, httpx.Internal(err)
		}
		for _, rm := range rms {
			if keep[rm.Message.ThreadID] {
				msgIDs = append(msgIDs, rm.Message.ID)
			}
		}
	}
	return threadIDs, msgIDs, nil
}

// matchingMessages returns the threads and messages of the newest
// candidate messages (the query's matches, or recent mail without a query)
// that match the rule's conditions without fetching bodies.
func (s *Service) matchingMessages(ctx context.Context, userID string, rule *mailapi.Rule, limit int) ([]string, []string, error) {
	cr, err := rulematch.Compile(rule)
	if err != nil {
		return nil, nil, httpx.BadRequest("%s", err.Error())
	}
	var ids []string
	if rule.Query != "" {
		_, _, mids, err := s.core.SearchThreads(ctx, userID, rule.Query, rule.MailboxIDs, 0)
		if err != nil {
			return nil, nil, queryError(err)
		}
		ids = mids
	} else if ids, err = s.core.RecentMessageIDs(ctx, userID, rule.MailboxIDs, limit); err != nil {
		return nil, nil, httpx.Internal(err)
	}
	if len(ids) > limit {
		ids = ids[:limit]
	}
	loc := s.location(ctx, userID)
	seen := map[string]bool{}
	var threads, msgs []string
	for i := 0; i < len(ids); i += 500 {
		rms, err := s.core.RuleMessages(ctx, userID, ids[i:min(i+500, len(ids))])
		if err != nil {
			return nil, nil, httpx.Internal(err)
		}
		byID := make(map[string]*mailapi.RuleMessage, len(rms))
		for j := range rms {
			byID[rms[j].Message.ID] = &rms[j]
		}
		for _, id := range ids[i:min(i+500, len(ids))] {
			rm := byID[id]
			if rm == nil || !inScope(*rule, rm.Message.MailboxID) {
				continue
			}
			if cr.Eval(rulematch.NewInput(rm, loc)) == rulematch.True {
				msgs = append(msgs, rm.Message.ID)
				if !seen[rm.Message.ThreadID] {
					seen[rm.Message.ThreadID] = true
					threads = append(threads, rm.Message.ThreadID)
				}
			}
		}
	}
	return threads, msgs, nil
}

// hubRule fetches a rule definition from the Hub (client mode: rules are
// Hub-owned, applying one runs against this engine's mail).
func (s *Service) hubRule(ctx context.Context, id string) (*mailapi.Rule, error) {
	var out struct {
		Rules []mailapi.Rule `json:"rules"`
	}
	if err := s.control.HubJSON(ctx, http.MethodGet, "/api/v1/rules", nil, &out); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Status < 500 {
			return nil, he
		}
		// The Hub is away: use the mirrored definition.
		if src, ok := s.control.(mailapi.RulesSource); ok {
			if rules, merr := src.MirroredRules(ctx); merr == nil {
				for i := range rules {
					if rules[i].ID == id {
						return &rules[i], nil
					}
				}
				return nil, httpx.NotFound("Rule")
			}
		}
		if he != nil {
			return nil, he
		}
		return nil, &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
			Message: "Couldn't reach the Hub. Try again when you're online.", Err: err}
	}
	for i := range out.Rules {
		if out.Rules[i].ID == id {
			return &out.Rules[i], nil
		}
	}
	return nil, httpx.NotFound("Rule")
}

func logFailures(s *Service, results []mailapi.CommandResult) {
	for _, r := range results {
		if !r.OK && r.Error != nil {
			s.log.Warn("rule action failed", "command", r.ID, "code", r.Error.Code, "message", r.Error.Message)
		}
	}
}

// threadCommands turns a rule's actions into thread-level commands (apply).
func threadCommands(prefix string, a mailapi.RuleActions, threadIDs []string) []mailapi.Command {
	if len(threadIDs) == 0 {
		return nil
	}
	p := "rule-apply:" + prefix + ":"
	var out []mailapi.Command
	for _, tag := range a.AddTagIDs {
		out = append(out, mailapi.Command{ID: p + "tag:" + tag, Type: "thread.tag", ThreadIDs: threadIDs, TagID: tag, Add: mailapi.Bool(true)})
	}
	if a.MarkRead {
		out = append(out, mailapi.Command{ID: p + "read", Type: "thread.markRead", ThreadIDs: threadIDs, Read: mailapi.Bool(true)})
	}
	if a.Flag {
		out = append(out, mailapi.Command{ID: p + "flag", Type: "thread.flag", ThreadIDs: threadIDs, Flagged: mailapi.Bool(true)})
	}
	switch {
	case a.Trash:
		out = append(out, mailapi.Command{ID: p + "trash", Type: "thread.trash", ThreadIDs: threadIDs})
	case a.Spam:
		out = append(out, mailapi.Command{ID: p + "spam", Type: "thread.spam", ThreadIDs: threadIDs, Spam: mailapi.Bool(true)})
	case a.MoveToFolderID != "":
		out = append(out, mailapi.Command{ID: p + "move", Type: "thread.move", ThreadIDs: threadIDs, FolderID: a.MoveToFolderID})
	case a.Archive:
		out = append(out, mailapi.Command{ID: p + "archive", Type: "thread.archive", ThreadIDs: threadIDs})
	}
	return out
}

func inScope(r mailapi.Rule, mailboxID string) bool {
	if len(r.MailboxIDs) == 0 {
		return true
	}
	for _, id := range r.MailboxIDs {
		if id == mailboxID {
			return true
		}
	}
	return false
}

// recordMatchesTx bumps match counts and emits the rule changes.
func (s *Service) recordMatchesTx(ctx context.Context, tx *store.Tx, userID string, matches map[string]int) error {
	now := store.FormatTime(s.now())
	ids := make([]string, 0, len(matches))
	for id := range matches {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE automation_rules SET match_count = match_count + ?, last_matched_at = ? WHERE id = ? AND user_id = ?`,
			matches[id], now, id, userID); err != nil {
			return err
		}
		r, err := s.loadRule(ctx, tx, userID, id)
		if err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Code == httpx.CodeNotFound {
				continue
			}
			return err
		}
		if err := s.d.Changes.Upsert(tx, userID, "rule", id, r); err != nil {
			return err
		}
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func txErr(err error) error {
	if err == nil {
		return nil
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		return he
	}
	return httpx.Internal(err)
}

// checkOwnTargets is the loop guard at save time (RULES-PLAN §3.5): a rule
// must not redirect or forward to an address of a mailbox it runs on, since
// the copy would arrive there and match again.
func (s *Service) checkOwnTargets(ctx context.Context, userID string, r *mailapi.Rule) error {
	sending := false
	for _, st := range r.Steps {
		if st.Type == mailapi.StepRedirect || st.Type == mailapi.StepForward {
			sending = true
		}
	}
	if !sending {
		return nil
	}
	// The addresses of the mailboxes in scope (all of them for a rule
	// without scope), their identities and aliases, compared without
	// case, +tag or Gmail dots (REVIEW-B #4).
	var scope []string
	if len(r.MailboxIDs) > 0 {
		scope = r.MailboxIDs
	}
	own := s.ownAddresses(ctx, userID, scope)
	for i, st := range r.Steps {
		if st.Type != mailapi.StepRedirect && st.Type != mailapi.StepForward {
			continue
		}
		for _, to := range st.To {
			if own[normAddress(to)] {
				return httpx.BadRequest("steps.%d.to: %s is this mailbox's own address, so the message would come back and match again", i, to)
			}
		}
	}
	return nil
}
