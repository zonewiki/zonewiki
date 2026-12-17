package tasksyntax

import (
	"testing"
	"zonewiki/internal/taskmodel"
)

// tabStepTextSources: All tasks' set Open + Doing (by:today) and Later;
// the lists shop (Open + Errands), plain (Open + Today) and bare (Open
// alone) in the main space; dev's notes (Open + Sprint) in the space dev.
func tabStepTextSources(full bool) TabStepSources {
	open := TaskTab{Name: "Open", Open: true}
	sets := map[taskmodel.Owner]map[string][]TaskTab{
		taskmodel.SharedOwner: {
			"shop":  {open, {Name: "Errands", Filter: "by:today"}},
			"plain": {open, {Name: "Today", Filter: "by:today"}},
			"bare":  {open},
		},
		taskmodel.SpaceOwner("dev"): {"notes": {open, {Name: "Sprint planning", Filter: "by:+7"}}},
	}
	return TabStepSources{
		All: []TaskTab{open, {Name: "Doing", Filter: "by:today"}, {Name: "Later", Filter: "by:+7"}},
		List: func(ref string, home taskmodel.Owner) ([]TaskTab, bool) {
			owner, name, ok := AddressedList(ref, home, home)
			tabs, has := sets[owner][name]
			return tabs, ok && has
		},
		Full: full,
	}
}

// The step's text rules, each [[tasks: …]] as format 3 reads it: mine=1
// is list=mine; labels= and limit= go, the second label naming the tab an
// All tasks embed opened on; a bare All tasks embed (Full only) opens on
// All tasks' first filter tab; view=today names the first filter tab of
// what it shows, goes on the Inbox and stays on My tasks. Code and what
// needs no change stay as written, and a second step changes nothing.
func TestStepTabsText(t *testing.T) {
	t.Parallel()
	main, dev := taskmodel.SharedOwner, taskmodel.SpaceOwner("dev")
	cases := []struct {
		in   string
		home taskmodel.Owner
		full bool
		want string
	}{
		// mine=1
		{"[[tasks: mine=1]]", main, true, "[[tasks: list=mine]]"},
		{"[[tasks: tag=x mine=yes list=shop view=today]]", main, true, "[[tasks: tag=x list=mine view=today]]"},
		{"[[tasks: mine=0 list=shop]]", main, true, "[[tasks: mine=0 list=shop]]"},
		{"[[tasks: mine=1]]", main, false, "[[tasks: list=mine]]"},
		// labels= and limit=
		{"[[tasks: list=shop labels=A,B limit=3]]", main, false, "[[tasks: list=shop]]"},
		{"[[tasks: labels=Open,Later]]", main, false, "[[tasks: view=Later]]"},
		{"[[tasks: labels=Open,Elsewhere]]", main, false, "[[tasks: view=Doing]]"},
		{"[[tasks: labels=Open,Later view=open]]", main, true, "[[tasks: view=open]]"},
		{"[[tasks: limit=4]]", main, false, "[[tasks: ]]"},
		{"[[tasks: LIMIT=4 tag=x]]", main, true, "[[tasks: tag=x view=Doing]]"},
		// a bare All tasks embed
		{"[[tasks:]]", main, true, "[[tasks: view=Doing]]"},
		{"[[tasks: tag=x  assignee=me ]]", main, true, "[[tasks: tag=x assignee=me view=Doing ]]"},
		{"[[tasks:]]", main, false, "[[tasks:]]"},
		{"[[tasks: list=shop]]", main, true, "[[tasks: list=shop]]"},
		{"[[tasks: updates=1]]", main, true, "[[tasks: updates=1]]"},
		{"[[tasks: view=closed]]", main, true, "[[tasks: view=closed]]"},
		// view=today
		{"[[tasks: list=shop view=today]]", main, false, "[[tasks: list=shop view=Errands]]"},
		{"[[tasks: list=shop view=Today]]", main, true, "[[tasks: list=shop view=Errands]]"},
		{"[[tasks: list=plain view=today]]", main, true, "[[tasks: list=plain view=today]]"},
		{"[[tasks: list=bare view=today]]", main, true, "[[tasks: list=bare view=today]]"},
		{"[[tasks: list=notes view=today]]", dev, true, "[[tasks: list=notes view=Sprint_planning]]"},
		{"[[tasks: list=notes view=today]]", main, true, "[[tasks: list=notes view=today]]"},
		{"[[tasks: list=dev/notes view=today]]", main, true, "[[tasks: list=dev/notes view=Sprint_planning]]"},
		{"[[tasks: view=today]]", main, true, "[[tasks: view=Doing]]"},
		{"[[tasks: list=all view=today]]", main, true, "[[tasks: list=all view=Doing]]"},
		{"[[tasks: list=inbox view=today tag=x]]", main, true, "[[tasks: list=inbox tag=x]]"},
		{"[[tasks: list=none view=today]]", main, false, "[[tasks: list=none]]"},
		{"[[tasks: list=mine view=today]]", main, true, "[[tasks: list=mine view=today]]"},
		{"[[tasks: mine=1 view=today]]", main, true, "[[tasks: list=mine view=today]]"},
		{"[[tasks: list=gone view=today]]", main, true, "[[tasks: list=gone view=today]]"},
		// code, and the text around
		{"See `[[tasks: mine=1]]` and\n```\n[[tasks: labels=a,b]]\n```\n", main, true, "See `[[tasks: mine=1]]` and\n```\n[[tasks: labels=a,b]]\n```\n"},
		{"a [[tasks: mine=1]] b [[Tasks: list=shop view=today]] c", main, true, "a [[tasks: list=mine]] b [[Tasks: list=shop view=Errands]] c"},
		{"no embed, [[Tasks]] a link", main, true, "no embed, [[Tasks]] a link"},
	}
	for _, c := range cases {
		src := tabStepTextSources(c.full)
		got := StepTabsText(c.in, c.home, src, "page")
		if got != c.want {
			t.Errorf("full=%v %q:\n got %q\nwant %q", c.full, c.in, got, c.want)
		}
		if again := StepTabsText(got, c.home, src, "page"); again != got {
			t.Errorf("full=%v %q: a second step changed %q to %q", c.full, c.in, got, again)
		}
	}
}

// After the step nothing reads labels= or limit= of an embed.
func TestParseTasksParamsTakesNoLabelsOrLimit(t *testing.T) {
	t.Parallel()
	p := ParseTasksParams("labels=A,B limit=3 tag=x")
	if p.Has("labels") || p.Has("limit") || p.Get("tag") != "x" || len(p.Keys) != 1 {
		t.Errorf("ParseTasksParams took %v", p.M)
	}
}
