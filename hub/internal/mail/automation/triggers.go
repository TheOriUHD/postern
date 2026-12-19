package automation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/store"
)

// Rule triggers (batch 2I, FEATURE-DEPTH §4): when a rule runs.
//
//   - newMail (default): on each message as it arrives (engine.go,
//     OnNewMessages). The other triggers never run there.
//   - periodic: every intervalMinutes over the mail already there (folderIds,
//     default each mailbox's Inbox; newest applyLimit), like "apply to mail I
//     already have": legacy actions and mailbox steps run, steps that send,
//     call out or remove for good don't (stepNotRun). A message is handled
//     once per rule definition (the run tag is derived from the rule's
//     updatedAt), so editing the rule lets it look at everything again.
//   - manual: only when the user runs it (POST /rules/{id}/run: Quick Steps
//     on a selection, Run on folder; rulerun.go).
//   - send: on the user's own mail as its copy shows up in Sent (outgoing,
//     in_sent; mail-core's RuleCore.SentMessagesAfter), followed by a cursor.
//     Every step runs except those that make no sense on one's own mail
//     (redirect, automatic reply, capture, delete permanently).

// triggerTick is how often due periodic rules and new sent mail are looked for.
const triggerTick = time.Minute

// sendBatch bounds the sent messages looked at per user and tick.
const sendBatch = 200

var validTriggers = map[string]bool{mailapi.TriggerNewMail: true, mailapi.TriggerPeriodic: true, mailapi.TriggerManual: true,
	mailapi.TriggerSend: true}

// Not-run reasons (activity detail and RuleRunResult.notRun).
const (
	detailOldMail = "Doesn't run on mail that's already there"
	detailOwnMail = "Doesn't run on mail you sent"
	detailArrival = "Only for mail as it arrives"
)

// optQuickStep is a PATCH field that can be set to null (cleared).
type optQuickStep struct {
	set bool
	v   *mailapi.QuickStepOptions
}

// UnmarshalJSON implements json.Unmarshaler (called for null too).
func (o *optQuickStep) UnmarshalJSON(b []byte) error {
	o.set = true
	if string(b) == "null" {
		o.v = nil
		return nil
	}
	var q mailapi.QuickStepOptions
	if err := json.Unmarshal(b, &q); err != nil {
		return errors.New("quickStep must be an object")
	}
	o.v = &q
	return nil
}

func scanTriggerCols(r *mailapi.Rule, folders string, lastRun, quick sql.NullString) {
	_ = json.Unmarshal([]byte(folders), &r.FolderIDs)
	if len(r.FolderIDs) == 0 {
		r.FolderIDs = nil
	}
	r.LastRunAt = lastRun.String
	r.QuickStep = nil
	if quick.Valid && quick.String != "" {
		var q mailapi.QuickStepOptions
		if json.Unmarshal([]byte(quick.String), &q) == nil {
			r.QuickStep = &q
		}
	}
}

func triggerJSONCols(r *mailapi.Rule) (folders string, quick any) {
	f := r.FolderIDs
	if f == nil {
		f = []string{}
	}
	b, _ := json.Marshal(f)
	if r.QuickStep != nil {
		q, _ := json.Marshal(r.QuickStep)
		quick = string(q)
	}
	return string(b), quick
}

func applyTriggerPatch(r *mailapi.Rule, in *rulePatch) {
	if in.Trigger != nil {
		r.Trigger = strings.TrimSpace(*in.Trigger)
		if r.Trigger != mailapi.TriggerManual && !in.QuickStep.set {
			r.QuickStep = nil // only manual rules are Quick Steps
		}
	}
	if in.IntervalMinutes != nil {
		r.IntervalMinutes = *in.IntervalMinutes
	}
	if in.FolderIDs != nil {
		r.FolderIDs = append([]string{}, (*in.FolderIDs)...)
	}
	if in.QuickStep.set {
		r.QuickStep = in.QuickStep.v
	}
}

// validateTrigger checks and normalizes the trigger fields of a rule about
// to be saved.
func (s *Service) validateTrigger(ctx context.Context, userID string, r *mailapi.Rule) error {
	if r.Trigger == "" {
		r.Trigger = mailapi.TriggerNewMail
	}
	if !validTriggers[r.Trigger] {
		return httpx.BadRequest("trigger: unknown trigger %q", r.Trigger)
	}
	if r.Trigger == mailapi.TriggerPeriodic {
		if r.IntervalMinutes == 0 {
			r.IntervalMinutes = mailapi.DefaultRuleInterval
		}
		if r.IntervalMinutes < mailapi.MinRuleInterval || r.IntervalMinutes > mailapi.MaxRuleInterval {
			return httpx.BadRequest("intervalMinutes: a rule can run every %d minutes at most and once a week at least",
				mailapi.MinRuleInterval)
		}
		if err := s.checkRuleFolders(ctx, userID, r); err != nil {
			return err
		}
	} else {
		r.IntervalMinutes, r.FolderIDs = 0, nil
	}
	if r.QuickStep == nil {
		return nil
	}
	if r.Trigger != mailapi.TriggerManual {
		return httpx.BadRequest("quickStep: only rules you run yourself (trigger \"manual\") can be Quick Steps")
	}
	q := r.QuickStep
	q.Icon = strings.TrimSpace(q.Icon)
	if q.Icon != "" && !contains(mailapi.QuickStepIcons, q.Icon) {
		return httpx.BadRequest("quickStep.icon: unknown icon %q", q.Icon)
	}
	if q.Shortcut < 0 || q.Shortcut > 9 {
		return httpx.BadRequest("quickStep.shortcut: choose a shortcut from 1 to 9")
	}
	if q.Shortcut == 0 || s.client() {
		return nil
	}
	others, err := s.listRules(ctx, userID)
	if err != nil {
		return httpx.Internal(err)
	}
	for _, o := range others {
		if o.ID != r.ID && o.Trigger == mailapi.TriggerManual && o.QuickStep != nil && o.QuickStep.Shortcut == q.Shortcut {
			return httpx.BadRequest("quickStep.shortcut: shortcut %d is already used by the Quick Step %q", q.Shortcut, o.Name)
		}
	}
	return nil
}

// checkRuleFolders: a periodic rule's folders exist and belong to its
// mailboxes (when it is limited to some).
func (s *Service) checkRuleFolders(ctx context.Context, userID string, r *mailapi.Rule) error {
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range r.FolderIDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	r.FolderIDs = ids
	if len(ids) == 0 {
		r.FolderIDs = nil
		return nil
	}
	if len(ids) > 50 {
		return httpx.BadRequest("folderIds: at most 50 folders")
	}
	rc := s.ruleCore()
	if rc == nil {
		return nil
	}
	folders, err := rc.MailboxFolders(ctx, userID, "")
	if err != nil {
		return httpx.Internal(err)
	}
	byID := map[string]mailapi.RuleFolder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	for _, id := range ids {
		f, ok := byID[id]
		if !ok {
			return httpx.BadRequest("folderIds: unknown folder %q", id)
		}
		if !inScope(*r, f.MailboxID) {
			return httpx.BadRequest("folderIds: the folder %q is in a mailbox this rule doesn't run on", f.Path)
		}
	}
	return nil
}

func (s *Service) ruleCore() mailapi.RuleCore {
	rc, _ := s.core.(mailapi.RuleCore)
	return rc
}

// arrivalRules keeps the rules that run on mail as it arrives.
func arrivalRules(rules []mailapi.Rule) []mailapi.Rule {
	for _, r := range rules {
		if r.Trigger != "" && r.Trigger != mailapi.TriggerNewMail {
			out := make([]mailapi.Rule, 0, len(rules))
			for _, r := range rules {
				if r.Trigger == "" || r.Trigger == mailapi.TriggerNewMail {
					out = append(out, r)
				}
			}
			return out
		}
	}
	return rules
}

// stepNotRun is why a step does not run in this evaluation ("" = it runs).
func stepNotRun(b *evalBatch, st mailapi.RuleStep) string {
	if b.oldMail {
		switch {
		case rulematch.IsSending(st), st.Type == mailapi.StepWebhook, st.Type == mailapi.StepNotifyMessage,
			st.Type == mailapi.StepCapture, st.Type == mailapi.StepDelete && st.Permanent:
			return detailOldMail
		}
	}
	if b.trigger == mailapi.TriggerSend {
		switch {
		case st.Type == mailapi.StepRedirect, st.Type == mailapi.StepReply, st.Type == mailapi.StepCapture,
			st.Type == mailapi.StepDelete && st.Permanent:
			return detailOwnMail
		}
	}
	return ""
}

// notRunList names the rule's actions and steps that don't run in such an
// evaluation (rule order, each once).
func notRunList(b *evalBatch, r *mailapi.Rule) []string {
	out := []string{}
	add := func(x string) {
		if !contains(out, x) {
			out = append(out, x)
		}
	}
	if b.trigger != mailapi.TriggerNewMail {
		if r.Actions.Category != "" {
			add(rulematch.ActCategory)
		}
		if r.Actions.Notify != "" {
			add(rulematch.ActNotify)
		}
	}
	for _, st := range r.Steps {
		if stepNotRun(b, st) != "" {
			if rulematch.StepKey(st) == rulematch.KeyDeletePermanent {
				add(rulematch.KeyDeletePermanent)
				continue
			}
			add(st.Type)
		}
	}
	return out
}

// settleArrivalOnly marks a non-new-mail batch's category and notify entries
// as skipped: they only mean something for mail as it arrives.
func settleArrivalOnly(b *evalBatch) {
	if b.trigger == mailapi.TriggerNewMail {
		return
	}
	for _, e := range b.acts {
		if e.row.Action == rulematch.ActCategory || e.row.Action == rulematch.ActNotify {
			e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, detailArrival
		}
	}
	b.out = map[string]mailapi.RuleOutcome{}
}

// versionTag is a short stable tag of a rule's definition (id, updatedAt).
func versionTag(r *mailapi.Rule) string {
	h := sha256.Sum256([]byte(r.ID + "\x00" + r.UpdatedAt))
	return hex.EncodeToString(h[:5])
}

// ─── the loop ───

// runTriggerLoop runs due periodic rules and the send rules on new sent mail
// (Hub only: device engines leave both to the Hub).
func (s *Service) runTriggerLoop(ctx context.Context) {
	if s.client() {
		return
	}
	t := time.NewTicker(triggerTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.runDueRules(ctx)
			s.runSendRules(ctx)
		}
	}
}

// runDueRules runs every enabled periodic rule whose interval has passed.
func (s *Service) runDueRules(ctx context.Context) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT user_id, id FROM automation_rules WHERE enabled = 1 AND trigger_kind = ?`,
		mailapi.TriggerPeriodic)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("rules: periodic", "err", err)
		}
		return
	}
	type due struct{ user, id string }
	var list []due
	for rows.Next() {
		var d due
		if rows.Scan(&d.user, &d.id) == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		if ctx.Err() != nil {
			return
		}
		r, err := s.loadRule(ctx, s.d.Store.R, d.user, d.id)
		if err != nil || !ruleDue(r, s.now()) {
			continue
		}
		if _, err := s.runPeriodic(ctx, d.user, r); err != nil && ctx.Err() == nil {
			s.log.Warn("rules: periodic run", "rule", r.ID, "err", err)
		}
	}
}

func ruleDue(r *mailapi.Rule, now time.Time) bool {
	if !r.Enabled || r.Trigger != mailapi.TriggerPeriodic {
		return false
	}
	if r.LastRunAt == "" {
		return true
	}
	last, err := store.ParseTime(r.LastRunAt)
	if err != nil {
		return true
	}
	iv := r.IntervalMinutes
	if iv <= 0 {
		iv = mailapi.DefaultRuleInterval
	}
	return !now.Before(last.Add(time.Duration(iv) * time.Minute))
}

// periodicFolders are the folders a periodic rule looks in: its folderIds,
// or the Inbox of each mailbox in its scope.
func (s *Service) periodicFolders(ctx context.Context, userID string, r *mailapi.Rule) ([]string, error) {
	if len(r.FolderIDs) > 0 {
		return r.FolderIDs, nil
	}
	folders, err := s.ruleCore().MailboxFolders(ctx, userID, "")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range folders {
		if f.Role == "inbox" && inScope(*r, f.MailboxID) {
			out = append(out, f.ID)
		}
	}
	return out, nil
}

// runPeriodic runs a periodic rule once over its folders and records
// lastRunAt (emitting the rule change). It returns the conversations it
// acted on this time.
func (s *Service) runPeriodic(ctx context.Context, userID string, r *mailapi.Rule) (int, error) {
	if s.ruleCore() == nil {
		return 0, errors.New("mail-core can't list folders")
	}
	folders, err := s.periodicFolders(ctx, userID, r)
	if err != nil {
		return 0, err
	}
	ids, err := s.ruleCore().FolderMessageIDs(ctx, userID, folders, applyLimit)
	if err != nil {
		return 0, err
	}
	tag := "p" + versionTag(r) + ":"
	done, err := s.handledMessages(ctx, userID, r.ID, tag)
	if err != nil {
		return 0, err
	}
	now := store.FormatTime(s.now())
	mark := func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE automation_rules SET last_run_at = ? WHERE id = ? AND user_id = ?`, now, r.ID, userID); err != nil {
			return err
		}
		rr, err := s.loadRule(ctx, tx, userID, r.ID)
		if err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Code == httpx.CodeNotFound {
				return nil
			}
			return err
		}
		return s.d.Changes.Upsert(tx, userID, "rule", rr.ID, rr)
	}
	n, err := s.runOverMessages(ctx, userID, r, ids, func() *evalBatch {
		b := s.newBatch(userID)
		b.trigger, b.runTag, b.oldMail = mailapi.TriggerPeriodic, tag, true
		return b
	}, func(id string) bool { return done[id] }, mark)
	s.invalidateRules(userID)
	return n, err
}

// handledMessages are the messages a rule already acted on under a run tag.
func (s *Service) handledMessages(ctx context.Context, userID, ruleID, tag string) (map[string]bool, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT DISTINCT message_id FROM rule_activity WHERE user_id = ? AND rule_id = ?
		AND substr(run_key, 1, ?) = ?`, userID, ruleID, len(tag), tag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id sql.NullString
		if rows.Scan(&id) == nil && id.String != "" {
			out[id.String] = true
		}
	}
	return out, rows.Err()
}

// runChunk is how many messages are evaluated and committed together.
const runChunk = 500

// runOverMessages matches one rule against existing messages (ids, newest
// first) like "apply to mail I already have": its query and conditions
// (conditions that need a body that is not stored count as no match), then
// its actions through planRule, in chunks of runChunk committed one by one
// (last runs in the final commit). It returns the conversations matched.
func (s *Service) runOverMessages(ctx context.Context, userID string, rule *mailapi.Rule, ids []string, mk func() *evalBatch,
	skip func(id string) bool, last func(tx *store.Tx) error) (int, error) {
	r := *rule
	r.Normalize()
	if r.Query != "" {
		_, _, mids, err := s.core.SearchThreads(ctx, userID, r.Query, r.MailboxIDs, 0)
		if err != nil {
			return 0, queryError(err)
		}
		in := make(map[string]bool, len(mids))
		for _, id := range mids {
			in[id] = true
		}
		kept := ids[:0:0]
		for _, id := range ids {
			if in[id] {
				kept = append(kept, id)
			}
		}
		ids, r.Query = kept, ""
	}
	crs := s.compileRules([]mailapi.Rule{r})
	if len(crs) == 0 {
		return 0, httpx.BadRequest("The rule's conditions can't be checked")
	}
	loc := s.location(ctx, userID)
	threads := map[string]bool{}
	for i := 0; i < len(ids) || i == 0; i += runChunk {
		chunk := ids[i:min(i+runChunk, len(ids))]
		b := mk()
		if len(chunk) > 0 {
			rms, err := s.core.RuleMessages(ctx, userID, chunk)
			if err != nil {
				return len(threads), httpx.Internal(err)
			}
			byID := make(map[string]*mailapi.RuleMessage, len(rms))
			for j := range rms {
				byID[rms[j].Message.ID] = &rms[j]
			}
			fresh := 0
			for _, id := range chunk {
				rm := byID[id]
				if rm == nil || (skip != nil && skip(id)) {
					continue
				}
				before := b.matches[r.ID]
				s.evalMessage(ctx, b, crs, rm, loc, evalOpts{final: true})
				if b.matches[r.ID] > before && !threads[rm.Message.ThreadID] {
					threads[rm.Message.ThreadID] = true
					fresh++
				}
			}
			delete(b.matches, r.ID)
			if fresh > 0 {
				b.matches[r.ID] = fresh
			}
		}
		b.pending = nil
		settleArrivalOnly(b)
		var extra func(tx *store.Tx) error
		if i+runChunk >= len(ids) {
			extra = last
		}
		s.commit(ctx, b, extra)
		if ctx.Err() != nil {
			return len(threads), ctx.Err()
		}
	}
	return len(threads), nil
}

// ─── after sending ───

// runSendRules runs the send rules of every user that has one on the sent
// mail stored since the last look.
func (s *Service) runSendRules(ctx context.Context) {
	rc := s.ruleCore()
	if rc == nil {
		return
	}
	users, err := s.sendRuleUsers(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("rules: send", "err", err)
		}
		return
	}
	for _, u := range users {
		if ctx.Err() != nil {
			return
		}
		if err := s.runSendRulesFor(ctx, u); err != nil && ctx.Err() == nil {
			s.log.Warn("rules: send", "user", u, "err", err)
		}
	}
}

func (s *Service) sendRuleUsers(ctx context.Context) ([]string, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT DISTINCT user_id FROM automation_rules WHERE enabled = 1 AND trigger_kind = ?`,
		mailapi.TriggerSend)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var u string
		if rows.Scan(&u) == nil {
			out = append(out, u)
		}
	}
	return out, rows.Err()
}

func (s *Service) runSendRulesFor(ctx context.Context, userID string) error {
	cursor := int64(-1)
	var c int64
	switch err := s.d.Store.R.QueryRowContext(ctx, `SELECT sent_cursor FROM rule_trigger_state WHERE user_id = ?`, userID).Scan(&c); {
	case err == nil:
		cursor = c
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	ids, next, err := s.ruleCore().SentMessagesAfter(ctx, userID, cursor, sendBatch)
	if err != nil {
		return err
	}
	save := func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO rule_trigger_state(user_id, sent_cursor, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(user_id) DO UPDATE SET sent_cursor = excluded.sent_cursor, updated_at = excluded.updated_at`,
			userID, next, store.FormatTime(s.now()))
		return err
	}
	if len(ids) == 0 {
		if next == cursor {
			return nil
		}
		return s.d.Store.Tx(ctx, save)
	}
	all, err := s.enabledRules(ctx, userID)
	if err != nil {
		return err
	}
	var rules []mailapi.Rule
	for _, r := range all {
		if r.Trigger == mailapi.TriggerSend {
			rules = append(rules, r)
		}
	}
	b := s.newBatch(userID)
	b.trigger, b.runTag = mailapi.TriggerSend, "s:"
	if len(rules) > 0 {
		s.evalSent(ctx, b, rules, ids)
	}
	b.pending = nil
	settleArrivalOnly(b)
	s.commit(ctx, b, save)
	return nil
}

// evalSent evaluates send rules on sent messages (bodies are fetched when a
// rule needs one: this runs in the background).
func (s *Service) evalSent(ctx context.Context, b *evalBatch, rules []mailapi.Rule, ids []string) {
	rms, err := s.core.RuleMessages(ctx, b.userID, ids)
	if err != nil {
		s.log.Warn("rules: send", "err", err)
		return
	}
	byID := make(map[string]*mailapi.RuleMessage, len(rms))
	for i := range rms {
		byID[rms[i].Message.ID] = &rms[i]
	}
	crs := s.compileRules(rules)
	loc := s.location(ctx, b.userID)
	for _, id := range ids {
		if rm := byID[id]; rm != nil {
			s.evalMessage(ctx, b, crs, rm, loc, evalOpts{fetchBody: true})
		}
	}
}
