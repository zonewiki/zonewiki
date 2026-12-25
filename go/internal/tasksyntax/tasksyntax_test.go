package tasksyntax

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/taskmodel"
)

func TestRenameTagInText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop keep=1]]", "[[tasks: list=shop keep=1]]"}, // a list is no tag (RenameListInText)
		{"[[tasks: tag=work,-shop]]", "[[tasks: tag=work,-food]]"},
		{"[[tasks: tag=#shop|home new=shop,x]]", "[[tasks: tag=#food|home new=food,x]]"},
		{"[[tasks: list=shopping tag=workshop labels=shop,b]]", "[[tasks: list=shopping tag=workshop labels=shop,b]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=shop)"},
		{"[go](/tasks?view=open&tag=shop#x)", "[go](/tasks?view=open&tag=food#x)"},
		{"http://wiki.lan/tasks?list=shop and /tasks?tag=a%7Cshop", "http://wiki.lan/tasks?list=shop and /tasks?tag=a%7Cfood"},
		{"[go](/tasks?list=other&view=shop)", "[go](/tasks?list=other&view=shop)"},
		{"/mytasks?list=shop", "/mytasks?list=shop"},
		{"#shop and shop stay, [[shop]] too", "#shop and shop stay, [[shop]] too"},
		{"`[[tasks: list=shop]]` and `/tasks?list=shop`", "`[[tasks: list=shop]]` and `/tasks?list=shop`"},
		{"```\n[[tasks: list=shop]]\n```\n", "```\n[[tasks: list=shop]]\n```\n"},
	} {
		if got := RenameTagInText(c.in, "shop", "food"); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	if got := RenameTagInText("[[tasks: list=shop tag=shop]]", "shop", "Food"); got != "[[tasks: list=shop tag=Food]]" {
		t.Errorf("a tag keeps its spelling, a list of that name its name: %q", got)
	}
}

// A pipe of a tag's own is written \| in a filter, and a rename reads and
// writes it so.
func TestRenameTagWithAPipeInText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, old, name, want string }{
		{`[[tasks: tag=a\|b]]`, "b", "x", `[[tasks: tag=a\|b]]`},
		{`[[tasks: tag=a\|b|b]]`, "b", "x", `[[tasks: tag=a\|b|x]]`},
		{`[[tasks: tag=c|#A\|b]]`, "a|b", "x", `[[tasks: tag=c|#x]]`},
		{`[[tasks: tag=a|b]]`, "a|b", "x", `[[tasks: tag=a|b]]`},
		{`[[tasks: tag=c,-b]]`, "b", "x|y", `[[tasks: tag=c,-x\|y]]`},
		{"/tasks?tag=a%5C%7Cb", "b", "x", "/tasks?tag=a%5C%7Cb"},
		{"/tasks?tag=a%5C%7Cb", "a|b", "x", "/tasks?tag=x"},
	} {
		if got := RenameTagInText(c.in, c.old, c.name); got != c.want {
			t.Errorf("%q, %s to %s: got %q, want %q", c.in, c.old, c.name, got, c.want)
		}
	}
	if p := ParseTasksParams(`tag=a\|b`); EmbedUsesTag(p, "b") || !EmbedUsesTag(p, "a|b") {
		t.Error(`tag=a\|b names the tag a|b, not b`)
	}
}

// A list's rename in text: the embeds and /tasks links that name it, by
// what the renamer says an address becomes; code and everything else stay.
// Here the main space's shop becomes food.
func TestRenameListInText(t *testing.T) {
	t.Parallel()
	keep := func(ref string, home taskmodel.Owner) string {
		if ListRefIn(ref, home) != "shop" {
			return ref
		}
		a := ParseListAddress(ref)
		a.Name = "food"
		return a.String()
	}
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop keep=1]]", "[[tasks: list=food keep=1]]"},
		{"[[tasks:  LIST=Shop   view=open]]", "[[tasks:  LIST=food   view=open]]"},
		{"[[tasks: list=main/shop]]", "[[tasks: list=main/food]]"},
		{"[[tasks: list=dev/shop]]", "[[tasks: list=dev/shop]]"},
		{"[[tasks: tag=shop new=shop]]", "[[tasks: tag=shop new=shop]]"},
		{"[[tasks: list=shopping labels=shop,b]]", "[[tasks: list=shopping labels=shop,b]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=food)"},
		{"http://wiki.lan/tasks?view=open&list=shop#x and /tasks?tag=shop", "http://wiki.lan/tasks?view=open&list=food#x and /tasks?tag=shop"},
		{"[go](/tasks?list=main%2Fshop)", "[go](/tasks?list=main/food)"},
		{"[go](/tasks?list=dev/shop)", "[go](/tasks?list=dev/shop)"},
		{"/mytasks?list=shop", "/mytasks?list=shop"},
		{"#shop and shop stay, [[shop]] too", "#shop and shop stay, [[shop]] too"},
		{"`[[tasks: list=shop]]` and `/tasks?list=shop`", "`[[tasks: list=shop]]` and `/tasks?list=shop`"},
		{"```\n[[tasks: list=shop]]\n```\n", "```\n[[tasks: list=shop]]\n```\n"},
	} {
		if got := RenameListInText(c.in, taskmodel.SharedOwner(), keep); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	// On a page of the space dev an embed's plain name is dev's list, a
	// link's the main space's, as the Tasks page reads it.
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop]]", "[[tasks: list=shop]]"},
		{"[[tasks: list=main/shop]]", "[[tasks: list=main/food]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=food)"},
	} {
		if got := RenameListInText(c.in, taskmodel.SpaceOwner("dev"), keep); got != c.want {
			t.Errorf("on dev's page %q: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseTasksParams(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]map[string]string{
		"":         {},
		"tag=work": {"tag": "work"},
		"tag=work view=plan limit=5 sort=due_date": {"tag": "work", "view": "plan", "sort": "due_date"},
		"labels=A,B tag=x":                         {"tag": "x"},
		"list=groceries":                           {"list": "groceries"},
		"list=mine view=Today":                     {"list": "mine", "view": "Today"},
		"LIST=all":                                 {"list": "all"},
		"mine=1":                                   {"mine": "1"},
		"Tag=work VIEW=plan":                       {"tag": "work", "view": "plan"},
	} {
		if got := ParseTasksParams(raw).M; !reflect.DeepEqual(got, want) {
			t.Errorf("ParseTasksParams(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestSetEmbedArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args string
		set  map[string]string
		want string
	}{
		{"", map[string]string{"view": "open"}, "view=open"},
		{"tag=work view=focus", map[string]string{"view": "plan"}, "tag=work view=plan"},
		{"tag=work view=focus limit=5", map[string]string{"view": ""}, "tag=work limit=5"},
		// New ones go last, in the keys' order; what it doesn't know stays.
		{"keep=1 odd", map[string]string{"group": "day", "tag": "a|b"}, "keep=1 odd tag=a|b group=day"},
		// A param written twice is written once, where it first was.
		{"View=open list=shop view=plan", map[string]string{"view": "focus"}, "view=focus list=shop"},
	}
	for _, c := range cases {
		if got := SetEmbedArgs(c.args, c.set); got != c.want {
			t.Errorf("SetEmbedArgs(%q, %v) = %q, want %q", c.args, c.set, got, c.want)
		}
	}
}

func TestSetEmbedParams(t *testing.T) {
	t.Parallel()
	text := "# Shop\n\n`[[tasks: tag=code]]`\n\n[[tasks:]]\n\ntext [[Tasks: list=shop  keep=1 ]] more\n\n[[TASKS:]]\n\n[[tasks: tag=a]]\n"
	cases := []struct {
		n    int
		was  string
		set  map[string]string
		want string
	}{
		{0, "", map[string]string{"view": "open"}, "[[tasks: view=open]]"},
		{1, "list=shop  keep=1 ", map[string]string{"group": "day"}, "[[Tasks: list=shop keep=1 group=day]]"},
		{1, "list=shop  keep=1 ", map[string]string{"keep": ""}, "[[Tasks: list=shop]]"},
		{2, "", map[string]string{"group": "none"}, "[[TASKS: group=none]]"},
		{3, "tag=a", map[string]string{"tag": ""}, "[[tasks:]]"},
	}
	for _, c := range cases {
		got, err := SetEmbedParams(text, c.n, c.was, c.set)
		if err != nil {
			t.Errorf("SetEmbedParams(%d, %q): %v", c.n, c.was, err)
			continue
		}
		embeds := TasksRE.FindAllString(got, -1)
		// The one in code is found here (the text isn't masked) and stays.
		if embeds[0] != "[[tasks: tag=code]]" || embeds[c.n+1] != c.want {
			t.Errorf("SetEmbedParams(%d, %v): embeds %q, want %q", c.n, c.set, embeds, c.want)
		}
		if len(got)-len(c.want) != len(text)-len(TasksRE.FindAllString(text, -1)[c.n+1]) {
			t.Errorf("SetEmbedParams(%d, %v) changed more than the embed: %q", c.n, c.set, got)
		}
	}
	// The embed isn't as the dialog saw it, or isn't there.
	for _, c := range []struct {
		n   int
		was string
	}{{0, "view=open"}, {1, "list=shop keep=1"}, {4, ""}, {-1, ""}} {
		if _, err := SetEmbedParams(text, c.n, c.was, map[string]string{"view": "open"}); !errors.Is(err, ErrEmbedChanged) {
			t.Errorf("SetEmbedParams(%d, %q): %v, want ErrEmbedChanged", c.n, c.was, err)
		}
	}
}

func TestCheckEmbedSettings(t *testing.T) {
	t.Parallel()
	got, err := CheckEmbedSettings(map[string]string{"view": " Open ", "group": "NONE", "tag": "a|b", "assignee": "me"}, EmbedSettingKeys)
	want := map[string]string{"view": "open", "group": "none", "tag": "a|b", "assignee": "me"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("CheckEmbedSettings = %v, %v, want %v", got, err, want)
	}
	// An embed says which tasks and how: what they are is set where they are.
	for _, bad := range []map[string]string{
		{"view": "focus"}, {"view": "plan"}, {"view": "Plan"}, {"view": "a_tab_name_of_thirty_one_runes_"}, {"view": "a]"}, {"plan": "off"}, {"group": "week"}, {"pin": "1"},
		{"tag": "a b"}, {"tag": "a]]"}, {"keep": "1"}, {"list": "shop"},
		{"limit": "7"}, {"labels": "To_buy,Cart"}, {"new": "a"},
	} {
		if _, err := CheckEmbedSettings(bad, EmbedSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed", bad)
		}
	}
	// view= names a tab too, kept as written (1-30 runes, "_" for a space).
	for _, v := range []string{"week", "Next_2_days", "Überfällig", "a_tab_name_of_thirty_runes_ok_"} {
		if got, err := CheckEmbedSettings(map[string]string{"view": " " + v}, EmbedSettingKeys); err != nil || got["view"] != v {
			t.Errorf("CheckEmbedSettings(view=%s) = %v, %v", v, got, err)
		}
		if got, err := CheckEmbedSettings(map[string]string{"view": v}, ListSettingKeys); err != nil || got["view"] != v {
			t.Errorf("CheckEmbedSettings(view=%s) for a list = %v, %v", v, got, err)
		}
	}
	got, err = CheckEmbedSettings(map[string]string{"view": "open", "group": "list", "new": "#a,b"}, AllSettingKeys)
	want = map[string]string{"view": "open", "group": "list", "new": "a,b"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("CheckEmbedSettings for All tasks = %v, %v, want %v", got, err, want)
	}
	// The tabs' names and limits are the tabs' (SetTabs), of All tasks, of
	// My tasks and the Inbox, and of a list.
	for _, bad := range []map[string]string{{"group": "week"}, {"limit": "7"}, {"labels": "To_buy,Cart"}} {
		if _, err := CheckEmbedSettings(bad, ListSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed for a list", bad)
		}
		if _, err := CheckEmbedSettings(bad, AllSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed for All tasks", bad)
		}
		if _, err := CheckEmbedSettings(bad, MineSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed for My tasks", bad)
		}
	}
	// All tasks has no filter, list or pin.
	for _, k := range []string{"tag", "list", "pin"} {
		if _, err := CheckEmbedSettings(map[string]string{k: "1"}, AllSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%s) passed for All tasks", k)
		}
	}
}

func TestNewTaskTags(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string][]string{
		"list=Shop tag=weekly,food": {"weekly", "food"}, // its list is no tag
		"tag=work,-mary":            {"work"},
		"list=task tag=a|b":         nil,
		"":                          nil,
		"tag=weekly new=Milk,eggs":  {"Milk", "eggs"}, // new= in place of the filter's
	} {
		if got := NewTaskTags(ParseTasksParams(raw)); len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Errorf("NewTaskTags(%q) = %q, want %q", raw, got, want)
		}
	}
}

// An embed's tag= on the server (the due count), as tasks-core.js reads it.
func TestTagParamMatches(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		raw  string
		tags []string
		want bool
	}{
		{"", []string{"a"}, true}, {"a", []string{"A", "b"}, true}, {"a,b", []string{"a"}, false}, {"a,b", []string{"a", "b"}, true},
		{"a,-b", []string{"a", "b"}, false}, {"a,-b", []string{"a"}, true}, {"a|b", []string{"b"}, true}, {"a|b", []string{"c"}, false},
		// \| is a pipe of the tag's own.
		{`a\|b`, []string{"A|b"}, true}, {`a\|b`, []string{"b"}, false}, {`a\|b`, []string{"a", "b"}, false},
		{`c|#a\|b`, []string{"a|b"}, true}, {`c|a\|b`, []string{"c"}, true}, {`c|a\|b`, []string{"b"}, false},
	} {
		if got := TagParamMatches(&taskmodel.Task{Tags: c.tags}, c.raw); got != c.want {
			t.Errorf("tag=%q on %v: %v", c.raw, c.tags, got)
		}
	}
}

func TestRetag(t *testing.T) {
	t.Parallel()
	got := Retag([]string{"Work", "home"}, []string{"work", "New", "new"}, []string{"HOME"})
	if !reflect.DeepEqual(got, []string{"Work", "New"}) {
		t.Errorf("retag: %q", got)
	}
	if got := Retag(nil, nil, nil); got == nil || len(got) != 0 {
		t.Errorf("retag of nothing: %#v", got)
	}
}

// A tag named in add and in remove in two spellings is spelled as in add,
// where it stands; one that isn't there isn't put on, and one named the
// same in both goes.
func TestRetagSpellsATagAnew(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ tags, add, remove, want string }{
		"in its place":              {"a work b", "Work", "work", "a Work b"},
		"beside other changes":      {"a work b", "new Work", "a work", "Work b new"},
		"spelled otherwise by then": {"WORK b", "Work", "work", "Work b"},
		"taken off by then":         {"b", "Work", "work", "b"},
		"the same in both":          {"work b", "Work", "Work", "b"},
		"the same, not there":       {"b", "work", "work", "b"},
		"added in two spellings":    {"work b", "Work WORK", "work", "Work b"},
		"only a prefix of others":   {"work work/a workshop", "Work", "work", "Work work/a workshop"},
	} {
		if got := strings.Join(Retag(strings.Fields(c.tags), strings.Fields(c.add), strings.Fields(c.remove)), " "); got != c.want {
			t.Errorf("%s: %q, not %q", name, got, c.want)
		}
	}
}

// view= of an embed or a list: a view's name lowercase, a tab's as
// written, nothing for a retired name or what can't be a tab's.
func TestEmbedViewNamesATab(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"view=Today": "Today", "view=today": "today", "view=CLOSED": "closed", "view=Next_2_days": "Next_2_days",
		"view=focus": "", "view=Plan": "", "": "", "view=a_tab_name_of_thirty_one_runes_": "",
	} {
		if got := EmbedView(ParseTasksParams(raw)); got != want {
			t.Errorf("EmbedView(%q) = %q, want %q", raw, got, want)
		}
	}
}

// The tab view= opens: open and closed keep their meaning over a tab of
// that name; another word, today too, is the first filter tab of its name
// ("_" and a space alike, runs of spaces as one, any case), never the
// Open tab; an unknown one is as no view= (""), and so is today where no
// tab is named so.
func TestOpenedTabMatchesTheTabsDrawn(t *testing.T) {
	t.Parallel()
	tabs := []TaskTab{{Name: "Backlog", Open: true}, {Name: "Today", Filter: "by:today"}, {Name: "Open", Filter: "#x"},
		{Name: "Next  2\u00a0days", Filter: "by:+2d"}, {Name: "next_2 DAYS", Filter: "#y"}, {Name: "Closed", Filter: "#z"}}
	for view, want := range map[string]string{
		"": "", "today": "Today", "TODAY": "Today", "open": "open", "closed": "closed",
		"next_2_days": "Next  2\u00a0days", "NEXT__2_DAYS": "Next  2\u00a0days", "backlog": "", "gone": "",
	} {
		if got := OpenedTab(view, tabs, "page"); got != want {
			t.Errorf("OpenedTab(%q) = %q, want %q", view, got, want)
		}
	}
	// Today is no keyword: without a tab of that name it opens as without view=.
	for _, set := range [][]TaskTab{{{Name: "Open", Open: true}}, {{Name: "Today", Open: true}, {Name: "Soon", Filter: "by:+7"}}} {
		if got := OpenedTab("today", set, ""); got != "" {
			t.Errorf("OpenedTab(today) of %v = %q, want none", set, got)
		}
	}
}

// labels= and limit= of an embed, from before format 3, are read by nothing.
func TestParseTasksParamsTakesNoLabelsOrLimit(t *testing.T) {
	t.Parallel()
	p := ParseTasksParams("labels=A,B limit=3 tag=x")
	if p.Has("labels") || p.Has("limit") || p.Get("tag") != "x" || len(p.Keys) != 1 {
		t.Errorf("ParseTasksParams took %v", p.M)
	}
}
