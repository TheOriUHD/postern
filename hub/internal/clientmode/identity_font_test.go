package clientmode

import (
	"encoding/json"
	"testing"
)

func TestCheckIdentityFont(t *testing.T) {
	ok := []string{`{}`, `{"composeFont":"serif","composeFontSize":18}`, `{"composeFont":"","composeFontSize":0}`, `{"composeFont":null}`}
	bad := []string{`{"composeFont":"comic"}`, `{"composeFontSize":14}`, `{"composeFontSize":"18"}`, `{"composeFont":3}`}
	for _, s := range ok {
		var in map[string]json.RawMessage
		_ = json.Unmarshal([]byte(s), &in)
		if err := checkIdentityFont("identity", in); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range bad {
		var in map[string]json.RawMessage
		_ = json.Unmarshal([]byte(s), &in)
		if err := checkIdentityFont("identity", in); err == nil {
			t.Errorf("%s accepted", s)
		}
		if err := checkIdentityFont("tag", in); err != nil {
			t.Errorf("tag checked: %v", err)
		}
	}
}
