package automation

import (
	"context"
	"net/http"
	"sort"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
)

// POST /api/v1/rules/{id}/run (batch 2I): Quick Steps on a selection and
// "Run on folder".

// ruleRunRequest is protocol RuleRunRequest.
type ruleRunRequest struct {
	ThreadIDs         []string `json:"threadIds"`
	MessageIDs        []string `json:"messageIds"`
	FolderID          string   `json:"folderId"`
	IncludeSubfolders bool     `json:"includeSubfolders"`
}

// RuleRunResult is protocol RuleRunResult.
type RuleRunResult struct {
	Matched   int      `json:"matched"`
	Simulated bool     `json:"simulated,omitempty"`
	NotRun    []string `json:"notRun,omitempty"`
}

// Selection limits of one run.
const (
	maxRunThreads  = 1000
	maxRunMessages = 2000
)

func (s *Service) handleRunRule(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in ruleRunRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	modes := 0
	for _, set := range []bool{len(in.ThreadIDs) > 0, len(in.MessageIDs) > 0, in.FolderID != ""} {
		if set {
			modes++
		}
	}
	if modes != 1 {
		return httpx.BadRequest("Choose conversations (threadIds), messages (messageIds) or a folder (folderId)")
	}
	if len(in.ThreadIDs) > maxRunThreads || len(in.MessageIDs) > maxRunMessages {
		return httpx.BadRequest("Too many conversations at once: at most %d", maxRunThreads)
	}
	ctx := r.Context()
	var rule *mailapi.Rule
	var err error
	if s.client() {
		rule, err = s.hubRule(ctx, r.PathValue("id"))
	} else {
		rule, err = s.loadRule(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	}
	if err != nil {
		return err
	}
	rule.Normalize()
	var out RuleRunResult
	if in.FolderID != "" {
		out, err = s.runOnFolder(ctx, p.UserID, rule, in.FolderID, in.IncludeSubfolders)
	} else {
		out, err = s.runOnSelection(ctx, p.UserID, rule, in.ThreadIDs, in.MessageIDs)
	}
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

// runBatch is a batch for a manual run (fresh keys: running a Quick Step
// again acts again).
func (s *Service) runBatch(userID string, oldMail bool) *evalBatch {
	if oldMail {
		return s.existingBatch(userID, mailapi.TriggerManual)
	}
	b := s.newBatch(userID)
	b.trigger, b.runTag = mailapi.TriggerManual, "m"+s.newID("rrun")+":"
	return b
}

// runOnFolder matches the rule against a folder's mail (newest applyLimit)
// like "apply to mail I already have", steps included except those that
// send, call out or remove for good.
func (s *Service) runOnFolder(ctx context.Context, userID string, rule *mailapi.Rule, folderID string, sub bool) (RuleRunResult, error) {
	rc := s.ruleCore()
	if rc == nil {
		return RuleRunResult{}, httpx.BadRequest("Running a rule on a folder isn't available here")
	}
	folders, err := rc.MailboxFolders(ctx, userID, "")
	if err != nil {
		return RuleRunResult{}, httpx.Internal(err)
	}
	var target *mailapi.RuleFolder
	for i := range folders {
		if folders[i].ID == folderID {
			target = &folders[i]
		}
	}
	if target == nil {
		return RuleRunResult{}, httpx.NotFound("Folder")
	}
	if !inScope(*rule, target.MailboxID) {
		return RuleRunResult{}, httpx.BadRequest("This rule doesn't run on the mailbox of that folder")
	}
	scope := []string{folderID}
	if sub {
		scope = subfolders(folders, folderID)
	}
	ids, err := rc.FolderMessageIDs(ctx, userID, scope, applyLimit)
	if err != nil {
		return RuleRunResult{}, httpx.Internal(err)
	}
	probe := s.runBatch(userID, true)
	n, err := s.runExisting(ctx, userID, rule, ids, mailapi.TriggerManual)
	if err != nil {
		return RuleRunResult{}, err
	}
	return RuleRunResult{Matched: n, Simulated: rule.Mode == mailapi.RuleModeTest, NotRun: s.runNotRun(probe, rule)}, nil
}

// runNotRun is notRunList plus, on a device engine, the steps only the Hub
// runs.
func (s *Service) runNotRun(b *evalBatch, rule *mailapi.Rule) []string {
	out := notRunList(b, rule)
	if b.device {
		for _, st := range rule.Steps {
			if k := rulematch.StepKey(st); rulematch.IsHubOnly(st) && !contains(out, k) {
				out = append(out, k)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// subfolders is a folder and every folder below it.
func subfolders(all []mailapi.RuleFolder, root string) []string {
	out := []string{root}
	for i := 0; i < len(out); i++ {
		for _, f := range all {
			if f.ParentID == out[i] && !contains(out, f.ID) {
				out = append(out, f.ID)
			}
		}
	}
	return out
}

// mailboxStep: steps that act on one message in the mailbox (run on every
// selected message of a conversation); the others (sending, calling out,
// capture, delete permanently) run once per conversation.
func mailboxStep(st mailapi.RuleStep) bool {
	switch st.Type {
	case mailapi.StepMarkUnread, mailapi.StepUnflag, mailapi.StepCopy:
		return true
	case mailapi.StepDelete:
		return !st.Permanent
	}
	return false
}

// runOnSelection runs a rule on conversations (a Quick Step): no matching;
// legacy actions on each conversation, steps through planRule (sending ones
// once per conversation on its newest message not from the user, mailbox
// steps on each message), with activity and undo.
func (s *Service) runOnSelection(ctx context.Context, userID string, rule *mailapi.Rule, threadIDs, messageIDs []string) (RuleRunResult, error) {
	groups := map[string][]string{} // thread → message ids
	var order []string
	add := func(tid, mid string) {
		if _, ok := groups[tid]; !ok {
			order = append(order, tid)
		}
		if !contains(groups[tid], mid) {
			groups[tid] = append(groups[tid], mid)
		}
	}
	var all []string
	if len(threadIDs) > 0 {
		seen := map[string]bool{}
		for _, tid := range threadIDs {
			if seen[tid] {
				continue
			}
			seen[tid] = true
			td, err := s.core.ThreadDetail(ctx, userID, tid)
			if err != nil {
				continue // gone or not the user's: nothing to do there
			}
			for _, m := range td.Messages {
				if !m.IsDraft {
					add(tid, m.ID)
					all = append(all, m.ID)
				}
			}
		}
	} else {
		all = messageIDs
	}
	rms, err := s.core.RuleMessages(ctx, userID, all)
	if err != nil {
		return RuleRunResult{}, httpx.Internal(err)
	}
	byID := make(map[string]*mailapi.RuleMessage, len(rms))
	for i := range rms {
		byID[rms[i].Message.ID] = &rms[i]
	}
	if len(threadIDs) == 0 {
		for _, id := range messageIDs {
			if rm := byID[id]; rm != nil && !rm.Message.IsDraft {
				add(rm.Message.ThreadID, id)
			}
		}
	}
	r := *rule
	b := s.runBatch(userID, false)
	live := r.Mode == mailapi.RuleModeLive
	stepsOnly := r
	stepsOnly.Actions = mailapi.RuleActions{}
	var locCmds []mailapi.Command
	matched := 0
	for _, tid := range order {
		var msgs []*mailapi.RuleMessage
		for _, id := range groups[tid] {
			if rm := byID[id]; rm != nil {
				msgs = append(msgs, rm)
			}
		}
		if len(msgs) == 0 {
			continue
		}
		sort.SliceStable(msgs, func(i, j int) bool { return receivedOf(msgs[i]) < receivedOf(msgs[j]) })
		anchor := msgs[len(msgs)-1]
		for i := len(msgs) - 1; i >= 0; i-- {
			if !msgs[i].Outgoing {
				anchor = msgs[i]
				break
			}
		}
		matched++
		if c := s.planThreadActions(b, &r, anchor, msgs, live); c != nil {
			locCmds = append(locCmds, *c)
		}
		if len(r.Steps) == 0 {
			continue
		}
		for _, rm := range msgs {
			rr := stepsOnly
			if rm != anchor {
				rr.Steps = nil
				for _, st := range r.Steps {
					if mailboxStep(st) {
						rr.Steps = append(rr.Steps, st)
					}
				}
				if len(rr.Steps) == 0 {
					continue
				}
			}
			rm := rm
			var content *mailapi.Content
			get := func(ctx context.Context) (*mailapi.Content, error) {
				if content != nil {
					return content, nil
				}
				c, err := s.core.MessageContent(ctx, userID, rm.Message.ID)
				if err == nil {
					content = c
				}
				return c, err
			}
			p := &msgPlan{prefix: "rules:" + b.runTag + rm.Message.ID + ":"}
			s.planRule(ctx, b, p, &rr, rm, get)
			s.finishMessage(b, p, rm)
		}
	}
	for _, c := range locCmds {
		b.addCmd(c)
	}
	if matched > 0 {
		b.matches[r.ID] = matched
	}
	settleArrivalOnly(b)
	s.commit(ctx, b, nil)
	return RuleRunResult{Matched: matched, Simulated: !live, NotRun: s.runNotRun(b, &r)}, nil
}

func receivedOf(rm *mailapi.RuleMessage) string {
	if rm.ReceivedAt != "" {
		return rm.ReceivedAt
	}
	return rm.Message.Date
}

// planThreadActions records a rule's legacy actions on one conversation
// (activity on its anchor message) and, live, queues their thread commands.
// The location command is returned so it runs after every step.
func (s *Service) planThreadActions(b *evalBatch, r *mailapi.Rule, anchor *mailapi.RuleMessage, msgs []*mailapi.RuleMessage,
	live bool) *mailapi.Command {
	a := r.Actions
	tid := anchor.Message.ThreadID
	threads := []string{tid}
	prefix := "rules:" + b.runTag + tid + ":"
	for _, tag := range a.AddTagIDs {
		e := s.entry(b, r, anchor, rulematch.ActAddTag, "tag:"+tag, rulematch.SummarizeAction(rulematch.ActAddTag, a, tag))
		if !live {
			continue
		}
		c := mailapi.Command{ID: prefix + "tag:" + tag, Type: "thread.tag", ThreadIDs: threads, TagID: tag, Add: mailapi.Bool(true)}
		b.addCmd(c)
		e.cmdIDs = []string{c.ID}
		if !contains(anchor.Message.TagIDs, tag) {
			e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.tag", ThreadIDs: threads, TagID: tag, Add: mailapi.Bool(false)}}}
		}
	}
	if a.MarkRead {
		e := s.entry(b, r, anchor, rulematch.ActMarkRead, "read", rulematch.SummarizeAction(rulematch.ActMarkRead, a, ""))
		if live {
			c := mailapi.Command{ID: prefix + "read", Type: "thread.markRead", ThreadIDs: threads, Read: mailapi.Bool(true)}
			b.addCmd(c)
			e.cmdIDs = []string{c.ID}
			var unread []string
			for _, m := range msgs {
				if !m.Message.Seen {
					unread = append(unread, m.Message.ID)
				}
			}
			if len(unread) > 0 {
				e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "message.markRead", MessageIDs: unread, Read: mailapi.Bool(false)}}}
			}
		}
	}
	if a.Flag {
		e := s.entry(b, r, anchor, rulematch.ActFlag, "flag", rulematch.SummarizeAction(rulematch.ActFlag, a, ""))
		if live {
			c := mailapi.Command{ID: prefix + "flag", Type: "thread.flag", ThreadIDs: threads, Flagged: mailapi.Bool(true)}
			b.addCmd(c)
			e.cmdIDs = []string{c.ID}
			flagged := false
			for _, m := range msgs {
				flagged = flagged || m.Message.Flagged
			}
			if !flagged {
				e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.flag", ThreadIDs: threads, Flagged: mailapi.Bool(false)}}}
			}
		}
	}
	if a.Color != nil {
		e := s.entry(b, r, anchor, rulematch.ActColor, "color", rulematch.SummarizeAction(rulematch.ActColor, a, ""))
		if live {
			c := mailapi.Command{ID: prefix + "color", Type: "thread.color", ThreadIDs: threads, Color: mailapi.OptInt{Set: true, V: a.Color}}
			b.addCmd(c)
			e.cmdIDs = []string{c.ID}
			e.undo = colorUndo(tid)
		}
	}
	if a.Category != "" {
		s.entry(b, r, anchor, rulematch.ActCategory, "category", rulematch.SummarizeAction(rulematch.ActCategory, a, ""))
	}
	if a.Notify != "" {
		s.entry(b, r, anchor, rulematch.ActNotify, "notify", rulematch.SummarizeAction(rulematch.ActNotify, a, ""))
	}
	kind := legacyLocation(a)
	if kind == "" {
		return nil
	}
	e := s.entry(b, r, anchor, kind, "location", rulematch.SummarizeAction(kind, a, ""))
	if !live {
		return nil
	}
	var c mailapi.Command
	switch kind {
	case rulematch.ActTrash:
		c = mailapi.Command{ID: prefix + "trash", Type: "thread.trash", ThreadIDs: threads}
	case rulematch.ActSpam:
		c = mailapi.Command{ID: prefix + "spam", Type: "thread.spam", ThreadIDs: threads, Spam: mailapi.Bool(true)}
	case rulematch.ActMove:
		c = mailapi.Command{ID: prefix + "move", Type: "thread.move", ThreadIDs: threads, FolderID: a.MoveToFolderID}
	case rulematch.ActArchive:
		c = mailapi.Command{ID: prefix + "archive", Type: "thread.archive", ThreadIDs: threads}
	}
	e.cmdIDs = []string{c.ID}
	e.undo = restoreUndo(anchor)
	if kind == rulematch.ActSpam {
		e.undo = &mailapi.RuleUndo{Commands: []mailapi.Command{{Type: "thread.spam", ThreadIDs: threads, Spam: mailapi.Bool(false)}}}
	}
	return &c
}
