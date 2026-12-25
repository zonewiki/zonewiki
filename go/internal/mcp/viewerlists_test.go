package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// The lists list_tags names say "left out of My tasks" only to who has My
// tasks: a viewer has none, so a list left out is just a list to them.
func TestAViewersListsSayNothingOfMyTasks(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "bob", "carol")
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.TeamList(ph, t, wk, "bob")
	})
	if err := wk.Tasks.SetListSettingsOp(access.AsUser("bob"), "team", map[string]string{"home": "off"}); err != nil {
		t.Fatal(err)
	}
	tl := toolsFor(wk)
	if got, _ := tl.mcpListsText(access.AsUser("carol")); !strings.Contains(got, "- team (") || strings.Contains(got, "My tasks") {
		t.Errorf("a viewer's lists: %q", got)
	}
}
