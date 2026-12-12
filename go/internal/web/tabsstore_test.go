package web

import (
	"encoding/json"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A set of tabs is saved alone: a body that has set, list or page too, or
// isn't one of mine, all and all with own, or whose tabs are no list of
// tabs, is refused and reaches no write; one that is reaches SetTabs.
func TestTabsBodyGoesAlone(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	alice := wiki.AsUser("alice")
	path := wk.TaskFiles.ListsPath("alice")
	set := `[{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+2"}]`
	for _, bad := range []string{
		`{"mine": true, "tabs": ` + set + `, "set": {"limit": "3"}}`,
		`{"mine": true, "tabs": ` + set + `, "list": "work"}`,
		`{"mine": true, "tabs": ` + set + `, "page": "plans"}`,
		`{"mine": true, "all": true, "tabs": ` + set + `}`,
		`{"tabs": ` + set + `}`,
		`{"mine": true, "own": true, "tabs": ` + set + `}`,
		`{"all": true, "own": true, "set": {"view": "open"}}`,
		`{"all": true, "own": true}`,
		`{"mine": true, "was_tabs": []}`,
		`{"mine": true, "tabs": null}`,
		`{"mine": true, "tabs": {"name": "x"}}`,
		`{"mine": true, "tabs": ` + set + `, "was_tabs": "Open"}`,
		`{"mine": true, "tabs": ` + set + `}`,
	} {
		var body tasksSettingsBody
		if err := json.Unmarshal([]byte(bad), &body); err != nil {
			t.Fatal(err)
		}
		if err := sv.setTabsOp(alice, body); !wikitest.RefusedWith(err, refusal.RefusedInvalid) || wikitest.FileText(t, path) != "" {
			t.Errorf("%s: %v", bad, err)
		}
	}
	was := string(tasksyntax.EncodeTabs(tasksyntax.TabsIn(wk.TaskFiles.ReadLists("alice"), tasksyntax.MineTabs, ""), 4))
	var body tasksSettingsBody
	if err := json.Unmarshal([]byte(`{"mine": true, "tabs": `+set+`, "was_tabs": `+was+`}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := sv.setTabsOp(alice, body); err != nil || !strings.Contains(wikitest.FileText(t, path), `{"name": "Soon", "filter": "by:+2"}`) {
		t.Errorf("saved: %v\n%s", err, wikitest.FileText(t, path))
	}
}
