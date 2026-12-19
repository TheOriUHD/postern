package microsoft

import (
	"net/url"
	"strconv"
	"strings"
)

// Outlook reactions are MAPI named properties in the property set
// {41F28F13-83F4-4114-A584-EEDB5A6B0BFF}: ReactionsCount (Integer, everyone's
// reactions) and OwnerReactionType (String: like, heart, laugh, surprised,
// sad, celebrate — the mailbox owner's). Graph has no reactions API; the
// adapter reads both with the internetMessageHeaders request it makes anyway
// (enrichHeaders) and reports them as the pseudo header ReactionsHeader, which
// only this adapter sets (applyHeaders keeps only known real headers).

// ReactionsHeader carries "<count>;<owner reaction type>" in Message.Headers.
const ReactionsHeader = "X-Postern-Outlook-Reactions"

const reactionsSet = "{41F28F13-83F4-4114-A584-EEDB5A6B0BFF}"

var (
	reactionsCountProp = "Integer " + reactionsSet + " Name ReactionsCount"
	ownerReactionProp  = "String " + reactionsSet + " Name OwnerReactionType"
)

// reactionsExpand is the $expand that adds both properties to a message GET.
func reactionsExpand() string {
	v := "singleValueExtendedProperties($filter=id eq '" + reactionsCountProp + "' or id eq '" + ownerReactionProp + "')"
	return "$expand=" + strings.ReplaceAll(url.QueryEscape(v), "+", "%20")
}

type gExtProp struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

// reactionsValue reads the properties into the pseudo header value ("" = none).
func reactionsValue(props []gExtProp) string {
	count, own := 0, ""
	for _, p := range props {
		id := strings.ToLower(p.ID)
		switch {
		case strings.HasSuffix(id, "name reactionscount"):
			count, _ = strconv.Atoi(strings.TrimSpace(p.Value))
		case strings.HasSuffix(id, "name ownerreactiontype"):
			own = strings.ToLower(strings.TrimSpace(p.Value))
		}
	}
	if count <= 0 && own == "" {
		return ""
	}
	if own != "" && count < 1 {
		count = 1
	}
	return strconv.Itoa(count) + ";" + own
}

// ParseReactions reads a ReactionsHeader value.
func ParseReactions(v string) (count int, own string) {
	c, o, _ := strings.Cut(strings.TrimSpace(v), ";")
	count, _ = strconv.Atoi(c)
	return count, strings.ToLower(strings.TrimSpace(o))
}
