package mail

import (
	"context"
	"strings"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/microsoft"
	"postern/hub/internal/store"
)

// Outlook reactions (capability "reactions", Microsoft mailboxes): the Graph
// adapter reads the reaction extended properties along with the headers it
// already fetches (new and changed messages) and hands them over as the
// pseudo header microsoft.ReactionsHeader ("<count>;<owner reaction>"); the
// sink keeps them in mail_outlook_reactions and outlookReactions turns them
// into Message.reactions. Outlook names only the owner's reaction; the
// others are a count.

// outlookEmoji maps OwnerReactionType to the emoji clients show.
var outlookEmoji = map[string]string{
	"like": "👍", "heart": "❤️", "laugh": "😂", "surprised": "😮", "sad": "😢", "celebrate": "🎉",
}

// storeOutlookReactions keeps the reactions of a Microsoft message; it
// reports whether they changed. Messages synced without headers keep theirs.
func (s *Service) storeOutlookReactions(tx *store.Tx, env *mbxEnv, pm *provider.Message, row *msgRow) (bool, error) {
	if env.mbx.Provider != string(provider.KindMicrosoft) || pm.Headers == nil || row == nil || row.ID == "" {
		return false, nil
	}
	count, own := microsoft.ParseReactions(pm.Headers.Get(microsoft.ReactionsHeader))
	var oldCount int
	var oldOwn string
	err := tx.QueryRow(`SELECT count, own FROM mail_outlook_reactions WHERE message_id = ?`, row.ID).Scan(&oldCount, &oldOwn)
	if err != nil && !isNoRows(err) {
		return false, err
	}
	if oldCount == count && oldOwn == own {
		return false, nil
	}
	if count <= 0 && own == "" {
		_, err = tx.Exec(`DELETE FROM mail_outlook_reactions WHERE message_id = ?`, row.ID)
	} else {
		_, err = tx.Exec(`INSERT INTO mail_outlook_reactions(message_id, user_id, count, own) VALUES (?,?,?,?)
			ON CONFLICT(message_id) DO UPDATE SET count = excluded.count, own = excluded.own`, row.ID, row.UserID, count, own)
	}
	return err == nil, err
}

// addOutlookReactions merges the Outlook reactions into msgs[i].Reactions.
func (s *Service) addOutlookReactions(ctx context.Context, q querier, msgs []mailapi.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	idx := map[string]int{}
	ids := make([]string, 0, len(msgs))
	for i, m := range msgs {
		idx[m.ID] = i
		ids = append(ids, m.ID)
	}
	for _, ch := range chunks(ids, 400) {
		rows, err := q.QueryContext(ctx, `SELECT message_id, count, own FROM mail_outlook_reactions WHERE message_id IN (`+placeholders(len(ch))+`)`, anyArgs(ch)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, own string
			var count int
			if err := rows.Scan(&id, &count, &own); err != nil {
				rows.Close()
				return err
			}
			if i, ok := idx[id]; ok {
				msgs[i].Reactions = mergeReactions(msgs[i].Reactions, outlookReactions(count, own))
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// outlookReactions turns Outlook's count and the owner's reaction into
// reaction entries: the owner's emoji (mine) and the others' count. Outlook
// doesn't say which emoji the others picked: they count as 👍 (together with
// the owner's when that is 👍 too).
func outlookReactions(count int, own string) []mailapi.MessageReaction {
	var out []mailapi.MessageReaction
	others := count
	if e := outlookEmoji[strings.ToLower(own)]; e != "" {
		out = append(out, mailapi.MessageReaction{Emoji: e, From: []mailapi.Address{}, Count: 1, Mine: true})
		others--
	}
	if others > 0 {
		out = mergeReactions(out, []mailapi.MessageReaction{{Emoji: "👍", From: []mailapi.Address{}, Count: others}})
	}
	return out
}

// mergeReactions adds b to a (same emoji: counts add up).
func mergeReactions(a, b []mailapi.MessageReaction) []mailapi.MessageReaction {
	for _, r := range b {
		merged := false
		for i := range a {
			if a[i].Emoji == r.Emoji {
				a[i].Count += r.Count
				a[i].Mine = a[i].Mine || r.Mine
				merged = true
				break
			}
		}
		if !merged {
			a = append(a, r)
		}
	}
	return a
}
