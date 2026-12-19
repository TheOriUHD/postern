package phish

import (
	"testing"

	"postern/hub/internal/core"
)

func TestImpersonation(t *testing.T) {
	ws := Check(Input{From: core.Address{Name: "Anna Berg", Email: "anna.berg.ceo@gmail.com"}, ContactEmail: "anna@firma.de"})
	found := false
	for _, w := range ws {
		if w.Kind == KindImpersonation {
			found = true
		}
	}
	if !found {
		t.Fatalf("no impersonation warning: %v", ws)
	}
	for _, w := range Check(Input{From: core.Address{Name: "Anna Berg", Email: "anna@firma.de"}}) {
		if w.Kind == KindImpersonation {
			t.Fatal("warned without a contact")
		}
	}
}
