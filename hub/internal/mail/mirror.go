package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Client mode (device engines, DIRECT-MODE.md §2, §9): mailbox
// configuration, identities, spaces, tags, splits, folder prefs, marks and
// senders are mirrored from the Hub through mailapi.Mirror (called by
// internal/clientmode for every Hub change). Each applied change is
// re-emitted to the engine's own change log so the UI sees it; mark and
// sender changes also recompute the affected local threads.

var _ mailapi.Mirror = (*Service)(nil)

// buildClientAdapter constructs a mailbox's adapter from the Hub vault entry
// (no provider credentials are stored by mail-core on a device).
func (s *Service) buildClientAdapter(ctx context.Context, m *mailboxRow) (provider.Adapter, error) {
	cfg, err := s.opts.Credentials.MailboxConfig(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	if cfg.Kind == "" {
		cfg.Kind = provider.Kind(m.Provider)
	}
	if cfg.Email == "" {
		cfg.Email = m.Email
	}
	if cfg.Logger == nil {
		cfg.Logger = s.log.With("mailbox", m.ID, "provider", m.Provider)
	}
	if cfg.Now == nil {
		cfg.Now = s.now
	}
	if cfg.QuotaShare == 0 {
		cfg.QuotaShare = deviceQuotaShare
	}
	return s.providers.New(cfg)
}

// ApplyControl implements mailapi.Mirror.
func (s *Service) ApplyControl(ctx context.Context, userID, entity, op, id string, data json.RawMessage) error {
	if userID == "" || id == "" {
		return errors.New("mail: mirror: userID and id are required")
	}
	del := op == "delete"
	if !del && op != "upsert" {
		return fmt.Errorf("mail: mirror: unknown op %q", op)
	}
	if entity == entFolder {
		s.folderHint(ctx, userID, del, id, data)
		return nil
	}
	decode := func(dst any) error {
		if err := json.Unmarshal(data, dst); err != nil {
			return fmt.Errorf("mail: mirror %s %s: %w", entity, id, err)
		}
		return nil
	}
	switch entity {
	case entMailbox:
		if del {
			return s.mirrorDeleteMailbox(ctx, userID, id)
		}
		var m Mailbox
		if err := decode(&m); err != nil {
			return err
		}
		m.ID = id
		return s.mirrorMailbox(ctx, userID, m)
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		switch entity {
		case entSignature:
			if del {
				return s.removeSignature(ctx, tx, userID, id)
			}
			var sg mailapi.LibrarySignature
			if err := decode(&sg); err != nil {
				return err
			}
			sg.ID = id
			return s.mirrorSignature(ctx, tx, userID, sg)
		case entIdentity:
			if del {
				return s.mirrorDelete(tx, userID, `DELETE FROM mail_identities WHERE id = ? AND user_id = ?`, entIdentity, id)
			}
			var in mailapi.Identity
			if err := decode(&in); err != nil {
				return err
			}
			in.ID = id
			return s.mirrorIdentity(tx, userID, in)
		case entSpace:
			if del {
				return s.mirrorDelete(tx, userID, `DELETE FROM mail_spaces WHERE id = ? AND user_id = ?`, entSpace, id)
			}
			var sp Space
			if err := decode(&sp); err != nil {
				return err
			}
			sp.ID = id
			return s.mirrorSpace(tx, userID, sp)
		case entTag:
			if del {
				return s.mirrorDeleteTag(ctx, tx, userID, id)
			}
			var t Tag
			if err := decode(&t); err != nil {
				return err
			}
			t.ID = id
			return s.mirrorTag(ctx, tx, userID, t)
		case entSplit:
			if del {
				return s.mirrorDelete(tx, userID, `DELETE FROM mail_splits WHERE id = ? AND user_id = ?`, entSplit, id)
			}
			var sp Split
			if err := decode(&sp); err != nil {
				return err
			}
			sp.ID = id
			return s.saveSplit(ctx, tx, userID, sp)
		case entFolderPref:
			if del {
				return s.deleteFolderPref(ctx, tx, userID, id)
			}
			var fp mailapi.FolderPref
			if err := decode(&fp); err != nil {
				return err
			}
			return s.writeFolderPref(ctx, tx, userID, &folderPrefRow{FolderID: id, MailboxID: fp.MailboxID, Favorite: fp.Favorite,
				Hidden: fp.Hidden, SortOrder: fp.SortOrder, Color: fp.Color, Notify: fp.Notify})
		case entMark:
			var m *markRow
			if del {
				var key string
				err := tx.QueryRowContext(ctx, `SELECT message_id_header FROM mail_marks WHERE user_id = ? AND id = ?`, userID, id).Scan(&key)
				if isNoRows(err) {
					return nil
				}
				if err != nil {
					return err
				}
				m = &markRow{Key: key}
			} else {
				var mk mailapi.Mark
				if err := decode(&mk); err != nil {
					return err
				}
				m = markFromAPI(mk)
			}
			changed, err := s.replaceMark(ctx, tx, userID, m)
			if err != nil || !changed {
				return err
			}
			return s.touchMarkThreads(ctx, tx, userID, []string{m.Key})
		case entSender:
			var snd mailapi.Sender
			if del {
				var email string
				err := tx.QueryRowContext(ctx, `SELECT email FROM mail_senders WHERE user_id = ? AND id = ?`, userID, id).Scan(&email)
				if isNoRows(err) {
					return nil
				}
				if err != nil {
					return err
				}
				snd = mailapi.Sender{Email: email, Screening: "none"}
			} else if err := decode(&snd); err != nil {
				return err
			}
			return s.replaceSender(ctx, tx, userID, snd)
		default:
			s.log.Debug("mirror: entity not handled by mail-core", "entity", entity)
			return nil
		}
	})
}

// ReplaceControl implements mailapi.Mirror: every key present in the
// snapshot replaces the mirrored entities of that kind.
func (s *Service) ReplaceControl(ctx context.Context, userID string, snapshot map[string]json.RawMessage) error {
	if raw, ok := snapshot["mailboxes"]; ok {
		var list []Mailbox
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("mail: mirror mailboxes: %w", err)
		}
		keep := map[string]bool{}
		for _, m := range list {
			keep[m.ID] = true
			if err := s.mirrorMailbox(ctx, userID, m); err != nil {
				return err
			}
		}
		local, err := s.listMailboxRows(ctx, s.d.Store.R, userID)
		if err != nil {
			return err
		}
		for _, m := range local {
			if !keep[m.ID] {
				if err := s.deleteMailbox(ctx, m); err != nil {
					return err
				}
			}
		}
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		type kind struct {
			key, entity, table string
		}
		for _, k := range []kind{{"signatures", entSignature, "mail_signature_library"}, {"identities", entIdentity, "mail_identities"}, {"spaces", entSpace, "mail_spaces"},
			{"tags", entTag, "mail_tags"}, {"splits", entSplit, "mail_splits"}} {
			raw, ok := snapshot[k.key]
			if !ok {
				continue
			}
			var items []json.RawMessage
			if err := json.Unmarshal(raw, &items); err != nil {
				return fmt.Errorf("mail: mirror %s: %w", k.key, err)
			}
			keep := map[string]bool{}
			for _, it := range items {
				var head struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(it, &head); err != nil || head.ID == "" {
					continue
				}
				keep[head.ID] = true
				var err error
				switch k.entity {
				case entSignature:
					var in mailapi.LibrarySignature
					if err = json.Unmarshal(it, &in); err == nil {
						err = s.mirrorSignature(ctx, tx, userID, in)
					}
				case entIdentity:
					var in mailapi.Identity
					if err = json.Unmarshal(it, &in); err == nil {
						err = s.mirrorIdentity(tx, userID, in)
					}
				case entSpace:
					var sp Space
					if err = json.Unmarshal(it, &sp); err == nil {
						err = s.mirrorSpace(tx, userID, sp)
					}
				case entTag:
					var t Tag
					if err = json.Unmarshal(it, &t); err == nil {
						err = s.mirrorTag(ctx, tx, userID, t)
					}
				case entSplit:
					var sp Split
					if err = json.Unmarshal(it, &sp); err == nil {
						err = s.saveSplit(ctx, tx, userID, sp)
					}
				}
				if err != nil {
					return err
				}
			}
			local, err := queryStrings(ctx, tx, `SELECT id FROM `+k.table+` WHERE user_id = ?`, userID)
			if err != nil {
				return err
			}
			for _, id := range local {
				if keep[id] {
					continue
				}
				switch k.entity {
				case entSignature:
					err = s.removeSignature(ctx, tx, userID, id)
				case entTag:
					err = s.mirrorDeleteTag(ctx, tx, userID, id)
				case entSplit:
					if validCategory(id) {
						// Built-in splits always exist: back to defaults.
						for _, b := range builtinSplits {
							if b.ID == id {
								err = s.saveSplit(ctx, tx, userID, b)
							}
						}
						continue
					}
					err = s.mirrorDelete(tx, userID, `DELETE FROM mail_splits WHERE id = ? AND user_id = ?`, entSplit, id)
				default:
					err = s.mirrorDelete(tx, userID, `DELETE FROM `+k.table+` WHERE id = ? AND user_id = ?`, k.entity, id)
				}
				if err != nil {
					return err
				}
			}
		}
		if raw, ok := snapshot["folderPrefs"]; ok {
			var list []mailapi.FolderPref
			if err := json.Unmarshal(raw, &list); err != nil {
				return fmt.Errorf("mail: mirror folderPrefs: %w", err)
			}
			keep := map[string]bool{}
			for _, fp := range list {
				keep[fp.ID] = true
				if err := s.writeFolderPref(ctx, tx, userID, &folderPrefRow{FolderID: fp.ID, MailboxID: fp.MailboxID,
					Favorite: fp.Favorite, Hidden: fp.Hidden, SortOrder: fp.SortOrder, Color: fp.Color, Notify: fp.Notify}); err != nil {
					return err
				}
			}
			local, err := queryStrings(ctx, tx, `SELECT folder_id FROM mail_folder_prefs WHERE user_id = ?`, userID)
			if err != nil {
				return err
			}
			for _, id := range local {
				if !keep[id] {
					if err := s.deleteFolderPref(ctx, tx, userID, id); err != nil {
						return err
					}
				}
			}
		}
		if raw, ok := snapshot["marks"]; ok {
			var list []mailapi.Mark
			if err := json.Unmarshal(raw, &list); err != nil {
				return fmt.Errorf("mail: mirror marks: %w", err)
			}
			keep := map[string]bool{}
			var changed []string
			for _, mk := range list {
				m := markFromAPI(mk)
				keep[m.Key] = true
				ok, err := s.replaceMark(ctx, tx, userID, m)
				if err != nil {
					return err
				}
				if ok {
					changed = append(changed, m.Key)
				}
			}
			local, err := queryStrings(ctx, tx, `SELECT message_id_header FROM mail_marks WHERE user_id = ?`, userID)
			if err != nil {
				return err
			}
			for _, k := range local {
				if keep[k] {
					continue
				}
				if err := s.writeMark(ctx, tx, userID, &markRow{Key: k}); err != nil {
					return err
				}
				changed = append(changed, k)
			}
			if err := s.touchMarkThreads(ctx, tx, userID, changed); err != nil {
				return err
			}
		}
		if raw, ok := snapshot["senders"]; ok {
			var list []mailapi.Sender
			if err := json.Unmarshal(raw, &list); err != nil {
				return fmt.Errorf("mail: mirror senders: %w", err)
			}
			keep := map[string]bool{}
			for _, snd := range list {
				keep[lower(snd.Email)] = true
				if err := s.replaceSender(ctx, tx, userID, snd); err != nil {
					return err
				}
			}
			local, err := queryStrings(ctx, tx, `SELECT email FROM mail_senders WHERE user_id = ?`, userID)
			if err != nil {
				return err
			}
			for _, e := range local {
				if !keep[e] {
					if err := s.replaceSender(ctx, tx, userID, mailapi.Sender{Email: e, Screening: "none"}); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

// ─── entities ───

func (s *Service) mirrorDelete(tx *store.Tx, userID, query, entity, id string) error {
	res, err := tx.Exec(query, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return s.d.Changes.Delete(tx, userID, entity, id)
}

func (s *Service) mirrorIdentity(tx *store.Tx, userID string, in mailapi.Identity) error {
	// A Hub feed from before several signatures has no "signatures".
	if in.Signatures != nil {
		if err := completeIdentitySignatures(context.Background(), tx, userID, &in); err != nil {
			return err
		}
	}
	in.NormalizeSignatures(in.Signatures == nil)
	if _, err := tx.Exec(`INSERT INTO mail_identities(id, user_id, mailbox_id, email, name, signature_html, reply_to, is_default, sort_order, created_at,
		signatures, signature_new, signature_reply, signature_placement, delegation)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET mailbox_id = excluded.mailbox_id, email = excluded.email,
		name = excluded.name, signature_html = excluded.signature_html, reply_to = excluded.reply_to, is_default = excluded.is_default,
		sort_order = excluded.sort_order, signatures = excluded.signatures, signature_new = excluded.signature_new,
		signature_reply = excluded.signature_reply, signature_placement = excluded.signature_placement, delegation = excluded.delegation WHERE user_id = excluded.user_id`,
		in.ID, userID, in.MailboxID, in.Email, in.Name, in.SignatureHTML, in.ReplyTo, b2i(in.IsDefault), in.SortOrder, store.Now(),
		signaturesJSON(in.Signatures), in.SignatureNewID, in.SignatureReplyID, in.SignaturePlacement, in.Delegation); err != nil {
		return err
	}
	if err := setIdentityComposeFont(tx, userID, in); err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entIdentity, in.ID, in)
}

func (s *Service) mirrorSpace(tx *store.Tx, userID string, sp Space) error {
	sp.MailboxIDs = nonNil(sp.MailboxIDs)
	if _, err := tx.Exec(`INSERT INTO mail_spaces(id, user_id, name, color, icon, mailbox_ids, sort_order, created_at) VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, color = excluded.color, icon = excluded.icon,
		mailbox_ids = excluded.mailbox_ids, sort_order = excluded.sort_order WHERE user_id = excluded.user_id`,
		sp.ID, userID, sp.Name, sp.Color, sp.Icon, jsonString(sp.MailboxIDs), sp.SortOrder, store.Now()); err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entSpace, sp.ID, sp)
}

// mirrorTag stores a Hub tag. The slug (IMAP keyword) is derived from the
// name the first time the tag is seen and kept on rename, like on the Hub.
func (s *Service) mirrorTag(ctx context.Context, tx *store.Tx, userID string, t Tag) error {
	var x int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM mail_tags WHERE id = ? AND user_id = ?`, t.ID, userID).Scan(&x)
	switch {
	case err == nil:
		if _, err := tx.Exec(`UPDATE mail_tags SET name = ?, color = ?, sort_order = ? WHERE id = ?`, t.Name, t.Color, t.SortOrder, t.ID); err != nil {
			return err
		}
	case isNoRows(err):
		slug := slugify(t.Name)
		var other string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM mail_tags WHERE user_id = ? AND slug = ?`, userID, slug).Scan(&other); err == nil {
			slug = truncate(slug, 50) + "-" + truncate(t.ID[len(t.ID)-8:], 8)
		}
		if _, err := tx.Exec(`INSERT INTO mail_tags(id, user_id, name, slug, color, sort_order, created_at) VALUES (?,?,?,?,?,?,?)`,
			t.ID, userID, t.Name, slug, t.Color, t.SortOrder, store.Now()); err != nil {
			return err
		}
	default:
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entTag, t.ID, t)
}

func (s *Service) mirrorDeleteTag(ctx context.Context, tx *store.Tx, userID, id string) error {
	var x int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM mail_tags WHERE id = ? AND user_id = ?`, id, userID).Scan(&x); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	tids, err := queryStrings(ctx, tx, `SELECT DISTINCT m.thread_id FROM mail_message_tags mt JOIN mail_messages m ON m.id = mt.message_id WHERE mt.tag_id = ?`, id)
	if err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM mail_message_tags WHERE tag_id = ?`, `DELETE FROM mail_tag_remotes WHERE tag_id = ?`, `DELETE FROM mail_tags WHERE id = ?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	if _, err := s.touchThreads(ctx, tx, userID, tids, nil); err != nil {
		return err
	}
	return s.d.Changes.Delete(tx, userID, entTag, id)
}

// mirrorMailbox stores the Hub's configuration of a mailbox (sync status
// stays local) and starts or wakes its worker. Credentials are re-read from
// the vault (CredentialSource) when the configuration changed or the local
// copy is stuck on an authentication error.
func (s *Service) mirrorMailbox(ctx context.Context, userID string, in Mailbox) error {
	if in.ID == "" || in.Email == "" || in.Provider == "" {
		return fmt.Errorf("mail: mirror mailbox %q: id, email and provider are required", in.ID)
	}
	cfg := mailboxConfig{IMAP: in.IMAP, SMTP: in.SMTP, Username: in.Username}
	paused := in.Status == StatusPaused
	notify := in.Notify
	if notify == "" {
		notify = "default"
	}
	color := in.Color
	if color == "" {
		color = mailboxPalette[0]
	}
	sound := in.Sound
	if !validSound(sound) {
		sound = "default"
	}
	created := in.CreatedAt
	if created == "" {
		created = store.Now()
	}
	fingerprint := func(m *mailboxRow) string {
		return jsonString([]any{m.Provider, lower(m.Email), m.Config.IMAP, m.Config.SMTP, m.Config.Username})
	}
	var isNew, wake bool
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		isNew, wake = false, false
		cur, err := s.loadMailbox(ctx, tx, "", in.ID)
		if errors.Is(err, mailapi.ErrNotFound) {
			isNew = true
			// bulk_since: this engine's first backfill begins now, whenever the
			// Hub added the mailbox; only mail received after that is live
			// (otherwise the first sync of a device would notify recent mail).
			if _, err := tx.Exec(`INSERT INTO mail_mailboxes(id, user_id, email, display_name, provider, provider_label, color, status,
				notify, sort_order, paused, config, caps, created_at, updated_at, bulk_since) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				in.ID, userID, in.Email, in.DisplayName, in.Provider, in.ProviderLabel, color, StatusConnecting, notify, in.SortOrder,
				b2i(paused), jsonString(cfg), jsonString(defaultCaps(provider.Kind(in.Provider))), created, store.Now(),
				store.FormatTime(s.nowUTC())); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET sound = ? WHERE id = ?`, sound, in.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET oauth_grants = ? WHERE id = ?`, strings.Join(mirrorGrants(in), " "), in.ID); err != nil {
				return err
			}
			return s.emitMailbox(ctx, tx, userID, in.ID)
		}
		if err != nil {
			return err
		}
		if cur.UserID != userID {
			return fmt.Errorf("mail: mirror mailbox %s belongs to another user", in.ID)
		}
		next := *cur
		next.Provider, next.Email, next.Config = in.Provider, in.Email, cfg
		grants := strings.Join(mirrorGrants(in), " ")
		bump := fingerprint(cur) != fingerprint(&next) || cur.Status == StatusAuthError || in.Status == StatusConnecting ||
			grants != strings.Join(cleanGrants(cur.Grants), " ") // a new grant: rebuild the adapter (token scopes)
		wake = bump || cur.Paused != paused
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET email = ?, display_name = ?, provider = ?, provider_label = ?, color = ?,
			notify = ?, sound = ?, sort_order = ?, paused = ?, config = ?, oauth_grants = ?, updated_at = ? WHERE id = ?`,
			in.Email, in.DisplayName, in.Provider, in.ProviderLabel, color, notify, sound, in.SortOrder, b2i(paused), jsonString(cfg),
			grants, store.Now(), in.ID); err != nil {
			return err
		}
		if bump {
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET creds_version = creds_version + 1, auth_notified = 0,
				status = CASE WHEN status IN ('auth_error', 'degraded') THEN 'connecting' ELSE status END WHERE id = ?`, in.ID); err != nil {
				return err
			}
		}
		return s.emitMailbox(ctx, tx, userID, in.ID)
	})
	if err != nil {
		return err
	}
	if isNew {
		s.startWorker(in.ID, userID)
	} else if wake {
		s.getWorker(in.ID, userID).wake()
	}
	return nil
}

func (s *Service) mirrorDeleteMailbox(ctx context.Context, userID, id string) error {
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, id)
	if errors.Is(err, mailapi.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.deleteMailbox(ctx, m)
}

// folderHint handles a folder change from the Hub's feed. Folders are mail
// plane (each engine lists them from the provider), so the Hub's copy is
// not stored; but when the Hub shows a folder this engine doesn't have, or
// one with another name or place, or one deleted that it still has, a
// folder was created, renamed, moved or deleted (the Hub runs those): the
// mailbox syncs now instead of at its next folder listing.
func (s *Service) folderHint(ctx context.Context, userID string, del bool, id string, data json.RawMessage) {
	local, err := s.loadFolder(ctx, s.d.Store.R, userID, id)
	mailboxID := ""
	switch {
	case del:
		if err != nil {
			return
		}
		mailboxID = local.MailboxID
	default:
		var f Folder
		if json.Unmarshal(data, &f) != nil || f.MailboxID == "" {
			return
		}
		if err == nil && local.Path == f.Path && local.Name == f.Name && local.Role == f.Role {
			return
		}
		mailboxID = f.MailboxID
	}
	if _, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID); err != nil {
		return
	}
	s.getWorker(mailboxID, userID).wake()
}
