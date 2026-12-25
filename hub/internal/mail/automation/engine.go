package automation

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/store"
)

// The rule executor (docs/dev/rules/PHASE-A.md).
//
// New mail is evaluated in one pass right after it is stored (settleNewMail
// on the Hub, before the mail is announced): rules in sortOrder, each
// matched by conditions (in memory) and then by its query (mail-core).
// Every action of a matched rule becomes an activity entry; the legacy
// actions of all matched rules are merged exactly as before and executed in
// one Core.Exec together with the commands of local steps. In test mode
// nothing is executed: every action is recorded as "simulated".
//
// Rules that need the message body (body / attachment name / a header the
// row does not keep) are never decided on the new-mail path: when no
// earlier rule could stop processing they are queued in rule_pending (in
// the same transaction as the rest) and finished by a background pass that
// fetches the body (pending.go). Rules that do not need the body are never
// delayed by them.
//
// Steps (MailManager actions) are dispatched through a StepRunner registry
// keyed by rulematch.StepKey. Phase A registers the local ones (markUnread,
// unflag, delete to Trash); later phases register the rest. A step without
// a runner is recorded as skipped "not available yet" (simulated in test
// mode). Device engines skip Hub-only steps (rulematch.IsHubOnly).

// StepRunner executes one kind of rule step for one message in live mode.
//
// Run is called on the new-mail path: it must be fast and must not do
// network I/O inline. Work that can fail or take long (sending, custody
// writes followed by removal, webhooks) must be persisted first (a row in
// its own table, in the step's own transaction) and carried out by the
// phase's worker, which resumes after a restart. Run must be idempotent for
// sc.Key: the same message can be evaluated again after a crash
// (recoverUnsettled) and must not act twice.
type StepRunner interface {
	Run(ctx context.Context, sc *StepContext) StepResult
}

// StepRunnerFunc adapts a function to StepRunner.
type StepRunnerFunc func(ctx context.Context, sc *StepContext) StepResult

// Run implements StepRunner.
func (f StepRunnerFunc) Run(ctx context.Context, sc *StepContext) StepResult { return f(ctx, sc) }

// StepContext is what a StepRunner gets.
type StepContext struct {
	UserID  string
	Rule    *mailapi.Rule
	Step    mailapi.RuleStep
	Index   int // position in Rule.Steps
	Message *mailapi.RuleMessage
	// Key is stable for (message, rule, step index): use it for idempotency
	// (command ids, outbound row ids, custody ids).
	Key     string
	Trigger string
	// Device is true on a device engine (Hub-only steps never get here).
	Device bool

	content func(ctx context.Context) (*mailapi.Content, error)
}

// Content returns the decoded message (fetching the body if needed).
func (sc *StepContext) Content(ctx context.Context) (*mailapi.Content, error) { return sc.content(ctx) }

// StepResult is what a step did.
type StepResult struct {
	// Outcome: "" or done | skipped | failed.
	Outcome string
	// Detail is shown in the activity log (reason, error, ids).
	Detail string
	// Commands are executed by the executor in the batch's Core.Exec (device
	// "rules"); the entry becomes failed if one of them fails.
	Commands []mailapi.Command
	// Undo reverses the step (nil = not reversible).
	Undo *mailapi.RuleUndo
	// Gone: the message left its folder; later rules do not run for it.
	Gone bool
}

// RegisterStep installs the runner for a step key (rulematch.StepKey), e.g.
// "redirect" or rulematch.KeyDeletePermanent. Call before Run.
func (s *Service) RegisterStep(key string, r StepRunner) {
	s.stepMu.Lock()
	defer s.stepMu.Unlock()
	s.steps[key] = r
}

func (s *Service) stepRunner(key string) StepRunner {
	s.stepMu.RLock()
	defer s.stepMu.RUnlock()
	return s.steps[key]
}

// Detail texts.
const (
	detailNotAvailable = "Not available yet"
	detailHubOnly      = "Runs on the Hub"
	detailLate         = "Decided after the message was announced (the rule needed the message body)"
	detailOtherMoved   = "Another rule moved the message"
	detailGone         = "The message was already removed by another rule"
)

// registerBuiltinSteps installs phase A's local steps.
func (s *Service) registerBuiltinSteps() {
	s.RegisterStep(mailapi.StepMarkUnread, StepRunnerFunc(func(_ context.Context, sc *StepContext) StepResult {
		m := &sc.Message.Message
		res := StepResult{Commands: []mailapi.Command{{ID: sc.Key, Type: "message.markRead", MessageIDs: []string{m.ID}, Read: mailapi.Bool(false)}}}
		if m.Seen {
			res.Undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "message.markRead", MessageIDs: []string{m.ID}, Read: mailapi.Bool(true)}}}
		}
		return res
	}))
	s.RegisterStep(mailapi.StepUnflag, StepRunnerFunc(func(_ context.Context, sc *StepContext) StepResult {
		m := &sc.Message.Message
		res := StepResult{Commands: []mailapi.Command{{ID: sc.Key, Type: "message.flag", MessageIDs: []string{m.ID}, Flagged: mailapi.Bool(false)}}}
		if m.Flagged {
			res.Undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "message.flag", MessageIDs: []string{m.ID}, Flagged: mailapi.Bool(true)}}}
		}
		return res
	}))
	s.RegisterStep(mailapi.StepDelete, StepRunnerFunc(func(_ context.Context, sc *StepContext) StepResult {
		m := sc.Message
		if m.InTrash {
			return StepResult{Outcome: mailapi.OutcomeSkipped, Detail: "Already in Trash"}
		}
		return StepResult{
			Commands: []mailapi.Command{{ID: sc.Key, Type: "message.trash", MessageIDs: []string{m.Message.ID}}},
			Undo:     restoreUndo(m),
			Gone:     true,
		}
	}))
}

// restoreUndo puts a message's thread back where the message was.
func restoreUndo(m *mailapi.RuleMessage) *mailapi.RuleUndo {
	threads := []string{m.Message.ThreadID}
	switch {
	case m.InInbox:
		return &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.moveToInbox", ThreadIDs: threads}}}
	case m.InSpam:
		return &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.spam", ThreadIDs: threads, Spam: mailapi.Bool(true)}}}
	case len(m.Message.FolderIDs) > 0:
		return &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.move", ThreadIDs: threads, FolderID: m.Message.FolderIDs[0]}}}
	}
	return nil
}

// ─── compiled rules ───

type compiledRule struct {
	rule *mailapi.Rule
	c    *rulematch.Compiled
	// blocks: while undecided, later rules must wait for it (it can stop
	// processing or remove the message).
	blocks bool
}

type cacheEntry struct {
	fp string
	c  *rulematch.Compiled
}

func fingerprint(r *mailapi.Rule) string {
	if r.Fingerprint != "" {
		return r.Fingerprint
	}
	c, _ := json.Marshal(r.Conditions)
	e, _ := json.Marshal(r.Exceptions)
	return r.Match + "\x00" + string(c) + "\x00" + string(e)
}

// compileRules compiles rules once per definition (cached by id and
// fingerprint). A rule that does not compile (e.g. mirrored from a newer
// Hub) never matches.
func (s *Service) compileRules(rules []mailapi.Rule) []*compiledRule {
	out := make([]*compiledRule, 0, len(rules))
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	for i := range rules {
		r := &rules[i]
		fp := fingerprint(r)
		e, ok := s.ruleCache[r.ID]
		if !ok || e.fp != fp {
			c, err := rulematch.Compile(r)
			if err != nil {
				s.log.Warn("rules: rule does not compile; it is skipped", "rule", r.ID, "err", err)
				continue
			}
			e = cacheEntry{fp: fp, c: c}
			s.ruleCache[r.ID] = e
		}
		cr := &compiledRule{rule: r, c: e.c}
		if r.Mode == mailapi.RuleModeLive {
			cr.blocks = r.StopProcessing
			for _, st := range r.Steps {
				cr.blocks = cr.blocks || rulematch.IsTerminal(st)
			}
		}
		out = append(out, cr)
	}
	if len(s.ruleCache) > 4*len(rules)+1000 {
		s.ruleCache = map[string]cacheEntry{} // bounded: rebuilt on demand
	}
	return out
}

// ─── evaluation ───

const triggerNewMail = "newMail"

type actEntry struct {
	row    mailapi.RuleActivity
	runKey string
	undo   *mailapi.RuleUndo
	cmdIDs []string
	folder string // legacy move target
}

type pendingRow struct {
	messageID string
	ruleIDs   []string
}

// evalBatch collects one evaluation's effects; commit carries them out.
type evalBatch struct {
	userID  string
	trigger string
	device  bool // device engine: Hub-only steps are skipped, nothing is logged
	late    bool // deferred body pass: outcomes (notify/category) come too late
	preview bool // "test against recent mail": everything is simulated
	// existing: "apply to mail I already have": steps that don't run on old
	// mail (runsOnExistingMail) are left out without an activity entry.
	existing bool
	runID    string // existing: this run's id (step run keys)
	// keyTag is added to the message's command id prefix, so commands of a
	// later run (the age sweep) don't collide with the ones on arrival.
	keyTag string
	// lateDetail explains why inbox tab and notification were skipped when
	// late (default detailLate).
	lateDetail string
	// runTag prefixes the idempotency keys of a periodic, send or manual run
	// (triggers.go); "" on the new-mail path. oldMail: the run is over mail
	// already there (periodic, Run on folder): steps that send, call out or
	// remove for good don't run (stepNotRun).
	runTag  string
	oldMail bool

	cmds    []mailapi.Command
	cmdSeen map[string]bool
	acts    []*actEntry
	matches map[string]int
	pending []pendingRow
	out     map[string]mailapi.RuleOutcome
}

func (s *Service) newBatch(userID string) *evalBatch {
	return &evalBatch{userID: userID, trigger: triggerNewMail, device: s.client(), cmdSeen: map[string]bool{},
		matches: map[string]int{}, out: map[string]mailapi.RuleOutcome{}}
}

func (b *evalBatch) lateText() string {
	if b.lateDetail != "" {
		return b.lateDetail
	}
	return detailLate
}

func (b *evalBatch) addCmd(c mailapi.Command) {
	if b.cmdSeen[c.ID] {
		return
	}
	b.cmdSeen[c.ID] = true
	b.cmds = append(b.cmds, c)
}

// evalOpts control body handling.
type evalOpts struct {
	// fetchBody: load the body inline when a rule needs it (device engines,
	// whose rule run is not on the announce path, and the test endpoint).
	fetchBody bool
	// content: the body is already loaded (deferred pass).
	content *mailapi.Content
	// final: an undecidable rule does not match (instead of being deferred).
	final bool
}

// msgPlan is one message's merged legacy actions.
type msgPlan struct {
	prefix   string
	tags     []string
	read     bool
	flag     bool
	color    *int   // the first matching rule that sets one wins
	locKind  string // trash | spam | move | archive (winner so far)
	locMove  string
	locs     []*actEntry
	stepCmds []mailapi.Command
	gone     bool
	oc       mailapi.RuleOutcome
	live     bool // a live rule matched
	trashed  bool // trash/spam/archive decided (notify default)
}

var locPriority = map[string]int{rulematch.ActTrash: 4, rulematch.ActSpam: 3, rulematch.ActMove: 2, rulematch.ActArchive: 1}

// evalMessage evaluates rules for one message and plans their effects. Rules
// that need a body it cannot load now are deferred to rule_pending.
func (s *Service) evalMessage(ctx context.Context, b *evalBatch, rules []*compiledRule, rm *mailapi.RuleMessage, loc *time.Location, o evalOpts) {
	m := &rm.Message
	in := rulematch.NewInput(rm, loc)
	in.Now = s.now()
	var content *mailapi.Content
	bodyTried := false
	if o.content != nil {
		content, bodyTried = o.content, true
		in.SetBody(content)
	}
	getContent := func(ctx context.Context) (*mailapi.Content, error) {
		if content != nil {
			return content, nil
		}
		c, err := s.core.MessageContent(ctx, b.userID, m.ID)
		if err != nil {
			return nil, err
		}
		content = c
		return c, nil
	}
	p := &msgPlan{prefix: "rules:" + b.runTag + m.ID + ":" + b.keyTag}
	var deferred []string
	blocked := false
	for _, cr := range rules {
		r := cr.rule
		if !inScope(*r, m.MailboxID) {
			continue
		}
		if p.gone {
			break
		}
		if blocked {
			deferred = append(deferred, r.ID)
			continue
		}
		res := cr.c.Eval(in)
		if res == rulematch.Unknown && o.fetchBody && !bodyTried {
			bodyTried = true
			if c, err := getContent(ctx); err != nil {
				s.log.Warn("rules: load body", "message", m.ID, "err", err)
			} else {
				in.SetBody(c)
				res = cr.c.Eval(in)
			}
		}
		if res == rulematch.Unknown {
			if o.final || o.fetchBody {
				continue // cannot be decided: no match
			}
			deferred = append(deferred, r.ID)
			blocked = cr.blocks
			continue
		}
		if res == rulematch.False {
			continue
		}
		if r.Query != "" {
			ok, err := s.core.MatchMessage(ctx, b.userID, r.Query, m.ID)
			if err != nil {
				if !errors.Is(err, mailapi.ErrNotFound) {
					s.log.Warn("rules: match", "rule", r.ID, "message", m.ID, "err", err)
				}
				continue
			}
			if !ok {
				continue
			}
		}
		b.matches[r.ID]++
		s.planRule(ctx, b, p, r, rm, getContent)
		if r.StopProcessing && r.Mode == mailapi.RuleModeLive && !b.preview {
			break
		}
	}
	s.finishMessage(b, p, rm)
	if len(deferred) > 0 {
		b.pending = append(b.pending, pendingRow{messageID: m.ID, ruleIDs: deferred})
	}
}

func (s *Service) entry(b *evalBatch, r *mailapi.Rule, rm *mailapi.RuleMessage, action, key, summary string) *actEntry {
	m := &rm.Message
	mode := r.Mode
	if b.preview {
		mode = mailapi.RuleModeTest
	}
	e := &actEntry{
		runKey: b.runTag + m.ID + ":" + r.ID + ":" + key,
		row: mailapi.RuleActivity{
			RuleID: r.ID, RuleName: r.Name, Mode: mode, Trigger: b.trigger, MailboxID: m.MailboxID, MessageID: m.ID,
			ThreadID: m.ThreadID, MessageIDHeader: m.MessageIDHeader, Subject: m.Subject, From: m.From.Email,
			Action: action, Summary: summary, Outcome: mailapi.OutcomeDone,
		},
	}
	if mode == mailapi.RuleModeTest {
		e.row.Outcome = mailapi.OutcomeSimulated
	}
	b.acts = append(b.acts, e)
	return e
}

// colorUndo takes a colour off again.
func colorUndo(threadID string) *mailapi.RuleUndo {
	return &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.color", ThreadIDs: []string{threadID}, Color: mailapi.OptInt{Set: true}}}}
}

// planRule records a matched rule's actions and, in live mode, plans them.
func (s *Service) planRule(ctx context.Context, b *evalBatch, p *msgPlan, r *mailapi.Rule, rm *mailapi.RuleMessage,
	content func(context.Context) (*mailapi.Content, error)) {
	m := &rm.Message
	live := r.Mode == mailapi.RuleModeLive && !b.preview
	a := r.Actions
	threads := []string{m.ThreadID}
	if live {
		p.live = true
		p.oc.Matched = append(p.oc.Matched, r.ID)
	}

	for _, tag := range a.AddTagIDs {
		e := s.entry(b, r, rm, rulematch.ActAddTag, "tag:"+tag, rulematch.SummarizeAction(rulematch.ActAddTag, a, tag))
		if !live {
			continue
		}
		id := p.prefix + "tag:" + tag
		if !contains(p.tags, tag) {
			p.tags = append(p.tags, tag)
		}
		e.cmdIDs = []string{id}
		if !contains(m.TagIDs, tag) {
			e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.tag", ThreadIDs: threads, TagID: tag, Add: mailapi.Bool(false)}}}
		}
	}
	if a.MarkRead {
		e := s.entry(b, r, rm, rulematch.ActMarkRead, "read", rulematch.SummarizeAction(rulematch.ActMarkRead, a, ""))
		if live {
			p.read = true
			e.cmdIDs = []string{p.prefix + "read"}
			if !m.Seen {
				e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "message.markRead", MessageIDs: []string{m.ID}, Read: mailapi.Bool(false)}}}
			}
		}
	}
	if a.Flag {
		e := s.entry(b, r, rm, rulematch.ActFlag, "flag", rulematch.SummarizeAction(rulematch.ActFlag, a, ""))
		if live {
			p.flag = true
			e.cmdIDs = []string{p.prefix + "flag"}
			if !m.Flagged {
				e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "message.flag", MessageIDs: []string{m.ID}, Flagged: mailapi.Bool(false)}}}
			}
		}
	}
	if a.Color != nil {
		e := s.entry(b, r, rm, rulematch.ActColor, "color", rulematch.SummarizeAction(rulematch.ActColor, a, ""))
		switch {
		case !live:
		case p.color != nil:
			e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, "Another rule already set the color"
		default:
			c := *a.Color
			p.color = &c
			e.cmdIDs = []string{p.prefix + "color"}
			e.undo = colorUndo(m.ThreadID)
		}
	}
	if kind := legacyLocation(a); kind != "" {
		e := s.entry(b, r, rm, kind, "location", rulematch.SummarizeAction(kind, a, ""))
		if live {
			e.folder = a.MoveToFolderID
			p.trashed = p.trashed || kind != rulematch.ActMove || a.Archive
			p.locs = append(p.locs, e)
			if locPriority[kind] > locPriority[p.locKind] || (kind == rulematch.ActMove && p.locKind == rulematch.ActMove) {
				p.locKind = kind
			}
			if kind == rulematch.ActMove {
				p.locMove = a.MoveToFolderID
			}
		}
	}
	if a.Category != "" {
		e := s.entry(b, r, rm, rulematch.ActCategory, "category", rulematch.SummarizeAction(rulematch.ActCategory, a, ""))
		if live {
			if b.late {
				e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, b.lateText()
			} else {
				p.oc.Category = a.Category
			}
		}
	}
	if a.Notify != "" {
		e := s.entry(b, r, rm, rulematch.ActNotify, "notify", rulematch.SummarizeAction(rulematch.ActNotify, a, ""))
		if live {
			if b.late {
				e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, b.lateText()
			} else {
				p.oc.Notify = a.Notify
			}
		}
	}

	// Steps run in list order with the terminal one (at most one) last, so
	// the message is still in place for the others (MailManager's order).
	order := make([]int, 0, len(r.Steps))
	term := -1
	for i, st := range r.Steps {
		if rulematch.IsTerminal(st) && term < 0 {
			term = i
			continue
		}
		order = append(order, i)
	}
	if term >= 0 {
		order = append(order, term)
	}
	for _, i := range order {
		st := r.Steps[i]
		if b.existing && !runsOnExistingMail(st) {
			continue
		}
		key := rulematch.StepKey(st)
		// The run key makes a step idempotent per message. Applying to
		// existing mail runs the local steps again (the user may have read
		// or starred the message since), so they get a key of this run;
		// a copy keeps the message's key and is never made twice.
		runKey := "step:" + itoa(i)
		if b.existing && st.Type != mailapi.StepCopy {
			runKey += ":" + b.runID
		}
		e := s.entry(b, r, rm, st.Type, runKey, rulematch.SummarizeStep(st))
		if p.gone {
			e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, detailGone
			continue
		}
		if why := stepNotRun(b, st); why != "" {
			e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, why
			continue
		}
		runner := s.stepRunner(key)
		if !live {
			if b.preview && r.Mode == mailapi.RuleModeLive && runner == nil {
				e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, detailNotAvailable
			}
			continue
		}
		if b.device && rulematch.IsHubOnly(st) {
			e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, detailHubOnly
			continue
		}
		if runner == nil {
			e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, detailNotAvailable
			continue
		}
		sc := &StepContext{UserID: b.userID, Rule: r, Step: st, Index: i, Message: rm, Key: "rules:" + b.runTag + m.ID + ":" + r.ID + ":" + runKey,
			Trigger: b.trigger, Device: b.device, content: content}
		res := runner.Run(ctx, sc)
		if res.Outcome != "" {
			e.row.Outcome = res.Outcome
		}
		e.row.Detail, e.undo = res.Detail, res.Undo
		if e.row.Outcome == mailapi.OutcomeDone || e.row.Outcome == "" {
			for _, c := range res.Commands {
				p.stepCmds = append(p.stepCmds, c)
				e.cmdIDs = append(e.cmdIDs, c.ID)
			}
			if res.Gone {
				p.gone = true
			}
		}
	}
}

func legacyLocation(a mailapi.RuleActions) string {
	switch {
	case a.Trash:
		return rulematch.ActTrash
	case a.Spam:
		return rulematch.ActSpam
	case a.MoveToFolderID != "":
		return rulematch.ActMove
	case a.Archive:
		return rulematch.ActArchive
	}
	return ""
}

// finishMessage emits the merged commands (order: tags, read, flag, steps,
// location — the order rules always had) and the outcome.
func (s *Service) finishMessage(b *evalBatch, p *msgPlan, rm *mailapi.RuleMessage) {
	m := &rm.Message
	threads := []string{m.ThreadID}
	for _, tag := range p.tags {
		b.addCmd(mailapi.Command{ID: p.prefix + "tag:" + tag, Type: "thread.tag", ThreadIDs: threads, TagID: tag, Add: mailapi.Bool(true)})
	}
	if p.read {
		b.addCmd(mailapi.Command{ID: p.prefix + "read", Type: "message.markRead", MessageIDs: []string{m.ID}, Read: mailapi.Bool(true)})
	}
	if p.flag {
		b.addCmd(mailapi.Command{ID: p.prefix + "flag", Type: "message.flag", MessageIDs: []string{m.ID}, Flagged: mailapi.Bool(true)})
	}
	if p.color != nil {
		b.addCmd(mailapi.Command{ID: p.prefix + "color", Type: "thread.color", ThreadIDs: threads, Color: mailapi.OptInt{Set: true, V: p.color}})
	}
	for _, c := range p.stepCmds {
		b.addCmd(c)
	}
	if len(p.locs) > 0 {
		var cmd mailapi.Command
		if !p.gone {
			switch p.locKind {
			case rulematch.ActTrash:
				cmd = mailapi.Command{ID: p.prefix + "trash", Type: "message.trash", MessageIDs: []string{m.ID}}
			case rulematch.ActSpam:
				cmd = mailapi.Command{ID: p.prefix + "spam", Type: "thread.spam", ThreadIDs: threads, Spam: mailapi.Bool(true)}
			case rulematch.ActMove:
				cmd = mailapi.Command{ID: p.prefix + "move", Type: "thread.move", ThreadIDs: threads, FolderID: p.locMove}
			case rulematch.ActArchive:
				cmd = mailapi.Command{ID: p.prefix + "archive", Type: "thread.archive", ThreadIDs: threads}
			}
			b.addCmd(cmd)
		}
		for _, e := range p.locs {
			switch {
			case p.gone:
				e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, detailGone
			case e.row.Action != p.locKind || (p.locKind == rulematch.ActMove && e.folder != p.locMove):
				e.row.Outcome, e.row.Detail = mailapi.OutcomeSkipped, detailOtherMoved
			default:
				e.cmdIDs = []string{cmd.ID}
				e.undo = restoreUndo(rm)
				if p.locKind == rulematch.ActSpam {
					e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.spam", ThreadIDs: threads, Spam: mailapi.Bool(false)}}}
				}
			}
		}
	}
	if !p.live || b.late || b.preview {
		return
	}
	if p.oc.Notify == "" && (p.trashed || p.gone) {
		p.oc.Notify = "never"
	}
	b.out[m.ID] = p.oc
}

// commit executes the batch's commands, then records activity, match counts
// and deferred evaluations in one transaction (extra runs inside it too).
func (s *Service) commit(ctx context.Context, b *evalBatch, extra func(tx *store.Tx) error) {
	if len(b.cmds) > 0 {
		results, err := s.core.Exec(ctx, b.userID, rulesDeviceID, b.cmds)
		failed := map[string]string{}
		if err != nil {
			s.log.Warn("rules: exec", "err", err)
		} else {
			logFailures(s, results)
			for _, r := range results {
				if !r.OK {
					msg := "The action failed"
					if r.Error != nil && r.Error.Message != "" {
						msg = r.Error.Message
					}
					failed[r.ID] = msg
				}
			}
		}
		for _, e := range b.acts {
			if len(e.cmdIDs) == 0 || e.row.Outcome != mailapi.OutcomeDone {
				continue
			}
			if err != nil {
				e.row.Outcome, e.row.Detail, e.undo = mailapi.OutcomeFailed, err.Error(), nil
				continue
			}
			for _, id := range e.cmdIDs {
				if msg, ok := failed[id]; ok {
					e.row.Outcome, e.row.Detail, e.undo = mailapi.OutcomeFailed, msg, nil
					break
				}
			}
		}
	}
	if s.observeActivity != nil {
		s.observeActivity(b)
	}
	if b.device {
		return // devices keep no activity log, counts or pending rows (the Hub owns them)
	}
	if len(b.acts) == 0 && len(b.matches) == 0 && len(b.pending) == 0 && extra == nil {
		return
	}
	if h := s.hooks().BeforeActivityCommit; h != nil {
		h()
	}
	now := store.FormatTime(s.now())
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for _, e := range b.acts {
			r := &e.row
			if r.Outcome == mailapi.OutcomeDone {
				// A rule job queued by the step may have ended (skipped,
				// failed) before this commit; its note found no activity
				// row then, so the outcome is taken over here (REVIEW-B
				// #11). Same write transaction: the worker's later note
				// sees this row.
				var st, msg string
				if tx.QueryRowContext(ctx, `SELECT status, error FROM rule_outbound WHERE user_id = ? AND run_key = ?`,
					b.userID, "rules:"+e.runKey).Scan(&st, &msg) == nil {
					switch st {
					case statusFailed:
						r.Outcome, r.Detail, e.undo = mailapi.OutcomeFailed, msg, nil
					case statusSkipped:
						r.Outcome, r.Detail, e.undo = mailapi.OutcomeSkipped, msg, nil
					}
				}
			}
			var undo any
			if e.undo != nil && r.Outcome == mailapi.OutcomeDone {
				u, _ := json.Marshal(e.undo)
				undo = string(u)
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO rule_activity(id, user_id, run_key, rule_id, rule_name, mode, trigger_kind, mailbox_id,
				message_id, thread_id, message_id_header, subject, from_email, action, summary, outcome, detail, undo, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				s.newID(activityPrefix), b.userID, e.runKey, r.RuleID, r.RuleName, r.Mode, r.Trigger, r.MailboxID, r.MessageID, r.ThreadID,
				r.MessageIDHeader, clip(r.Subject, 500), r.From, r.Action, r.Summary, r.Outcome, clip(r.Detail, 2000), undo, now); err != nil {
				return err
			}
		}
		for _, pr := range b.pending {
			ids, _ := json.Marshal(pr.ruleIDs)
			if _, err := tx.Exec(`INSERT OR IGNORE INTO rule_pending(message_id, user_id, rule_ids, attempts, next_attempt_at, created_at)
				VALUES (?, ?, ?, 0, ?, ?)`, pr.messageID, b.userID, string(ids), now, now); err != nil {
				return err
			}
		}
		if len(b.matches) > 0 {
			if err := s.recordMatchesTx(ctx, tx, b.userID, b.matches); err != nil {
				return err
			}
		}
		if extra != nil {
			return extra(tx)
		}
		return nil
	})
	if err != nil {
		s.log.Warn("rules: record activity", "err", err)
		return
	}
	if len(b.pending) > 0 {
		s.kickPending()
	}
}

// OnNewMessages implements mailapi.Automation: enabled rules are evaluated
// in sortOrder for each message (within their mailbox scope); the matching
// live rules' actions are combined and executed through Core.Exec with
// device ID "rules". The result has an entry for every message that matched
// a live rule.
func (s *Service) OnNewMessages(ctx context.Context, userID string, messageIDs []string) (map[string]mailapi.RuleOutcome, error) {
	if len(messageIDs) == 0 {
		return map[string]mailapi.RuleOutcome{}, nil
	}
	rules, err := s.enabledRules(ctx, userID)
	if err != nil {
		return map[string]mailapi.RuleOutcome{}, err
	}
	rules = arrivalRules(rules) // periodic, manual and send rules run elsewhere (triggers.go)
	bounces := !s.client() && s.sentRecently(ctx, userID)
	if len(rules) == 0 && !bounces {
		return map[string]mailapi.RuleOutcome{}, nil
	}
	rms, err := s.core.RuleMessages(ctx, userID, messageIDs)
	if err != nil {
		return map[string]mailapi.RuleOutcome{}, err
	}
	if bounces {
		s.noteBounces(ctx, userID, rms)
	}
	if len(rules) == 0 {
		return map[string]mailapi.RuleOutcome{}, nil
	}
	crs := s.compileRules(rules)
	byID := make(map[string]*mailapi.RuleMessage, len(rms))
	for i := range rms {
		byID[rms[i].Message.ID] = &rms[i]
	}
	loc := s.location(ctx, userID)
	b := s.newBatch(userID)
	for _, id := range messageIDs {
		rm := byID[id]
		if rm == nil {
			continue
		}
		// A device engine is not on the announce path: it may fetch a body.
		s.evalMessage(ctx, b, crs, rm, loc, evalOpts{fetchBody: s.client()})
	}
	s.commit(ctx, b, nil)
	return b.out, nil
}

// ─── helpers ───

const activityPrefix = "rac"

func contains(list []string, x string) bool {
	for _, v := range list {
		if v == x {
			return true
		}
	}
	return false
}

func itoa(i int) string { return strconv.Itoa(i) }

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// sortedRuleIDs keeps rule order for a subset of ids.
func sortedRuleIDs(rules []mailapi.Rule, ids []string) []mailapi.Rule {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	out := make([]mailapi.Rule, 0, len(ids))
	for _, r := range rules {
		if want[r.ID] {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return strings.Compare(out[i].CreatedAt, out[j].CreatedAt) < 0
	})
	return out
}
