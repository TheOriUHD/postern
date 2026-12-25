package rulematch

import (
	"fmt"
	"strings"

	"postern/hub/internal/mail/mailapi"
)

// Activity action names for the legacy RuleActions fields (protocol
// RuleActivityAction). Steps use their step type.
const (
	ActArchive  = "archive"
	ActMarkRead = "markRead"
	ActFlag     = "flag"
	ActTrash    = "trash"
	ActSpam     = "spam"
	ActAddTag   = "addTag"
	ActMove     = "move"
	ActCategory = "category"
	ActNotify   = "notify"
	ActColor    = "color"
)

// SummarizeStep describes a step in plain English (activity log, test).
func SummarizeStep(s mailapi.RuleStep) string {
	switch s.Type {
	case mailapi.StepRedirect:
		if s.From == mailapi.RedirectFromOriginal {
			return "Redirect to " + strings.Join(s.To, ", ") + " from the original sender"
		}
		return "Redirect to " + strings.Join(s.To, ", ")
	case mailapi.StepForward:
		if s.AsAttachment {
			return "Forward as attachment to " + strings.Join(s.To, ", ")
		}
		return "Forward to " + strings.Join(s.To, ", ")
	case mailapi.StepReply:
		return "Send automatic reply"
	case mailapi.StepCapture:
		return "Capture (keep on the Hub)"
	case mailapi.StepCopy:
		return "Copy to folder"
	case mailapi.StepDelete:
		if s.Permanent {
			return "Delete permanently"
		}
		return "Move to Trash"
	case mailapi.StepMarkUnread:
		return "Mark as unread"
	case mailapi.StepUnflag:
		return "Clear flag"
	case mailapi.StepWebhook:
		return "Call webhook " + safeHost(s.URL)
	case mailapi.StepNotifyMessage:
		return "Send notification"
	}
	return s.Type
}

// SummarizeAction describes a legacy action.
func SummarizeAction(action string, a mailapi.RuleActions, tagID string) string {
	switch action {
	case ActArchive:
		return "Archive"
	case ActMarkRead:
		return "Mark as read"
	case ActFlag:
		return "Flag"
	case ActTrash:
		return "Move to Trash"
	case ActSpam:
		return "Move to Spam"
	case ActAddTag:
		return "Add tag " + tagID
	case ActMove:
		return "Move to folder"
	case ActCategory:
		return "Set category " + a.Category
	case ActNotify:
		if a.Notify == "never" {
			return "Don't notify"
		}
		return "Always notify"
	case ActColor:
		if a.Color != nil && *a.Color >= 0 && *a.Color < len(colorNames) {
			return "Color " + colorNames[*a.Color]
		}
	}
	return action
}

var colorNames = [7]string{"red", "orange", "yellow", "green", "blue", "purple", "gray"}

func safeHost(raw string) string {
	s := raw
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return raw
	}
	return s
}

// SummarizeCondition describes a condition (MailManager's wording).
func SummarizeCondition(c mailapi.RuleCondition) string {
	switch c.Kind {
	case mailapi.CondAddress:
		return fmt.Sprintf("%s %s %q", addressPartLabels[c.Part], opLabels[c.Op], c.Value)
	case mailapi.CondText:
		return fmt.Sprintf("%s %s %q", textPartLabels[c.Part], opLabels[c.Op], c.Value)
	case mailapi.CondHeader:
		if c.Op == "exists" || c.Op == "not_exists" {
			return fmt.Sprintf("Header %s %s", c.Name, opLabels[c.Op])
		}
		return fmt.Sprintf("Header %s %s %q", c.Name, opLabels[c.Op], c.Value)
	case mailapi.CondHasAttachments:
		if c.Flag {
			return "Has attachments"
		}
		return "Has no attachments"
	case mailapi.CondSize:
		if c.Op == "gt" {
			return fmt.Sprintf("Larger than %d KB", c.KB)
		}
		return fmt.Sprintf("Smaller than %d KB", c.KB)
	case mailapi.CondReceivedTime:
		days := make([]string, 0, len(c.Days))
		for d := 0; d < 7; d++ {
			for _, x := range c.Days {
				if x == d {
					days = append(days, dayLabels[d])
					break
				}
			}
		}
		return fmt.Sprintf("Received %s %s–%s", strings.Join(days, ", "), c.From, c.To)
	case mailapi.CondAge:
		unit := c.Unit
		if c.Count == 1 {
			unit = strings.TrimSuffix(unit, "s")
		}
		if c.Op == "older" {
			return fmt.Sprintf("Older than %d %s", c.Count, unit)
		}
		return fmt.Sprintf("Newer than %d %s", c.Count, unit)
	case mailapi.CondDateRange:
		switch {
		case c.From != "" && c.To != "":
			return fmt.Sprintf("Received %s – %s", c.From, c.To)
		case c.From != "":
			return "Received on or after " + c.From
		default:
			return "Received on or before " + c.To
		}
	case mailapi.CondIsReply:
		if c.Flag {
			return "Is a reply"
		}
		return "Is not a reply"
	case mailapi.CondIsAutomated:
		if c.Flag {
			return "Is an automated message"
		}
		return "Is not an automated message"
	}
	return c.Kind
}

var (
	dayLabels         = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	addressPartLabels = map[string]string{"from": "From", "to": "To", "cc": "Cc", "reply_to": "Reply-To", "any_recipient": "Any recipient"}
	textPartLabels    = map[string]string{"subject": "Subject", "body": "Body", "attachment_name": "Attachment name"}
	opLabels          = map[string]string{
		"contains": "contains", "not_contains": "does not contain", "equals": "is", "domain": "domain is",
		"regex": "matches regex", "starts_with": "starts with", "ends_with": "ends with", "exists": "exists",
		"not_exists": "does not exist",
	}
)
