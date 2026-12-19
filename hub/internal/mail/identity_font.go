package mail

import (
	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// applyComposeFont sets an identity's default compose font and size
// (COMPOSE-HTML.md §5); unknown keys and sizes are refused.
func (in identityInput) applyComposeFont(i *mailapi.Identity) error {
	if in.ComposeFont != nil {
		if !mailapi.ValidComposeFont(*in.ComposeFont) {
			return httpx.BadRequest("Unknown compose font %q", *in.ComposeFont)
		}
		i.ComposeFont = *in.ComposeFont
	}
	if in.ComposeFontSize != nil {
		if !mailapi.ValidComposeFontSize(*in.ComposeFontSize) {
			return httpx.BadRequest("Unsupported compose font size %d (use 12, 18 or 24, or 0 for normal)", *in.ComposeFontSize)
		}
		i.ComposeFontSize = *in.ComposeFontSize
	}
	return nil
}

// setIdentityComposeFont stores the compose font of an identity row that was
// just written (kept apart from the main INSERT/UPDATE so the two stay small).
// Values a mirror brings that this Hub doesn't know are stored as defaults.
func setIdentityComposeFont(tx *store.Tx, userID string, i mailapi.Identity) error {
	font, size := i.ComposeFont, i.ComposeFontSize
	if !mailapi.ValidComposeFont(font) {
		font = ""
	}
	if !mailapi.ValidComposeFontSize(size) {
		size = 0
	}
	_, err := tx.Exec(`UPDATE mail_identities SET compose_font = ?, compose_font_size = ? WHERE id = ? AND user_id = ?`, font, size, i.ID, userID)
	return err
}
