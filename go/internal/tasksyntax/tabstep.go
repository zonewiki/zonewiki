// The step to format 3's rules for one registry (The step to format 3 in
// docs/spec/deployment.md): the tabs, WIP limits and opening tab a view
// had from the labels and limit of before made data, in its tabs and its
// view. Worked out in memory; the step reads and lands the registries
// (tasks.StepToTabs).

package tasksyntax

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// TabStepScope: what the step to format 3 takes over in one registry.
type TabStepScope struct {
	// Full: the wiki was in format 2 before this start: every list
	// without tabs is given them, its view where it opened on its first
	// filter tab, a user's My tasks and All tasks theirs. Without
	// (format 1, below a naming), only what is stored changes: a view
	// whose labels, limit or view of today said more than the defaults.
	Full bool
	// NoLists: the wiki has no list, where All tasks opened on Today.
	NoLists bool
}

// legacyKeys: the settings of before format 3 the step takes out.
var legacyKeys = []string{"labels", "limit"}

// StepRegistryTabs: reg, owner's, as format 3 keeps it (tabStepList,
// tabStepView for My tasks and All tasks); true where anything changed.
// Each rule writes only what differs, so a registry the step took over
// is left as it is. where: the file, for the log.
func StepRegistryTabs(reg *taskfiles.Registry, owner taskmodel.Owner, sc TabStepScope, where string) bool {
	changed := false
	for _, l := range reg.Lists {
		changed = tabStepList(l, owner, sc, where) || changed
	}
	// My tasks' settings are in a user's own registry, and the shared
	// one's where an account has no private folder (MineOwner): there
	// only what is stored.
	if _, space := owner.Space(); owner.Personal() && !space || owner.Shared() {
		full := sc.Full && !owner.Shared()
		changed = tabStepView(reg, MineTabs, full, full, where) || changed
	}
	if owner.Shared() {
		changed = tabStepView(reg, SharedAllTabs, sc.Full, sc.Full && sc.NoLists, where) || changed
	}
	return changed
}

// tabStepList: a list's entry as format 3 keeps it: its tabs
// (listTabsStep), its view (listViewStep), labels and limit out.
func tabStepList(l *taskfiles.List, owner taskmodel.Owner, sc TabStepScope, where string) bool {
	// Below format 2 the step runs at every start: its rules take over
	// only an entry it hasn't taken over yet (labels or limit stored, or
	// no tabs), so a later change is never undone.
	once := sc.Full || l.Extra["labels"] != nil || l.Extra["limit"] != nil || l.Extra["tabs"] == nil
	tabs, changed := listTabsStep(l, sc.Full, once, where)
	if view := listViewStep(l.Settings["view"], tabs, owner, sc.Full, once, where); view != l.Settings["view"] {
		l.Settings["view"] = view
		changed = true
	}
	for _, k := range legacyKeys {
		if _, ok := l.Extra[k]; ok {
			delete(l.Extra, k)
			changed = true
		}
	}
	return changed
}

// listTabsStep: l's tabs as format 3 keeps them, and whether they
// changed. Without tabs (full, or where its labels, limit or view of
// today are stored) Open and a filter tab of its labels and limit and its
// group (legacyTabs); with tabs (once) Open takes the first filter tab's
// limit where it has none. Tabs that can't be read are left, as none.
func listTabsStep(l *taskfiles.List, full, once bool, where string) ([]TaskTab, bool) {
	raw := l.Extra["tabs"]
	if raw == nil {
		if !full && l.Extra["labels"] == nil && l.Extra["limit"] == nil && l.Settings["view"] != "today" {
			return nil, false
		}
		labels, _ := jsonobj.ScalarText(l.Extra["labels"])
		limit, _ := jsonobj.ScalarText(l.Extra["limit"])
		tabs := legacyTabs(labels, limit, l.Settings["group"])
		setExtra(l, "tabs", EncodeTabs(tabs, 6))
		return tabs, true
	}
	tabs, ok := DecodeTabs(raw)
	if !ok {
		oplog.Logf("%s: list %s: its tabs can't be read, left as they are", where, l.Name)
		return nil, false
	}
	if once && openTakesLimit(tabs) {
		setExtra(l, "tabs", EncodeTabs(tabs, 6))
		return tabs, true
	}
	return tabs, false
}

// listViewStep: a list's view as format 3 keeps it, of owner's tabs, on
// an entry the step takes over (once): today names its first filter tab,
// and so, full, does none on a private list (it opened there); none on a
// shared list whose Open isn't leftmost is open (it opened there). A
// first filter tab named as a view (readsAsView) is named nowhere: the
// view stays.
func listViewStep(view string, tabs []TaskTab, owner taskmodel.Owner, full, once bool, where string) string {
	first := firstFilterTab(tabs)
	switch {
	case !once || first == "" || view != "" && view != "today":
		return view
	case (view == "today" || full && owner.Personal()) && readsAsView(first, where):
		return view
	case view == "today", full && owner.Personal():
		return first
	case !owner.Personal() && !tabs[0].Open:
		return "open"
	}
	return view
}

// tabStepView: My tasks' (MineTabs) or All tasks' (SharedAllTabs) set and
// settings in reg as format 3 keeps them: the set (viewTabsStep); its view
// of today names its first filter tab, and so does none where none (it
// opened there), each once where not made, unless it is named as a view
// (readsAsView); labels and limit out.
func tabStepView(reg *taskfiles.Registry, s TabSet, made, none bool, where string) bool {
	settings := &reg.Mine
	if s == SharedAllTabs {
		settings = &reg.All
	}
	m := maps.Clone(*settings)
	if m == nil {
		m = map[string]string{}
	}
	// Below format 2 (not made) a view of today is named once: while
	// labels or limit are stored, or there is no set.
	_, hasLabels := m["labels"]
	_, hasLimit := m["limit"]
	once := made || hasLabels || hasLimit || reg.Raw(s.Key()) == nil
	tabs, changed := viewTabsStep(reg, s, m, made, where)
	if first := firstFilterTab(tabs); first != "" && once && (m["view"] == "today" || m["view"] == "" && none) && !readsAsView(first, where) {
		m["view"] = first
		changed = true
	}
	for _, k := range legacyKeys {
		if _, ok := m[k]; ok {
			delete(m, k)
			changed = true
		}
	}
	if changed {
		*settings = m
	}
	return changed
}

// viewTabsStep: set s in reg, of the view's settings m, and whether it
// changed: none made of its labels and limit (legacyTabs) where made, or
// where they or a view of today are stored; one that can't be read is
// left, as none.
func viewTabsStep(reg *taskfiles.Registry, s TabSet, m map[string]string, made bool, where string) ([]TaskTab, bool) {
	raw := reg.Raw(s.Key())
	if raw != nil {
		tabs, ok := DecodeTabs(raw)
		if !ok {
			oplog.Logf("%s: %s can't be read, left as it is", where, s.Key())
		}
		return tabs, false
	}
	_, hasLabels := m["labels"]
	_, hasLimit := m["limit"]
	if !made && !hasLabels && !hasLimit && m["view"] != "today" {
		return nil, false
	}
	tabs := legacyTabs(m["labels"], m["limit"], "")
	reg.SetRaw(s.Key(), EncodeTabs(tabs, 4))
	return tabs, true
}

// legacyTabs: the tabs a view showed from its labels and limit before
// format 3 (labels=Catalogue,Shopping, "_" a space, an empty entry the
// default's): Open and Today (by:today), each with the limit (kept 1 to
// 99), the filter tab with group. A name no tab may have is the
// default's, a group no view has none; two names alike are the defaults.
func legacyTabs(labels, limit, group string) []TaskTab {
	names := []string{"Open", "Today"}
	for i, name := range strings.Split(labels, ",") {
		if i >= len(names) {
			break
		}
		if name = mdtext.RunePrefix(strings.TrimSpace(strings.ReplaceAll(name, "_", " ")), 30); name != "" {
			if _, err := checkTab(TaskTab{Name: name}); err == nil {
				names[i] = name
			}
		}
	}
	if strings.EqualFold(names[0], names[1]) {
		names = []string{"Open", "Today"}
	}
	lim := ""
	if n, err := strconv.Atoi(strings.TrimSpace(limit)); err == nil {
		lim = strconv.Itoa(max(1, min(99, n)))
	}
	if _, err := checkTab(TaskTab{Name: "Today", Filter: "by:today", Group: group}); err != nil {
		group = ""
	}
	return []TaskTab{{Name: names[0], Open: true, Limit: lim}, {Name: names[1], Filter: "by:today", Limit: lim, Group: group}}
}

// openTakesLimit: tabs' Open given their first filter tab's limit where
// it has none; true where it changed.
func openTakesLimit(tabs []TaskTab) bool {
	at := slices.IndexFunc(tabs, func(t TaskTab) bool { return t.Open })
	filter := slices.IndexFunc(tabs, func(t TaskTab) bool { return !t.Open })
	if at < 0 || filter < 0 || tabs[at].Limit != "" || tabs[filter].Limit == "" {
		return false
	}
	tabs[at].Limit = tabs[filter].Limit
	return true
}

// firstFilterTab: the name of tabs' first filter tab, "" for none.
func firstFilterTab(tabs []TaskTab) string {
	if i := slices.IndexFunc(tabs, func(t TaskTab) bool { return !t.Open }); i >= 0 {
		return tabs[i].Name
	}
	return ""
}

// readsAsView: a tab's name that view= and a stored view read as a view's
// (tasksViews: a tab named Closed would open on the closed tasks), logged
// with where ("" not), so that the step names it nowhere.
func readsAsView(name, where string) bool {
	if !slices.Contains(tasksViews, strings.ToLower(strings.TrimSpace(name))) {
		return false
	}
	if where != "" {
		oplog.Logf("%s: the tab %q isn't named as the tab a view opens on: view=%s is a view's name; the view is left as it was", where, name, name)
	}
	return true
}

// setExtra: l's entry key from now, raw as written.
func setExtra(l *taskfiles.List, key string, raw json.RawMessage) {
	if l.Extra == nil {
		l.Extra = map[string]json.RawMessage{}
	}
	l.Extra[key] = raw
}
