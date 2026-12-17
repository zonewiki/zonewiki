package tasksyntax

import (
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// tabStepRegistry: the registry text read as the step reads it.
func tabStepRegistry(t *testing.T, text string) *taskfiles.Registry {
	t.Helper()
	reg, ok := taskfiles.ParseRegistry([]byte(text))
	if !ok {
		t.Fatalf("no registry: %q", text)
	}
	return reg
}

// tabStepTaken: owner's registry text after the step with sc, and that a
// second step changes nothing in it.
func tabStepTaken(t *testing.T, text string, owner taskmodel.Owner, sc TabStepScope) string {
	t.Helper()
	reg := tabStepRegistry(t, text)
	StepRegistryTabs(reg, owner, sc, "lists.json")
	out := reg.Encode()
	again := tabStepRegistry(t, out)
	if StepRegistryTabs(again, owner, sc, "lists.json") || again.Encode() != out {
		t.Errorf("a second step changed:\n%s\nto\n%s", out, again.Encode())
	}
	return out
}

// tabStepHas: text holds each of want.
func tabStepHas(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("no %s in:\n%s", w, text)
		}
	}
}

// A shared list without tabs gets Open and a filter tab of its labels,
// limit and group, keeps opening where it opened; a private list opens on
// its filter tab; a list with tabs gives Open its first filter tab's
// limit, and one whose Open isn't leftmost opens on open; labels and
// limit go; a second step changes nothing.
func TestTabStepGivesListsTheirTabs(t *testing.T) {
	t.Parallel()
	shared := `{"lists": [
    {"name": "shop", "group": "list", "labels": "To_buy,Now", "limit": 120},
    {"name": "ops", "view": "today"},
    {"name": "plain"},
    {"name": "made", "tabs": [{"name": "Soon", "filter": "by:+7", "limit": "3"}, {"name": "Open", "open": "1"}]}
  ]}`
	out := tabStepTaken(t, shared, taskmodel.SharedOwner(), TabStepScope{Full: true})
	tabStepHas(t, out,
		`{"name": "shop", "group": "list", "tabs": [
      {"name": "To buy", "open": "1", "limit": "99"},
      {"name": "Now", "filter": "by:today", "group": "list", "limit": "99"}
    ]}`,
		`{"name": "ops", "view": "Today", "tabs": [`,
		`{"name": "plain", "tabs": [`,
		`{"name": "made", "view": "open", "tabs": [`,
		`{"name": "Open", "open": "1", "limit": "3"}`)
	if strings.Contains(out, "labels") || strings.Contains(out, `"limit": 120`) {
		t.Errorf("labels or limit kept:\n%s", out)
	}
	private := tabStepTaken(t, `{"lists": [{"name": "todo"}]}`, taskmodel.UserOwner("alice"), TabStepScope{Full: true})
	tabStepHas(t, private, `{"name": "todo", "view": "Today", "tabs": [`)
}

// Below format 2 only what is stored changes: a list's labels, limit or
// view of today; a plain list, My tasks' and All tasks' settings without
// them, and a list with tabs stay as they are.
func TestTabStepBelowFormatTwoChangesOnlyWhatIsStored(t *testing.T) {
	t.Parallel()
	text := `{"lists": [
    {"name": "plain"},
    {"name": "made", "tabs": [{"name": "Soon", "filter": "by:+7", "limit": "3"}, {"name": "Open", "open": "1"}]},
    {"name": "shop", "limit": "4"}
  ],
  "all": {"group": "list"}}`
	out := tabStepTaken(t, text, taskmodel.SharedOwner(), TabStepScope{NoLists: true})
	tabStepHas(t, out, `{"name": "plain"}`, `{"name": "made", "tabs": [`, `{"name": "Open", "open": "1"}`,
		`{"name": "shop", "tabs": [`, `"all": {"group": "list"}`)
	if strings.Contains(out, "all_tabs") || strings.Contains(out, "view") {
		t.Errorf("more than what is stored changed:\n%s", out)
	}
	none := `{"lists": [{"name": "plain"}]}`
	reg := tabStepRegistry(t, none)
	if StepRegistryTabs(reg, taskmodel.SharedOwner(), TabStepScope{}, "lists.json") {
		t.Errorf("a plain registry changed below format 2:\n%s", reg.Encode())
	}
}

// A user's My tasks gets Open and Today of its labels and limit, opening
// on the filter tab where it opened on today or had no view; one that
// opened on open keeps it; a set saved stays, its view of today named.
func TestTabStepGivesMyTasksItsTabs(t *testing.T) {
	t.Parallel()
	alice := taskmodel.UserOwner("alice")
	out := tabStepTaken(t, `{"lists": [], "mine": {"labels": "All,Mine", "limit": "5", "view": "open"}}`, alice, TabStepScope{Full: true})
	tabStepHas(t, out, `"mine": {"view": "open"}`, `"mine_tabs": [
    {"name": "All", "open": "1", "limit": "5"},
    {"name": "Mine", "filter": "by:today", "limit": "5"}
  ]`)
	out = tabStepTaken(t, `{"lists": []}`, alice, TabStepScope{Full: true})
	tabStepHas(t, out, `"mine": {"view": "Today"}`, `"mine_tabs": [`)
	saved := `{"lists": [], "mine": {"view": "today"}, "mine_tabs": [{"name": "Open", "open": "1"}, {"name": "Now", "filter": "by:today"}]}`
	tabStepHas(t, tabStepTaken(t, saved, alice, TabStepScope{Full: true}), `"mine": {"view": "Now"}`)
	// A private space's registry holds no My tasks.
	space := tabStepTaken(t, `{"lists": []}`, taskmodel.PrivateSpaceOwner("alice", "journal"), TabStepScope{Full: true})
	if strings.Contains(space, "mine") {
		t.Errorf("a private space's registry got My tasks:\n%s", space)
	}
}

// The shared registry: All tasks gets its set at format 2, opening on its
// filter tab in a wiki without lists; its own My tasks only where stored.
func TestTabStepGivesAllTasksItsTabs(t *testing.T) {
	t.Parallel()
	out := tabStepTaken(t, `{"lists": [], "all": {"labels": "Everything", "limit": "7"}}`, taskmodel.SharedOwner(), TabStepScope{Full: true, NoLists: true})
	tabStepHas(t, out, `"all": {"view": "Today"}`, `"all_tabs": [
    {"name": "Everything", "open": "1", "limit": "7"},
    {"name": "Today", "filter": "by:today", "limit": "7"}
  ]`)
	if strings.Contains(out, "mine") {
		t.Errorf("the shared registry got My tasks unasked:\n%s", out)
	}
	out = tabStepTaken(t, `{"lists": [{"name": "x", "tabs": []}], "mine": {"limit": "2"}}`, taskmodel.SharedOwner(), TabStepScope{Full: true})
	tabStepHas(t, out, `"all_tabs": [`, `"mine_tabs": [`)
	if strings.Contains(out, `"all": {`) {
		t.Errorf("All tasks opens on its filter tab in a wiki with lists:\n%s", out)
	}
}

// Labels no tab may be named, two alike, a group no view has: the
// defaults' names, no group.
func TestTabStepMendsWrongLabels(t *testing.T) {
	t.Parallel()
	for labels, want := range map[string][2]string{"a[b],": {"Open", "Today"}, "Same,same": {"Open", "Today"}, ",Later": {"Open", "Later"}} {
		tabs := legacyTabs(labels, "x", "nonsense")
		if tabs[0].Name != want[0] || tabs[1].Name != want[1] || tabs[1].Group != "" || tabs[0].Limit != "" {
			t.Errorf("%q: %+v", labels, tabs)
		}
	}
}

// Tabs that can't be read are left as they are, with the view, and the
// labels and limit beside them go; a third label is no tab.
func TestTabStepLeavesTabsItCantRead(t *testing.T) {
	t.Parallel()
	text := `{"lists": [{"name": "odd", "view": "today", "labels": "A", "tabs": "x"}, {"name": "three", "labels": "A,B,C"}],
  "all": {"view": "today"}, "all_tabs": {"x": 1}}`
	out := tabStepTaken(t, text, taskmodel.SharedOwner(), TabStepScope{Full: true})
	tabStepHas(t, out, `{"name": "odd", "view": "today", "tabs": "x"}`, `"all": {"view": "today"}`, `"all_tabs": {"x": 1}`,
		`{"name": "A", "open": "1"}`, `{"name": "B", "filter": "by:today"}`)
	if strings.Contains(out, `"C"`) {
		t.Errorf("a third label made a tab:\n%s", out)
	}
}

// Below format 2 an entry the step hasn't taken over (labels or limit
// stored, or no tabs) is taken over as at format 2: Open gets the first
// filter tab's limit, a shared list whose Open isn't leftmost opens on
// open. Once taken over, a later start changes nothing: a view named
// today, an Open without a limit and a list without a view stay.
func TestTabStepBelowFormatTwoTakesAnEntryOverOnce(t *testing.T) {
	t.Parallel()
	text := `{"lists": [
    {"name": "old", "labels": "Open,Soon", "tabs": [{"name": "Soon", "filter": "by:+7", "limit": "3"}, {"name": "Open", "open": "1"}]},
    {"name": "set", "tabs": [{"name": "Soon", "filter": "by:+7", "limit": "3"}, {"name": "Open", "open": "1"}]},
    {"name": "named", "view": "today", "tabs": [{"name": "Open", "open": "1"}, {"name": "Later", "filter": "by:+7"}, {"name": "today", "filter": "by:today"}]}
  ],
  "mine": {"view": "today"},
  "mine_tabs": [{"name": "Open", "open": "1"}, {"name": "Later", "filter": "by:+7"}, {"name": "today", "filter": "by:today"}],
  "all": {"view": "today"},
  "all_tabs": [{"name": "Open", "open": "1"}, {"name": "Later", "filter": "by:+7"}, {"name": "today", "filter": "by:today"}]}`
	out := tabStepTaken(t, text, taskmodel.SharedOwner(), TabStepScope{})
	tabStepHas(t, out,
		`{"name": "old", "view": "open", "tabs": [`,
		`{"name": "Open", "open": "1", "limit": "3"}`,
		`{"name": "set", "tabs": [{"name": "Soon", "filter": "by:+7", "limit": "3"}, {"name": "Open", "open": "1"}]}`,
		`{"name": "named", "view": "today", "tabs": [`,
		`"mine": {"view": "today"}`,
		`"all": {"view": "today"}`)
	if strings.Contains(out, "labels") {
		t.Errorf("labels kept:\n%s", out)
	}
	reg := tabStepRegistry(t, out)
	if StepRegistryTabs(reg, taskmodel.SharedOwner(), TabStepScope{}, "lists.json") {
		t.Errorf("a later start changed:\n%s", reg.Encode())
	}
	private := tabStepTaken(t, `{"lists": [{"name": "old", "limit": "2", "tabs": [{"name": "Soon", "filter": "by:+7"}, {"name": "Open", "open": "1"}]}]}`,
		taskmodel.UserOwner("alice"), TabStepScope{})
	if strings.Contains(private, "view") {
		t.Errorf("a private list below format 2 was given a view:\n%s", private)
	}
}
