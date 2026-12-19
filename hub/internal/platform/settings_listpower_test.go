package platform

import (
	"encoding/json"
	"testing"
)

func TestListPowerSettings(t *testing.T) {
	d := DefaultAccountSettings()
	if d.SortBy != "date" || d.SortOrder != "desc" || !d.DateGroups || d.PreviewLines != 2 || !d.ShowAvatars ||
		d.SwipeLeftLong != "same" || d.SnoozeTimes.Weekend != "sat" {
		t.Fatalf("defaults %+v", d)
	}
	vs := accountValidators(d)
	ok := map[string]string{"sortBy": `"size"`, "sortOrder": `"asc"`, "dateGroups": `false`, "previewLines": `3`, "showAvatars": `false`,
		"swipeLeftLong": `"same"`, "swipeRightLong": `"trash"`, "shortcuts": `"outlook"`,
		"snoozeTimes": `{"morning":"07:30","evening":"19:00","weekend":"sun","weekendTime":"10:00"}`}
	for k, v := range ok {
		if _, err := vs[k](json.RawMessage(v)); err != nil {
			t.Errorf("%s=%s: %v", k, v, err)
		}
	}
	bad := map[string]string{"sortBy": `"colour"`, "sortOrder": `"up"`, "previewLines": `4`, "swipeLeftLong": `"delete"`, "shortcuts": `"vim"`,
		"snoozeTimes": `{"morning":"7:30"}`, "dateGroups": `"yes"`}
	for k, v := range bad {
		if _, err := vs[k](json.RawMessage(v)); err == nil {
			t.Errorf("%s=%s accepted", k, v)
		}
	}
	// A partial snoozeTimes keeps the other fields.
	raw, err := vs["snoozeTimes"](json.RawMessage(`{"evening":"20:00"}`))
	if err != nil || string(raw) != `{"morning":"08:00","evening":"20:00","weekend":"sat","weekendTime":"09:00"}` {
		t.Fatalf("%s %v", raw, err)
	}
}
