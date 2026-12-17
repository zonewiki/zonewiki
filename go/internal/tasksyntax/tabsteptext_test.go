package tasksyntax

import (
	"testing"
	"zonewiki/internal/taskmodel"
)

// tabStepTextSources: All tasks' set Open + Doing (by:today), Later and
// Closed; the lists shop (Open + Errands), plain (Open + Today), shut
// (Open + Closed) and bare (Open alone) in the main space; dev's notes
// (Open + Sprint planning) in the space dev, hush's plans (Open + Next)
// in the space hush.
func tabStepTextSources(full bool) TabStepSources {
	open := TaskTab{Name: "Open", Open: true}
	sets := map[taskmodel.Owner]map[string][]TaskTab{
		taskmodel.SharedOwner(): {
			"shop":  {open, {Name: "Errands", Filter: "by:today"}},
			"plain": {open, {Name: "Today", Filter: "by:today"}},
			"shut":  {open, {Name: "Closed", Filter: "by:today"}},
			"bare":  {open},
		},
		taskmodel.SpaceOwner("dev"):  {"notes": {open, {Name: "Sprint planning", Filter: "by:+7"}}},
		taskmodel.SpaceOwner("hush"): {"plans": {open, {Name: "Next", Filter: "by:+7"}}},
	}
	return TabStepSources{
		All: []TaskTab{open, {Name: "Doing", Filter: "by:today"}, {Name: "Later", Filter: "by:+7"}, {Name: "Closed", Filter: "by:+30"}},
		List: func(ref string, home taskmodel.Owner) ([]TaskTab, taskmodel.Owner, bool) {
			owner, name, ok := AddressedList(ref, home, home)
			tabs, has := sets[owner][name]
			return tabs, owner, ok && has
		},
		Full: full,
	}
}

// tabStepTextHome: the text of home's place, whose readers all see the
// main space but in hush and bob's, whom a narrowed main space leaves out.
func tabStepTextHome(home taskmodel.Owner) TabStepHome {
	return TabStepHome{Lists: home, SeesMain: home != taskmodel.SpaceOwner("hush") && home != taskmodel.UserOwner("bob")}
}

// The step's text rules, each [[tasks: …]] as format 3 reads it: mine=1
// is list=mine; labels= and limit= go, the second label naming the tab an
// All tasks embed opened on; a bare All tasks embed (Full only) opens on
// All tasks' first filter tab; view=today names the first filter tab of
// what it shows, goes on the Inbox and stays on My tasks. Code and what
// needs no change stay as written, and a second step changes nothing.
func TestStepTabsText(t *testing.T) {
	t.Parallel()
	main, dev, alice := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("alice")
	hush, bob := taskmodel.SpaceOwner("hush"), taskmodel.UserOwner("bob")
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
		{"[[tasks: tag=x  assignee=me ]]", main, true, "[[tasks: tag=x  assignee=me view=Doing ]]"},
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
		// view=today of a list of another place than the text's, not the
		// main space's: the list's own view says where it opens
		{"[[tasks: list=dev/notes view=today]]", main, true, "[[tasks: list=dev/notes]]"},
		{"[[tasks: list=dev/notes view=today]]", alice, true, "[[tasks: list=dev/notes]]"},
		// All tasks and a main-space list in the text of a place whose
		// readers all see the main space: their tabs are the main space's
		{"[[tasks: list=main/shop view=today tag=x]]", dev, true, "[[tasks: list=main/shop view=Errands tag=x]]"},
		{"[[tasks: list=main/shop view=today]]", alice, true, "[[tasks: list=main/shop view=Errands]]"},
		{"[[tasks: list=main/plain view=today]]", alice, true, "[[tasks: list=main/plain view=today]]"},
		{"[[tasks: view=today]]", dev, true, "[[tasks: view=Doing]]"},
		{"[[tasks: labels=Open,Later]]", dev, true, "[[tasks: view=Later]]"},
		{"[[tasks:]]", alice, true, "[[tasks: view=Doing]]"},
		{"[[tasks:]]", dev, false, "[[tasks:]]"},
		// ... and elsewhere (a narrowed main space leaves hush's members
		// and bob out): no main-space tab is named, view=today goes; a
		// place's own list's still is, another's not
		{"[[tasks: list=main/shop view=today tag=x]]", hush, true, "[[tasks: list=main/shop tag=x]]"},
		{"[[tasks: list=main/shop view=today]]", bob, true, "[[tasks: list=main/shop]]"},
		{"[[tasks: view=today]]", hush, true, "[[tasks: ]]"},
		{"[[tasks: list=all view=today]]", bob, true, "[[tasks: list=all]]"},
		{"[[tasks: labels=Open,Later]]", hush, true, "[[tasks: ]]"},
		{"[[tasks: labels=Open,Later]]", bob, false, "[[tasks: ]]"},
		{"[[tasks:]]", hush, true, "[[tasks:]]"},
		{"[[tasks: tag=x]]", bob, true, "[[tasks: tag=x]]"},
		{"[[tasks: list=plans view=today]]", hush, true, "[[tasks: list=plans view=Next]]"},
		{"[[tasks: list=hush/plans view=today]]", bob, true, "[[tasks: list=hush/plans]]"},
		{"[[tasks: list=hush/plans view=today]]", dev, true, "[[tasks: list=hush/plans]]"},
		{"[[tasks: list=dev/notes view=today]]", hush, true, "[[tasks: list=dev/notes]]"},
		// a tab named as a view (Closed) is never written as view=
		{"[[tasks: list=shut view=today]]", main, true, "[[tasks: list=shut view=today]]"},
		{"[[tasks: labels=Open,Closed]]", main, false, "[[tasks: ]]"},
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
		// words changed in place, the line breaks kept
		{"[[tasks: mine=1\n  limit=2\n  tag=x]]", main, true, "[[tasks: list=mine\n  tag=x]]"},
		{"[[tasks: limit=2\r\n tag=x\r\n]]", main, false, "[[tasks: tag=x\r\n]]"},
		{"[[tasks: tag=x\nassignee=me]]", main, true, "[[tasks: tag=x\nassignee=me view=Doing]]"},
		// every embed a page renders (as web's renderMd: past the front
		// matter and code, each TasksRE match): one whose words hold a [[
		// or a blank line, an escaped one, one in an indented block or an
		// HTML comment; not the front matter's
		{"Type [[tasks: mine=1 see\n\nthe [[Help]] page", main, true, "Type [[tasks: list=mine see\n\nthe [[Help]] page"},
		{"[[tasks: mine=1\n\nlimit=2]]", main, true, "[[tasks: list=mine]]"},
		{"[[tasks: mine=1\n \r\nlimit=2 tag=x]]", main, true, "[[tasks: list=mine tag=x]]"},
		{"\\[[tasks: mine=1]]", main, true, "\\[[tasks: list=mine]]"},
		{"Text\n\n    [[tasks: mine=1]]\n\n- a\n\n      [[tasks: mine=1]]\n", main, true, "Text\n\n    [[tasks: list=mine]]\n\n- a\n\n      [[tasks: list=mine]]\n"},
		{"<!-- [[tasks: mine=1]] -->", main, true, "<!-- [[tasks: list=mine]] -->"},
		{"---\nnote: \"[[tasks: mine=1]]\"\n---\n[[tasks: mine=1]]\n", main, true, "---\nnote: \"[[tasks: mine=1]]\"\n---\n[[tasks: list=mine]]\n"},
	}
	for _, c := range cases {
		src := tabStepTextSources(c.full)
		got := StepTabsText(c.in, tabStepTextHome(c.home), src, "page")
		if got != c.want {
			t.Errorf("full=%v %q:\n got %q\nwant %q", c.full, c.in, got, c.want)
		}
		if again := StepTabsText(got, tabStepTextHome(c.home), src, "page"); again != got {
			t.Errorf("full=%v %q: a second step changed %q to %q", c.full, c.in, got, again)
		}
	}
}

// A text whose lists are the main space's but not all of whose readers
// see it (the wiki's guide under a narrowed main space) names none of
// the main space's tabs: view=today goes, a bare embed gets no view=.
func TestStepTabsTextOnTheGuide(t *testing.T) {
	t.Parallel()
	guide := TabStepHome{Lists: taskmodel.SharedOwner()}
	for in, want := range map[string]string{
		"[[tasks: view=today]] [[tasks:]]":                             "[[tasks: ]] [[tasks:]]",
		"[[tasks: list=shop view=today]] [[tasks: labels=Open,Later]]": "[[tasks: list=shop]] [[tasks: ]]",
	} {
		if got := StepTabsText(in, guide, tabStepTextSources(true), "page"); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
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

// The registry step names no first filter tab whose name a view reads as
// a view's (Closed: the closed tasks) as where a list or My tasks opens:
// the view stays as it was.
func TestTabStepNamesNoTabAsAView(t *testing.T) {
	t.Parallel()
	shared := `{"lists": [{"name": "shut", "labels": "Open,Closed", "view": "today"}]}`
	tabStepHas(t, tabStepTaken(t, shared, taskmodel.SharedOwner(), TabStepScope{Full: true}), `{"name": "shut", "view": "today", "tabs": [`)
	private := tabStepTaken(t, `{"lists": [{"name": "todo", "labels": "Open,closed"}]}`, taskmodel.UserOwner("alice"), TabStepScope{Full: true})
	tabStepHas(t, private, `{"name": "todo", "tabs": [`)
	mine := `{"lists": [], "mine": {"view": "today"}, "mine_tabs": [{"name": "Open", "open": "1"}, {"name": "Closed", "filter": "by:today"}]}`
	tabStepHas(t, tabStepTaken(t, mine, taskmodel.UserOwner("alice"), TabStepScope{Full: true}), `"mine": {"view": "today"}`)
}

// A list read as the zero Owner's (no one's), in text whose plain list
// names are no one's either, is never taken for the text's own: its tab
// isn't named, and view=today goes.
func TestStepTabsTextNamesNoTabOfNoOwner(t *testing.T) {
	t.Parallel()
	src := TabStepSources{List: func(string, taskmodel.Owner) ([]TaskTab, taskmodel.Owner, bool) {
		return []TaskTab{{Name: "Open", Open: true}, {Name: "Secret", Filter: "by:today"}}, taskmodel.Owner{}, true
	}}
	if got := StepTabsText("[[tasks: list=x view=today]]", TabStepHome{SeesMain: true}, src, ""); got != "[[tasks: list=x]]" {
		t.Errorf("got %q", got)
	}
}
