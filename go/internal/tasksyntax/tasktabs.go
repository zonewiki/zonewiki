// This file: a view's tabs as saved filters (My tasks', the Inbox's, All
// tasks', a list's): a tab, a set of them, how a registry keeps a set, a
// user's own tabs of each list (list_tabs), and the default set, Open
// alone.

package tasksyntax

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
)

// TaskTab: a tab of a view's tab control: its name and the filter words it
// shows (Filter, as typed), its grouping, sort and WIP limit ("" none).
// Open: the entry of the Open tab, every open task, which has a name and a
// WIP limit and nothing else.
type TaskTab struct {
	Name   string
	Open   bool
	Filter string
	Group  string
	Sort   string
	Limit  string
}

// TabSet: which set of tabs is meant, by where it is kept: MineTabs, a
// user's My tasks (mine_tabs in their registry); InboxTabs, a user's Inbox
// (inbox_tabs in their registry, kept as My tasks' are); SharedAllTabs,
// everyone's of All tasks (all_tabs in the shared registry); OwnAllTabs, a
// user's own tabs of All tasks (all_tabs in their registry), shown after
// the shared ones (MergeTabs).
type TabSet int

// The sets of tabs, by where they are kept (TabSet).
const (
	MineTabs TabSet = iota
	SharedAllTabs
	OwnAllTabs
	InboxTabs
)

// Key: the registry's key the set is kept under.
func (s TabSet) Key() string {
	switch s {
	case MineTabs:
		return "mine_tabs"
	case InboxTabs:
		return "inbox_tabs"
	}
	return "all_tabs"
}

// tabSorts: the orders a tab may sort by; tabKeys: a tab's keys as a
// registry keeps them, in order.
var (
	tabSorts = []string{"manual", "due", "created"}
	tabKeys  = []string{"name", "open", "filter", "group", "sort", "limit"}
)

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
	case t.Open && t.Filter+t.Group+t.Sort != "":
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
// can't be it. My tasks', the Inbox's and everyone's set of All tasks (a
// list's too) hold the Open entry once and 0 to 12 filter tabs: Open alone
// is a set; a user's own tabs of All tasks are 0 to 12 filter tabs, no
// Open (which is the shared set's). Names are unique, in any case.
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
// commit shows the tab that changed), each tab indent spaces in and the
// closing "]" two less (4: a top-level key's; 6: a list's entry's and a
// member of list_tabs'); what is empty has no key.
func EncodeTabs(tabs []TaskTab, indent int) json.RawMessage {
	if len(tabs) == 0 {
		return json.RawMessage("[]")
	}
	var b bytes.Buffer
	b.WriteString("[")
	for i, t := range tabs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("\n" + strings.Repeat(" ", indent) + "{")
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
	b.WriteString("\n" + strings.Repeat(" ", max(0, indent-2)) + "]")
	return b.Bytes()
}

// DefaultTabs: the tabs of a view that saved none, whatever its source:
// Open alone. No code makes a filter tab for a kind of source.
func DefaultTabs() []TaskTab {
	return []TaskTab{{Name: "Open", Open: true}}
}

// tabOf: the tab a registry's object o says, unchecked.
func tabOf(o jsonobj.Obj) TaskTab {
	return TaskTab{Name: o.Str("name"), Open: IsTrue(o.Str("open")), Filter: o.Str("filter"), Group: o.Str("group"),
		Sort: o.Str("sort"), Limit: o.Str("limit")}
}

// lenientTabs: of raw's tabs, those checkTab takes, each on its own: one
// that is wrong (a registry edited by hand) is left out and logged. where:
// the file, for the log.
func lenientTabs(raw json.RawMessage, where string) []TaskTab {
	var out []TaskTab
	for _, o := range jsonobj.List(raw) {
		t, err := checkTab(tabOf(o))
		if err != nil {
			oplog.Logf("%s: a tab: %v", where, err)
			continue
		}
		out = append(out, t)
	}
	return out
}

// TabsIn: set s as reg keeps it (tabsFrom, with s's rules and the
// default, DefaultTabs). where: the file, for the log.
func TabsIn(reg *taskfiles.Registry, s TabSet, where string) []TaskTab {
	return tabsFrom(reg.Raw(s.Key()), DefaultTabs(), s, where+": "+s.Key())
}

// tabsFrom: the set of tabs raw holds, read leniently (lenientTabs), as
// the view shows it, mended as a save would be refused, what is left out
// logged: of Open entries the first alone, of two tabs with one name the
// first kept (a tab left out claims no name), of filter tabs the first 12
// (tabsMax). rules: the set whose rules it follows. One's own tabs
// (OwnAllTabs: of All tasks, of a list) keep no Open, and are none when
// there are none. A set with Open (MineTabs, InboxTabs, SharedAllTabs: My
// tasks', the Inbox's, everyone's of All tasks, a list's shared set) is
// def when no Open is left of it, and Open alone where that is all it
// holds; filter tabs without Open get def's Open first. label: the file
// and key, for the log.
func tabsFrom(raw json.RawMessage, def []TaskTab, rules TabSet, label string) []TaskTab {
	read := lenientTabs(raw, label)
	if rules != OwnAllTabs && len(read) > 0 && !slices.ContainsFunc(read, func(t TaskTab) bool { return t.Open }) {
		oplog.Logf("%s: no Open, the default's put first", label)
		read = append([]TaskTab{def[0]}, read...)
	}
	tabs, opens := mendTabs(read, rules, label)
	if rules == OwnAllTabs || opens == 1 {
		return tabs
	}
	if raw != nil {
		oplog.Logf("%s: no tab left, the default shown", label)
	}
	return def
}

// mendTabs: of read, what a save of a set of s's rules would take, in
// order, and how many Open entries are among it: the first Open (none in
// one's own), of two with one name the first (one left out claims none),
// the first tabsMax filter tabs; what is left out is logged (label).
func mendTabs(read []TaskTab, s TabSet, label string) ([]TaskTab, int) {
	tabs, opens, names := []TaskTab{}, 0, map[string]bool{}
	for _, t := range read {
		if t.Open && (s == OwnAllTabs || opens > 0) || !t.Open && len(tabs)-opens >= tabsMax || names[strings.ToLower(t.Name)] {
			oplog.Logf("%s: tab %q left out", label, t.Name)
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

// ListTabsOf: the list l's shared set of tabs as its view shows it: the
// "tabs" of its registry's entry (ListInfo.Tabs) read as everyone's of All
// tasks are (tabsFrom, its default Open alone), a wrong one logged when
// drawn.
func ListTabsOf(l ListInfo) []TaskTab {
	return tabsFrom(l.Tabs, DefaultTabs(), SharedAllTabs, "list "+l.Ref+": tabs")
}

// listTabsKey: the key of a user's registry that holds their own tabs of
// lists: {"<list ref>": [tabs], …}, keyed by the list's address as pins
// keep it (ListInfo.Ref, read in the main space). It is changed a key at
// a time and never written whole: every other key's value stays as the
// file has it, byte for byte, be it no set of tabs (written by hand).
const listTabsKey = "list_tabs"

// listTabsRaw: reg's list_tabs as the file has it; nil where there is
// none, and where it is null, which holds nothing (a save writes an
// object in its place).
func listTabsRaw(reg *taskfiles.Registry) json.RawMessage {
	if raw := reg.Raw(listTabsKey); !jsonobj.IsNull(raw) {
		return raw
	}
	return nil
}

// listTabsMember: a member of list_tabs as the file has it: its key read
// (name) and as written (key), its value, and where that starts in the
// object read (at).
type listTabsMember struct {
	name     string
	key, val json.RawMessage
	at       int
}

// listTabsMembers: the members of raw, a JSON object, in the file's order,
// each key and value as written (two of one name both); ok false when raw
// is no object.
func listTabsMembers(raw json.RawMessage) (members []listTabsMember, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	for dec.More() {
		from := dec.InputOffset()
		tok, err := dec.Token()
		name, isKey := tok.(string)
		if err != nil || !isKey {
			return nil, false
		}
		key := bytes.TrimLeft(raw[from:dec.InputOffset()], " \t\r\n,")
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, false
		}
		members = append(members, listTabsMember{name, key, val, int(dec.InputOffset()) - len(val)})
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return members, true
}

// encodeListTabs: list_tabs of members, a member a line (its value as it
// is), at a top-level key's indent; nil (no key) for none.
func encodeListTabs(members []listTabsMember) json.RawMessage {
	if len(members) == 0 {
		return nil
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("\n    ")
		b.Write(m.key)
		b.WriteString(": ")
		b.Write(m.val)
	}
	b.WriteString("\n  }")
	return b.Bytes()
}

// editListTabs: reg's list_tabs with edit's members in their place, written
// only when changed says so; false, nothing changed, where there is no
// list_tabs, and where it is no object, which is left as it is (logged:
// what follows a list never replaces what it can't read).
func editListTabs(reg *taskfiles.Registry, where string, edit func([]listTabsMember) ([]listTabsMember, bool)) bool {
	raw := listTabsRaw(reg)
	if raw == nil {
		return false
	}
	members, ok := listTabsMembers(raw)
	if !ok {
		oplog.Logf("%s: %s: no object, left as it is", where, listTabsKey)
		return false
	}
	members, changed := edit(members)
	if changed {
		reg.SetRaw(listTabsKey, encodeListTabs(members))
	}
	return changed
}

// renameListTabs: reg's list_tabs with each key rename changes renamed
// (its value as it is); how many were. A key renamed onto one that
// stays as it is (a stale key of a list gone) takes its place; of two
// renamed onto one name the first, the other keeps its key (logged) and
// is no stale key to a third renamed onto that, so nothing is lost.
func renameListTabs(reg *taskfiles.Registry, rename func(ref string) string, where string) int {
	n := 0
	editListTabs(reg, where, func(members []listTabsMember) ([]listTabsMember, bool) {
		out, stays, renamed := slices.Clone(members), make([]bool, len(members)), map[string]bool{}
		for i, m := range out {
			switch n := rename(m.name); {
			case n == m.name:
				stays[i] = true
			case renamed[n]:
				oplog.Logf("%s: %s: %q not renamed to %q, which another key took", where, listTabsKey, m.name, n)
			default:
				renamed[n] = true
				out[i].name, out[i].key = n, json.RawMessage(jsonobj.Text(n))
			}
		}
		var kept []listTabsMember
		for i, m := range out {
			if !stays[i] || !renamed[m.name] {
				kept = append(kept, m)
			}
		}
		n = len(renamed)
		return kept, n > 0
	})
	return n
}

// dropListTabs: reg's list_tabs without the keys drop names; true when one
// went.
func dropListTabs(reg *taskfiles.Registry, drop func(ref string) bool, where string) bool {
	return editListTabs(reg, where, func(members []listTabsMember) ([]listTabsMember, bool) {
		kept := slices.DeleteFunc(slices.Clone(members), func(m listTabsMember) bool { return drop(m.name) })
		return kept, len(kept) != len(members)
	})
}

// OwnListTabs: the user's own tabs of the list ref (ListInfo.Ref) in their
// registry reg, as a view shows them: the value of list_tabs' key ref
// (that key as it is spelled; the first of two) read as one's own of All
// tasks are (tabsFrom: no Open, none when there are none). A list_tabs that
// is no object holds none (logged). where: the file, for the log.
func OwnListTabs(reg *taskfiles.Registry, ref, where string) []TaskTab {
	raw := listTabsRaw(reg)
	if raw == nil {
		return []TaskTab{}
	}
	members, ok := listTabsMembers(raw)
	if !ok {
		oplog.Logf("%s: %s: no object, none read", where, listTabsKey)
	}
	at := slices.IndexFunc(members, func(m listTabsMember) bool { return m.name == ref })
	if at < 0 {
		return []TaskTab{}
	}
	return tabsFrom(members[at].val, nil, OwnAllTabs, where+": "+listTabsKey+": "+ref)
}

// SetOwnListTabs: reg with the user's own tabs of the list ref (as
// CheckTabs gave them for OwnAllTabs) from now in list_tabs' key ref (the
// first of that spelling, the one read), a tab a line; none takes out
// every key of that spelling (and list_tabs, when they were the last).
// Every other key stays as it is, never pruned. A list_tabs that is no
// object (null aside, which is none) is ErrCorrupt: refused, never
// replaced.
func SetOwnListTabs(reg *taskfiles.Registry, ref string, tabs []TaskTab) error {
	var members []listTabsMember
	if raw := listTabsRaw(reg); raw != nil {
		var ok bool
		if members, ok = listTabsMembers(raw); !ok {
			return taskfiles.ErrCorrupt
		}
	}
	at := slices.IndexFunc(members, func(m listTabsMember) bool { return m.name == ref })
	switch {
	case len(tabs) == 0 && at >= 0:
		members = slices.DeleteFunc(members, func(m listTabsMember) bool { return m.name == ref })
	case len(tabs) == 0:
		return nil
	case at >= 0:
		members[at].val = EncodeTabs(tabs, 6)
	default:
		members = append(members, listTabsMember{name: ref, key: json.RawMessage(jsonobj.Text(ref)), val: EncodeTabs(tabs, 6)})
	}
	reg.SetRaw(listTabsKey, encodeListTabs(members))
	return nil
}
