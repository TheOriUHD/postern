package platform

import (
	"context"
	"testing"

	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

func TestSettingsAreSentAgainAfterAnUpdate(t *testing.T) {
	h := newTestHub(t, nil)
	ctx := context.Background()
	admin, _ := h.setupAdmin()
	h.createMember(admin, "lee@example.com", "web")
	h.p.resendSettings(ctx) // the first start of this version
	count := func() (n int) {
		if err := h.st.R.QueryRow(`SELECT COUNT(*) FROM change_log WHERE entity = 'settings' AND entity_id = 'account'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := h.st.Tx(ctx, func(tx *store.Tx) error { return store.SetKV(tx, kvSettingsSent, "0.0.1") }); err != nil {
		t.Fatal(err)
	}
	before := count()
	h.p.resendSettings(ctx)
	if n := count() - before; n != 2 {
		t.Fatalf("%d settings sent for 2 users", n)
	}
	h.p.resendSettings(ctx)
	if n := count() - before; n != 2 {
		t.Fatalf("sent again without an update: %d", n)
	}
	if v, err := h.st.GetKV(ctx, kvSettingsSent); err != nil || v != version.Version {
		t.Fatalf("%q %v", v, err)
	}
}
