package tasksyntax

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
)

// tabsStoreRefused: err is a refusal of kind.
func tabsStoreRefused(err error, kind refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == kind
}

// tabsStoreSet: a full set: Open, then the first tab, then the others,
// each a filter tab of that name.
func tabsStoreSet(names ...string) []TaskTab {
	tabs := []TaskTab{{Name: "Open", Open: true}}
	for _, n := range names {
		tabs = append(tabs, TaskTab{Name: n, Filter: "#" + strings.ToLower(n)})
	}
	return tabs
}

// A tab's name, filter, group, sort and limit, accepted or refused as the
// cases say (go/testdata/tab_cases.json); a taken one is kept as a set
// keeps it.
func TestTabCases(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/tab_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string          `json:"name"`
		Tab  json.RawMessage `json:"tab"`
		OK   bool            `json:"ok"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		tabs, ok := DecodeTabs(json.RawMessage("[" + string(c.Tab) + "]"))
		if !ok || len(tabs) != 1 {
			t.Fatalf("%s: not decoded", c.Name)
		}
		got, err := checkTab(tabs[0])
		if (err == nil) != c.OK || err != nil && !tabsStoreRefused(err, refusal.RefusedInvalid) {
			t.Errorf("%s: %v", c.Name, err)
		}
		if err == nil && (got.Name != strings.TrimSpace(got.Name) || got.Group != strings.ToLower(got.Group)) {
			t.Errorf("%s: kept as %+v", c.Name, got)
		}
	}
}

// A set: My tasks' and everyone's of All tasks hold Open once and a first
// tab (which can't go), one's own of All tasks only filter tabs, none
// too; names unique in any case; at most 12 besides Open. The tab dialog
// shows why a set is refused in these words.
func TestCheckTabs(t *testing.T) {
	many := make([]string, 13)
	for i := range many {
		many[i] = "t" + string(rune('a'+i))
	}
	for _, c := range []struct {
		why  string
		tabs []TaskTab
		s    TabSet
		says string // why not, "" taken
	}{
		{"Open and a first tab", tabsStoreSet("Today"), MineTabs, ""},
		{"Open placed after", append(tabsStoreSet("Today")[1:], TaskTab{Name: "Open", Open: true}), SharedAllTabs, ""},
		{"twelve", tabsStoreSet(many[:12]...), MineTabs, ""},
		{"thirteen", tabsStoreSet(many...), MineTabs, "A set has at most 12 tabs besides Open"},
		{"Open alone", tabsStoreSet(), MineTabs, ""},
		{"the Inbox's: Open alone", tabsStoreSet(), InboxTabs, ""},
		{"the Inbox's: Open with a limit", []TaskTab{{Name: "Open", Open: true, Limit: "20"}}, InboxTabs, ""},
		{"a list's: Open alone", tabsStoreSet(), SharedAllTabs, ""},
		{"Open with a filter", []TaskTab{{Name: "Open", Open: true, Filter: "#a"}}, MineTabs, "The Open tab shows every open task: it has a name and a WIP limit, nothing else"},
		{"the Inbox's: no Open", tabsStoreSet("Soon")[1:], InboxTabs, "A set of tabs has the Open tab once"},
		{"none", nil, SharedAllTabs, "A set of tabs has the Open tab once"},
		{"no Open", tabsStoreSet("Today")[1:], MineTabs, "A set of tabs has the Open tab once"},
		{"Open twice", append(tabsStoreSet("Today"), TaskTab{Name: "Backlog", Open: true}), MineTabs, "A set of tabs has the Open tab once"},
		{"a name twice", tabsStoreSet("Work", "WORK "), MineTabs, "Two tabs are called WORK: each tab has a name of its own"},
		{"a bad tab", append(tabsStoreSet("Today"), TaskTab{Name: "x", Sort: "importance"}), MineTabs, `Not a value for sort: "importance"`},
		{"own: filter tabs", tabsStoreSet("Mine")[1:], OwnAllTabs, ""},
		{"own: none", []TaskTab{}, OwnAllTabs, ""},
		{"own: twelve", tabsStoreSet(many[:12]...)[1:], OwnAllTabs, ""},
		{"own: thirteen", tabsStoreSet(many...)[1:], OwnAllTabs, "A set has at most 12 tabs besides Open"},
		{"own: no Open", tabsStoreSet("Mine"), OwnAllTabs, "Your own tabs of All tasks are filter tabs: the Open tab is everyone's"},
		{"no name", append(tabsStoreSet("Today"), TaskTab{Name: " "}), MineTabs, "A tab's name has 1 to 30 characters, without [ ] ` or a line break"},
		{"a bad filter", append(tabsStoreSet("Today"), TaskTab{Name: "x", Filter: "[[x]]"}), MineTabs, "A tab's filter has at most 300 characters, without [ ] ` or a line break"},
		{"a bad limit", []TaskTab{{Name: "Open", Open: true, Limit: "100"}}, MineTabs, "The limit is a number from 1 to 99"},
	} {
		got, err := CheckTabs(c.tabs, c.s)
		if (err == nil) != (c.says == "") || err != nil && (!tabsStoreRefused(err, refusal.RefusedInvalid) || err.Error() != c.says) {
			t.Errorf("%s: %v", c.why, err)
		}
		if err == nil && len(got) != len(c.tabs) {
			t.Errorf("%s: %v", c.why, got)
		}
	}
}

// What a request's tabs are: a list of objects of a tab's keys, text
// values; anything else isn't a set (null, an object, a key of no tab's).
func TestDecodeTabs(t *testing.T) {
	tabs, ok := DecodeTabs(json.RawMessage(`[{"name": "Open", "open": true}, {"name": "Soon", "filter": "by:+2", "limit": 8}]`))
	if want := []TaskTab{{Name: "Open", Open: true}, {Name: "Soon", Filter: "by:+2", Limit: "8"}}; !ok || !slices.Equal(tabs, want) {
		t.Errorf("decoded %+v %v", tabs, ok)
	}
	if tabs, ok := DecodeTabs(json.RawMessage(`[]`)); !ok || tabs == nil || len(tabs) != 0 {
		t.Errorf("[]: %+v %v", tabs, ok)
	}
	for _, bad := range []string{`null`, `{}`, `"x"`, `[null]`, `[1]`, `[{"name": "x", "fitler": "#a"}]`, `[{"name": ["x"]}]`, `[`} {
		if _, ok := DecodeTabs(json.RawMessage(bad)); ok {
			t.Errorf("%s: taken", bad)
		}
	}
}

// A registry keeps a set one tab per line, empty values left out, and it
// reads back as it was; what the page sends back is what it was given.
func TestEncodeTabs(t *testing.T) {
	tabs := []TaskTab{{Name: "Open", Open: true}, {Name: "Next 2 days", Filter: "by:+2 #work", Group: "day", Sort: "due", Limit: "8"}}
	want := "[\n    {\"name\": \"Open\", \"open\": \"1\"},\n    {\"name\": \"Next 2 days\", \"filter\": \"by:+2 #work\", \"group\": \"day\", \"sort\": \"due\", \"limit\": \"8\"}\n  ]"
	if got := string(EncodeTabs(tabs, 4)); got != want {
		t.Errorf("encoded\n%s", got)
	}
	if back, ok := DecodeTabs(EncodeTabs(tabs, 4)); !ok || !slices.Equal(back, tabs) {
		t.Errorf("read back %+v", back)
	}
	if got := string(EncodeTabs(nil, 4)); got != "[]" {
		t.Errorf("none: %s", got)
	}
}

// tabsStoreRegistry: a registry of that text.
func tabsStoreRegistry(t *testing.T, text string) *taskfiles.Registry {
	t.Helper()
	reg, ok := taskfiles.ParseRegistry([]byte(text))
	if !ok {
		t.Fatal(text)
	}
	return reg
}

// A view that saved no tabs shows the default, Open alone, whatever the
// view's settings hold (a labels or limit of before format 3 is read by
// nothing), and nothing is written; a set as saved, Open alone too; one
// edited by hand loses only its bad tabs, and the default comes back when
// no Open is left of it. One's own tabs of All tasks: none, or the good
// ones, never Open. The Inbox's set is its own key, read as My tasks' is.
func TestTabsIn(t *testing.T) {
	def := []TaskTab{{Name: "Open", Open: true}}
	reg := tabsStoreRegistry(t, `{"mine": {"labels": "Backlog,This_week", "limit": "5"}, "all": {"limit": "300"}}`)
	for _, s := range []TabSet{MineTabs, InboxTabs, SharedAllTabs} {
		if got := TabsIn(reg, s, "x"); !slices.Equal(got, def) {
			t.Errorf("%s's default: %+v", s.Key(), got)
		}
	}
	if got := TabsIn(reg, OwnAllTabs, "x"); got == nil || len(got) != 0 {
		t.Errorf("own, none saved: %+v", got)
	}
	reg = tabsStoreRegistry(t, `{"mine": {"labels": "Backlog"}, "mine_tabs": [{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+2", "sort": "Due"},
		{"name": "soon"}, {"name": "Bad", "group": "week"}, "x"],
		"all_tabs": [{"name": "Open", "open": "1"}, {"name": "Mine", "filter": "#me"}],
		"inbox_tabs": [{"name": "Captured", "open": "1", "limit": "20"}]}`)
	if got, want := TabsIn(reg, MineTabs, "x"), []TaskTab{{Name: "Open", Open: true}, {Name: "Soon", Filter: "by:+2", Sort: "due"}}; !slices.Equal(got, want) {
		t.Errorf("as saved, the bad left out: %+v", got)
	}
	if got, want := TabsIn(reg, OwnAllTabs, "x"), []TaskTab{{Name: "Mine", Filter: "#me"}}; !slices.Equal(got, want) {
		t.Errorf("own, Open left out: %+v", got)
	}
	if got, want := TabsIn(reg, InboxTabs, "x"), []TaskTab{{Name: "Captured", Open: true, Limit: "20"}}; !slices.Equal(got, want) {
		t.Errorf("the Inbox's, Open alone with a limit: %+v", got)
	}
	reg = tabsStoreRegistry(t, `{"mine_tabs": [{"name": "Backlog", "open": "1"}, {"name": "Bad", "group": "week"}], "all_tabs": {}}`)
	if got, want := TabsIn(reg, MineTabs, "x"), []TaskTab{{Name: "Backlog", Open: true}}; !slices.Equal(got, want) {
		t.Errorf("Open alone left: kept, %+v", got)
	}
	if got := TabsIn(reg, SharedAllTabs, "x"); !slices.Equal(got, def) {
		t.Errorf("not a list: the default, %+v", got)
	}
	reg = tabsStoreRegistry(t, `{"mine_tabs": [{"name": "Open", "open": "1", "group": "day"}]}`)
	if got := TabsIn(reg, MineTabs, "x"); !slices.Equal(got, def) {
		t.Errorf("no Open left: the default, %+v", got)
	}
	many := []string{}
	for i := range 13 {
		many = append(many, fmt.Sprintf(`{"name": "T%d", "filter": "#t%d"}`, i, i))
	}
	reg = tabsStoreRegistry(t, `{"mine_tabs": [{"name": "Open", "open": "1"}, `+strings.Join(many, ", ")+`],
		"all_tabs": [{"name": "First", "filter": "#a"}, {"name": "Open", "open": "1"}, {"name": "Backlog", "open": "1"}, {"name": "Bad", "limit": "0"}]}`)
	if got := TabsIn(reg, MineTabs, "x"); len(got) != 13 || !got[0].Open || got[1].Name != "T0" || got[12].Name != "T11" {
		t.Errorf("13 filter tabs: cut to 12, %+v", got)
	}
	if got, want := TabsIn(reg, SharedAllTabs, "x"), []TaskTab{{Name: "First", Filter: "#a"}, {Name: "Open", Open: true}}; !slices.Equal(got, want) {
		t.Errorf("Open twice: the first kept, %+v", got)
	}
	reg = tabsStoreRegistry(t, `{"mine_tabs": [{"name": "Today", "filter": "by:today"}, {"name": "Work", "filter": "#work"}, {"name": "open", "filter": "#b"}],
		"all_tabs": [{"name": "Open", "open": "1"}, {"name": "Later", "open": "1"}, {"name": "later", "filter": "#later"}]}`)
	if got, want := TabsIn(reg, MineTabs, "x"), []TaskTab{{Name: "Open", Open: true}, {Name: "Today", Filter: "by:today"}, {Name: "Work", Filter: "#work"}}; !slices.Equal(got, want) {
		t.Errorf("no Open: the default's put first, the filter tabs kept, %+v", got)
	}
	if got, want := TabsIn(reg, SharedAllTabs, "x"), []TaskTab{{Name: "Open", Open: true}, {Name: "later", Filter: "#later"}}; !slices.Equal(got, want) {
		t.Errorf("an Open left out claims no name, %+v", got)
	}
}

// All tasks shows everyone's tabs, then one's own; one of theirs of a
// shared tab's name takes its place, one named as Open is left out.
func TestMergeTabs(t *testing.T) {
	shared := []TaskTab{{Name: "Open", Open: true}, {Name: "Today", Filter: "by:today"}, {Name: "Work", Filter: "#work"}}
	own := []TaskTab{{Name: "work", Filter: "#work @me"}, {Name: "OPEN", Filter: "#x"}, {Name: "Home", Filter: "#home"}}
	want := []TaskTab{{Name: "Open", Open: true}, {Name: "Today", Filter: "by:today"}, {Name: "work", Filter: "#work @me"}, {Name: "Home", Filter: "#home"}}
	if got := MergeTabs(shared, own); !slices.Equal(got, want) {
		t.Errorf("merged %+v", got)
	}
	if got := MergeTabs(shared, nil); !slices.Equal(got, shared) || &got[0] == &shared[0] {
		t.Errorf("none of one's own: %+v", got)
	}
}
