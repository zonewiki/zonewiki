// This file: a view's tabs as saved filters (My tasks', All tasks'): a
// tab, a set of them, how a registry keeps a set, and the default set an
// older view's labels= and limit= make.

package tasksyntax

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
)

// TaskTab: a tab of a view's tab control: its name and the filter words it
// shows (Filter, as typed), its grouping, sort and WIP limit ("" none).
// Open: the entry of the Open tab, every open task, which has a name and
// nothing else.
type TaskTab struct {
	Name   string
	Open   bool
	Filter string
	Group  string
	Sort   string
	Limit  string
}

// TabSet: which set of tabs is meant, by where it is kept: MineTabs, a
// user's My tasks (mine_tabs in their registry); SharedAllTabs, everyone's
// of All tasks (all_tabs in the shared registry); OwnAllTabs, a user's own
// tabs of All tasks (all_tabs in their registry), shown after the shared
// ones (MergeTabs).
type TabSet int

// The sets of tabs, by where they are kept (TabSet).
const (
	MineTabs TabSet = iota
	SharedAllTabs
	OwnAllTabs
)

// Key: the registry's key the set is kept under.
func (s TabSet) Key() string {
	if s == MineTabs {
		return "mine_tabs"
	}
	return "all_tabs"
}

// tabSorts: the orders a tab may sort by; tabKeys: a tab's keys as a
// registry keeps them, in order.
var (
	tabSorts = []string{"manual", "due", "created"}
	tabKeys  = []string{"name", "open", "filter", "group", "sort", "limit"}
)

// TabLegacyKeys: the settings of My tasks and All tasks from before tabs,
// the names of Open and Today and Today's WIP limit. The dialog sets them
// no more (MineSettingKeys, AllSettingKeys); they are read as they are
// (the view's params keep them, so a save of its settings does too) for
// the default set (defaultTabsIn) until a set of tabs is saved, which
// takes them out (DropTabLegacy).
var TabLegacyKeys = []string{"labels", "limit"}

// DropTabLegacy: reg without the settings set s's default was made of
// (TabLegacyKeys of its view's: My tasks' or All tasks'), which a saved set
// replaces, so the old names never come back as a default; one's own set
// of All tasks takes none out (everyone's default stays).
func DropTabLegacy(reg *taskfiles.Registry, s TabSet) {
	settings := reg.Mine
	switch s {
	case SharedAllTabs:
		settings = reg.All
	case OwnAllTabs:
		return
	}
	for _, k := range TabLegacyKeys {
		delete(settings, k)
	}
}

// tabsMax: the filter tabs a set holds at most.
const tabsMax = 12

// ErrTabsChanged: the set of tabs isn't what the page showed.
var ErrTabsChanged = refusal.RefuseAs(refusal.RefusedConflict, msgTabsChanged)

// tabText: s has no control character, no [ ] or backtick (what would
// end an embed or a link), and at most n runes.
func tabText(s string, n int) bool {
	return utf8.RuneCountInString(s) <= n && !strings.ContainsAny(s, "[]`") &&
		!strings.ContainsFunc(s, unicode.IsControl)
}

// checkTab: t as a set keeps it (trimmed, group and sort lowercase), or
// why it can't be one.
func checkTab(t TaskTab) (TaskTab, error) {
	t = TaskTab{Name: strings.TrimSpace(t.Name), Open: t.Open, Filter: strings.TrimSpace(t.Filter),
		Group: strings.ToLower(strings.TrimSpace(t.Group)), Sort: strings.ToLower(strings.TrimSpace(t.Sort)),
		Limit: strings.TrimSpace(t.Limit)}
	switch {
	case t.Name == "" || !tabText(t.Name, 30):
		return t, refusal.Refuse(msgTabNameInvalid)
	case t.Open && t.Filter+t.Group+t.Sort+t.Limit != "":
		return t, refusal.Refuse(msgTabOpenHasMore)
	case !tabText(t.Filter, 300):
		return t, refusal.Refuse(msgTabFilterInvalid)
	case t.Group != "" && !slices.Contains(tasksGroups, t.Group):
		return t, refusal.Refuse(msgTaskEmbedValueInvalid, "group", t.Group)
	case t.Sort != "" && !slices.Contains(tabSorts, t.Sort):
		return t, refusal.Refuse(msgTaskEmbedValueInvalid, "sort", t.Sort)
	}
	if t.Limit != "" {
		if n, err := strconv.Atoi(t.Limit); err != nil || n < 1 || n > 99 {
			return t, refusal.Refuse(msgTaskEmbedLimitInvalid)
		}
	}
	return t, nil
}

// CheckTabs: tabs as set s keeps them (each as checkTab says), or why they
// can't be it. My tasks' and everyone's set of All tasks hold the Open
// entry once and 1 to 12 filter tabs, the first of which is the first tab
// (which can't be deleted); a user's own tabs of All tasks are 0 to 12
// filter tabs, no Open (which is the shared set's). Names are unique, in
// any case.
func CheckTabs(tabs []TaskTab, s TabSet) ([]TaskTab, error) {
	out := make([]TaskTab, 0, len(tabs))
	names := map[string]bool{}
	opens := 0
	for _, t := range tabs {
		t, err := checkTab(t)
		if err != nil {
			return nil, err
		}
		if names[strings.ToLower(t.Name)] {
			return nil, refusal.Refuse(msgTabNameTaken, t.Name)
		}
		names[strings.ToLower(t.Name)] = true
		if t.Open {
			opens++
		}
		out = append(out, t)
	}
	switch filters := len(out) - opens; {
	case s == OwnAllTabs && opens > 0:
		return nil, refusal.Refuse(msgTabsOwnNoOpen)
	case s != OwnAllTabs && opens != 1:
		return nil, refusal.Refuse(msgTabsOpenOnce)
	case s != OwnAllTabs && filters == 0:
		return nil, refusal.Refuse(msgTabsFirstTab)
	case filters > tabsMax:
		return nil, refusal.Refuse(msgTabsTooMany, tabsMax)
	}
	return out, nil
}

// DecodeTabs: the tabs of a JSON list of objects ({"name": …, "filter":
// …}, values as text, "open" true or "1"), as given, unchecked; ok false
// for anything else, a key that is no tab's among it.
func DecodeTabs(raw json.RawMessage) (tabs []TaskTab, ok bool) {
	items, ok := jsonobj.As[[]json.RawMessage](raw)
	if !ok || jsonobj.IsNull(raw) {
		return nil, false
	}
	tabs = []TaskTab{}
	for _, item := range items {
		o, isObj := jsonobj.As[jsonobj.Obj](item)
		if !isObj || o == nil {
			return nil, false
		}
		text := map[string]string{}
		for k, v := range o {
			s, isText := jsonobj.ScalarText(v)
			if !isText || !slices.Contains(tabKeys, k) {
				return nil, false
			}
			text[k] = s
		}
		tabs = append(tabs, TaskTab{Name: text["name"], Open: IsTrue(text["open"]), Filter: text["filter"],
			Group: text["group"], Sort: text["sort"], Limit: text["limit"]})
	}
	return tabs, true
}

// EncodeTabs: tabs as a registry keeps them: a list, one tab per line (a
// commit shows the tab that changed), at the registry's indent; what is
// empty has no key.
func EncodeTabs(tabs []TaskTab) json.RawMessage {
	if len(tabs) == 0 {
		return json.RawMessage("[]")
	}
	var b bytes.Buffer
	b.WriteString("[")
	for i, t := range tabs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("\n    {")
		open := ""
		if t.Open {
			open = "1"
		}
		n := 0
		for j, v := range []string{t.Name, open, t.Filter, t.Group, t.Sort, t.Limit} {
			if v == "" {
				continue
			}
			if n++; n > 1 {
				b.WriteString(", ")
			}
			b.WriteString(jsonobj.Text(tabKeys[j]) + ": " + jsonobj.Text(v))
		}
		b.WriteByte('}')
	}
	b.WriteString("\n  ]")
	return b.Bytes()
}

// EmbedLimit: limit=N, the WIP limit (Focus warning, Plan day flags),
// kept between 1 and 99; "" none.
func EmbedLimit(params TasksParams) string {
	if n, err := strconv.Atoi(strings.TrimSpace(params.Get("limit"))); err == nil {
		return strconv.Itoa(max(1, min(99, n)))
	}
	return ""
}

// EmbedLabels: labels=Catalogue,Shopping, the embed's own names for Open
// and Today; "_" stands for a space, an empty entry keeps the default.
func EmbedLabels(params TasksParams) []string {
	labels := []string{"Open", "Today"}
	names := strings.Split(params.Get("labels"), ",")
	for i, name := range names {
		if i >= 2 {
			break
		}
		if name = mdtext.RunePrefix(strings.TrimSpace(strings.ReplaceAll(name, "_", " ")), 30); name != "" {
			labels[i] = name
		}
	}
	return labels
}

// DefaultTabs: the tabs of a view that saved none, from its params as
// before tabs (labels=, limit=): Open, then the first tab, Today (by:today)
// with the view's limit.
func DefaultTabs(params TasksParams) []TaskTab {
	labels := EmbedLabels(params)
	return []TaskTab{{Name: labels[0], Open: true}, {Name: labels[1], Filter: "by:today", Limit: EmbedLimit(params)}}
}

// lenientTabs: of raw's tabs, those checkTab takes, each on its own: one
// that is wrong (a registry edited by hand) is left out and logged. where:
// the file, for the log.
func lenientTabs(raw json.RawMessage, where string) []TaskTab {
	var out []TaskTab
	for _, o := range jsonobj.List(raw) {
		t := TaskTab{Name: o.Str("name"), Open: IsTrue(o.Str("open")), Filter: o.Str("filter"), Group: o.Str("group"),
			Sort: o.Str("sort"), Limit: o.Str("limit")}
		t, err := checkTab(t)
		if err != nil {
			oplog.Logf("%s: a tab: %v", where, err)
			continue
		}
		out = append(out, t)
	}
	return out
}

// TabsIn: set s as reg keeps it, read leniently (lenientTabs), as the
// view shows it, mended as a save would be refused, what is left out
// logged: of Open entries the first alone, of two tabs with one name the
// first kept (a tab left out claims no name), of filter tabs the first 12
// (tabsMax). One's own tabs of All tasks keep no Open, and are none when
// there are none. My tasks' and everyone's set of All tasks is the default
// (DefaultTabs, from the view's labels and limit there) when nothing is
// left of it; filter tabs without Open get the default's Open first.
// where: the file, for the log.
func TabsIn(reg *taskfiles.Registry, s TabSet, where string) []TaskTab {
	def := defaultTabsIn(reg, s, where)
	raw := reg.Raw(s.Key())
	read := lenientTabs(raw, where)
	if s != OwnAllTabs && len(read) > 0 && !slices.ContainsFunc(read, func(t TaskTab) bool { return t.Open }) {
		oplog.Logf("%s: %s: no Open, the default's put first", where, s.Key())
		read = append([]TaskTab{def[0]}, read...)
	}
	tabs, opens := mendTabs(read, s, where)
	if s == OwnAllTabs || opens == 1 && len(tabs) > 1 {
		return tabs
	}
	if raw != nil {
		oplog.Logf("%s: %s: no first tab left, the default shown", where, s.Key())
	}
	return def
}

// defaultTabsIn: set s's default (DefaultTabs) from the labels and limit
// of its view's settings in reg.
func defaultTabsIn(reg *taskfiles.Registry, s TabSet, where string) []TaskTab {
	settings := reg.Mine
	if s == SharedAllTabs {
		settings = reg.All
	}
	old := map[string]string{"labels": settings["labels"], "limit": settings["limit"]}
	return DefaultTabs(ParseTasksParams(SetEmbedArgs("", ValidSettings(old, TabLegacyKeys, where))))
}

// mendTabs: of read, what a save of set s would take, in order, and how
// many Open entries are among it: the first Open (none in one's own), of
// two with one name the first (one left out claims none), the first
// tabsMax filter tabs; what is left out is logged.
func mendTabs(read []TaskTab, s TabSet, where string) ([]TaskTab, int) {
	tabs, opens, names := []TaskTab{}, 0, map[string]bool{}
	for _, t := range read {
		if t.Open && (s == OwnAllTabs || opens > 0) || !t.Open && len(tabs)-opens >= tabsMax || names[strings.ToLower(t.Name)] {
			oplog.Logf("%s: %s: tab %q left out", where, s.Key(), t.Name)
			continue
		}
		names[strings.ToLower(t.Name)] = true
		if t.Open {
			opens++
		}
		tabs = append(tabs, t)
	}
	return tabs, opens
}

// MergeTabs: the tabs All tasks shows a user: everyone's (shared), then
// their own; one of theirs of a shared tab's name (in any case) takes its
// place, one of the Open entry's name is left out (Open is everyone's).
func MergeTabs(shared, own []TaskTab) []TaskTab {
	out := slices.Clone(shared)
	for _, t := range own {
		at := slices.IndexFunc(out, func(s TaskTab) bool { return strings.EqualFold(s.Name, t.Name) })
		switch {
		case at < 0:
			out = append(out, t)
		case !out[at].Open:
			out[at] = t
		}
	}
	return out
}
