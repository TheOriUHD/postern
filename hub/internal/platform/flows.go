package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

// Flow kinds stored in auth_flows.
const (
	flowPasskeyRegister = "passkey_register"
	flowPasskeyLogin    = "passkey_login"
	flowOIDC            = "oidc"
	flowAppCode         = "app_code"
	flowAppApproval     = "app_approval"
)

// putFlow stores short-lived server-side state inside tx.
func putFlow(tx *store.Tx, id, kind, userID string, data any, ttl time.Duration) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var uid any
	if userID != "" {
		uid = userID
	}
	_, err = tx.Exec(`INSERT INTO auth_flows(id, kind, user_id, data, expires_at) VALUES (?, ?, ?, ?, ?)`,
		id, kind, uid, string(b), store.FormatTime(time.Now().Add(ttl)))
	return err
}

// saveFlow stores a flow in its own transaction.
func (p *Platform) saveFlow(ctx context.Context, id, kind, userID string, data any, ttl time.Duration) error {
	return p.d.Store.Tx(ctx, func(tx *store.Tx) error { return putFlow(tx, id, kind, userID, data, ttl) })
}

var errFlowExpired = httpx.E(http.StatusBadRequest, httpx.CodeInvalidRequest, "This sign-in attempt has expired. Please start again.")

// takeFlowTx loads and deletes a flow inside tx (single use). Missing or
// expired flows yield errFlowExpired.
func takeFlowTx(ctx context.Context, tx *store.Tx, id, kind string, dst any) (userID string, err error) {
	var (
		data    string
		uid     sql.NullString
		expires string
	)
	err = tx.QueryRowContext(ctx, `SELECT data, user_id, expires_at FROM auth_flows WHERE id = ? AND kind = ?`, id, kind).
		Scan(&data, &uid, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errFlowExpired
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(`DELETE FROM auth_flows WHERE id = ?`, id); err != nil {
		return "", err
	}
	if exp, _ := store.ParseTime(expires); time.Now().After(exp) {
		return "", errFlowExpired
	}
	if err := json.Unmarshal([]byte(data), dst); err != nil {
		return "", err
	}
	return uid.String, nil
}

// takeFlow is takeFlowTx in its own transaction. The flow is consumed even if
// the caller later fails, so every attempt needs a fresh begin.
func (p *Platform) takeFlow(ctx context.Context, id, kind string, dst any) (string, error) {
	if id == "" || len(id) > 200 {
		return "", errFlowExpired
	}
	var uid string
	var flowErr error
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		uid, err = takeFlowTx(ctx, tx, id, kind, dst)
		if errors.Is(err, errFlowExpired) {
			flowErr = err
			return nil // commit the delete of an expired flow
		}
		return err
	})
	if err != nil {
		return "", err
	}
	if flowErr != nil {
		return "", flowErr
	}
	return uid, nil
}
