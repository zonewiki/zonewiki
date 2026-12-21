package reformat

// The format's rewrite of tasks' texts, registries and lists' addresses
// (design-6c section 3, 6c2b).

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// A task's text is read from its owner's space's top: under the old
// layout the wiki's top, under the new one its space's (renamed as the
// run says), so each link opens the page or file it opened; an upload of
// its own space by its address (there is no page). An orphan owner's
// task, or one of no space, is as it is.
func TestReformatTaskNotesFromOwnerSpace(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools"})
	cases := []struct {
		owner      taskmodel.Owner
		text, want string
	}{
		{taskmodel.SpaceOwner("dev"), "[[idea]]", "[[/main/idea]]"},
		{taskmodel.SpaceOwner("dev"), "[[spaces/dev/idea]] [i](/page/spaces/dev/idea)", "[[idea]] [i](/page/tools/idea)"},
		{taskmodel.SpaceOwner("dev"), "![d](/spaces/dev/_assets/d.png)", "![d](/uploads/tools/d.png)"},
		{taskmodel.SharedOwner(), "[[idea]] ![m](/_assets/m.png)", "[[idea]] ![m](/uploads/main/m.png)"},
		{taskmodel.UserOwner("alice"), "[[spaces/~/alice/todo]]", "[[todo]]"},
		{taskmodel.PrivateSpaceOwner("alice", "journal"), "[[spaces/~/alice/journal/day]] [[spaces/~/alice/todo]]", "[[day]] [[/~/alice/home/todo]]"},
		{taskmodel.UserOwner("carol"), "[[idea]] ![m](/_assets/m.png)", "[[idea]] ![m](/_assets/m.png)"},
		{taskmodel.Owner{}, "[[idea]]", "[[idea]]"},
	}
	for _, c := range cases {
		if got, _ := TaskText(pl, c.owner, c.text); got != c.want {
			t.Errorf("TaskText(%v, %q) = %q, want %q", c.owner, c.text, got, c.want)
		}
	}
}

// A registry's pins and the keys of its list_tabs that name a list of a
// renamed space are renamed (a made space's always, a private space's in
// its user's own registry only, where private/ is theirs); plain names,
// main/ and the rest stay.
func TestReformatListTabsAndPinsRewritten(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools", "~alice/journal": "diary"})
	reg := func() *taskfiles.Registry {
		return &taskfiles.Registry{Pinned: []string{"dev/todo", "todo", "private/journal/x", "main/y", "private/z"},
			Extra: map[string]json.RawMessage{"list_tabs": json.RawMessage(`{"dev/todo": {"tabs": 1}, "todo": {"tabs": 2}}`)}}
	}
	alices := reg()
	if renamed, _ := Registry(pl, taskmodel.UserOwner("alice"), alices, "test"); renamed != 3 {
		t.Fatalf("alice's registry: %d renamed, want two pins and a key", renamed)
	}
	if want := []string{"tools/todo", "todo", "private/diary/x", "main/y", "private/z"}; !slices.Equal(alices.Pinned, want) {
		t.Errorf("alice's pins %q, want %q", alices.Pinned, want)
	}
	var tabs map[string]json.RawMessage
	if err := json.Unmarshal(alices.Raw("list_tabs"), &tabs); err != nil || tabs["tools/todo"] == nil || tabs["todo"] == nil || tabs["dev/todo"] != nil {
		t.Errorf("alice's list_tabs %s (%v)", alices.Raw("list_tabs"), err)
	}
	shared := reg()
	Registry(pl, taskmodel.SharedOwner(), shared, "test") //nolint:errcheck // the pins are checked
	if want := []string{"tools/todo", "todo", "private/journal/x", "main/y", "private/z"}; !slices.Equal(shared.Pinned, want) {
		t.Errorf("the shared pins %q, want %q", shared.Pinned, want)
	}
	none := reg()
	if renamed, _ := Registry(reformatUploadsPlan(t, "", nil), taskmodel.UserOwner("alice"), none, "test"); renamed != 0 || !slices.Equal(none.Pinned, reg().Pinned) {
		t.Errorf("no renames: %q", none.Pinned)
	}
}

// A list's address in a page's or a task's text, in an embed or a
// /tasks?list= link, follows a renamed space as a registry's do; code and
// what names no renamed space stay as written.
func TestReformatListAddressesRewritten(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools", "~alice/journal": "diary"})
	cases := []struct{ src, text, want string }{
		{"idea.md", "[[tasks: list=dev/todo]]", "[[tasks: list=tools/todo]]"},
		{"idea.md", "[t](/tasks?list=dev/todo)", "[t](/tasks?list=tools/todo)"},
		{"idea.md", "`[[tasks: list=dev/todo]]` [[tasks: list=main/todo]] [[tasks: list=private/journal/x]]",
			"`[[tasks: list=dev/todo]]` [[tasks: list=main/todo]] [[tasks: list=private/journal/x]]"},
		{"spaces/~/alice/todo.md", "[[tasks: list=private/journal/x]]", "[[tasks: list=private/diary/x]]"},
		{"spaces/~/alice/journal/day.md", "[[tasks: list=private/journal/x]] [[tasks: list=todo]]", "[[tasks: list=private/diary/x]] [[tasks: list=todo]]"},
	}
	for _, c := range cases {
		if got, _ := Text(pl, c.src, c.text); got != c.want {
			t.Errorf("Text(%s, %q) = %q, want %q", c.src, c.text, got, c.want)
		}
	}
	if got, _ := TaskText(pl, taskmodel.UserOwner("alice"), "[[tasks: list=private/journal/x]]"); got != "[[tasks: list=private/diary/x]]" {
		t.Errorf("alice's task: %q", got)
	}
}

// Embeds keep what they show: no page changes space in the format, so a
// list's view by its plain name shows its space's list as before, an
// address of a space not renamed names it alike, and [[task:…]] a task's
// id; none is changed.
func TestReformatEmbedsFollowMoves(t *testing.T) {
	pl := reformatUploadsPlan(t, "", nil)
	text := "[[tasks: list=todo]]\n[[tasks: list=dev/todo view=board]]\n[[task:abc123]]\n[[tasks: list=main/todo]]\n"
	for _, src := range []string{"idea.md", "spaces/dev/idea.md", "spaces/~/alice/journal/day.md"} {
		if got, rep := Text(pl, src, text); got != text || rep.Rewritten != 0 || len(rep.Left) != 0 {
			t.Errorf("%s: %q %+v", src, got, rep)
		}
	}
	if got, _ := TaskText(pl, taskmodel.SpaceOwner("dev"), "[[task:abc123]] [[tasks: list=todo]]"); got != "[[task:abc123]] [[tasks: list=todo]]" {
		t.Errorf("a task's: %q", got)
	}
}

// A private/<space>/ address where private/ is each reader's own (a
// shared page, the shared registry), of a space some user's private
// space of that name is that the run renames, is kept and reported: it
// can't be written for each reader. In its user's own text it is renamed,
// and one of a space not renamed is neither.
func TestReformatPrivateListOfReaderKeptReported(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"~alice/journal": "diary"})
	text := "[[tasks: list=private/journal/x]] [[tasks: list=private/other/y]]"
	if got, rep := Text(pl, "idea.md", text); got != text || !slices.Equal(rep.Left, []string{"private/journal/x"}) {
		t.Errorf("a shared page: %q %+v", got, rep)
	}
	if _, rep := Text(pl, "spaces/~/alice/todo.md", text); len(rep.Left) != 0 {
		t.Errorf("alice's own page: %+v", rep)
	}
	shared := &taskfiles.Registry{Pinned: []string{"private/journal/x", "private/other/y"}}
	if renamed, left := Registry(pl, taskmodel.SharedOwner(), shared, "test"); renamed != 0 || !slices.Equal(left, []string{"private/journal/x"}) ||
		!slices.Equal(shared.Pinned, []string{"private/journal/x", "private/other/y"}) {
		t.Errorf("the shared registry: %d %q %q", renamed, left, shared.Pinned)
	}
	if _, left := Registry(pl, taskmodel.UserOwner("alice"), &taskfiles.Registry{Pinned: []string{"private/journal/x"}}, "test"); len(left) != 0 {
		t.Errorf("alice's registry: %q", left)
	}
}

// A task file's titles, notes and comments are rewritten from its owner's
// space's top (TaskText), the owner read from the folder it is in (the
// top's _tasks/ the shared owner's, a user's own and her private space's
// theirs); a registry's pins and own tabs' keys through Registry, each
// renamed counted, its kept addresses reported. A file where nothing
// changes, one that can't be read as a task list or a registry, and any
// other file are as they were, byte for byte.
func TestReformatTasksFileRewritten(t *testing.T) {
	pl := reformatUploadsPlan(t, "", map[string]string{"dev": "tools", "~alice/journal": "diary"})
	raw := `[{"id":"t1","title":"[[spaces/dev/idea]]","description":"![d](/spaces/dev/_assets/d.png)","comments":[{"id":"c","text":"[[spaces/dev/idea]]"}]}]`
	out, rep, err := TasksFile(pl, "spaces/dev/_tasks/tasks.json", []byte(raw))
	tasks, _ := taskmodel.Parse(out)
	if err != nil || len(tasks) != 1 || tasks[0].Title != "[[idea]]" || tasks[0].Description != "![d](/uploads/tools/d.png)" ||
		len(tasks[0].Comments) != 1 || tasks[0].Comments[0].Text != "[[idea]]" || rep.Rewritten != 3 {
		t.Errorf("dev's task file: %s %+v %v", out, rep, err)
	}
	if out, _, _ := TasksFile(pl, "_tasks/lists/x/closed.json", []byte(`[{"id":"t2","description":"[[spaces/dev/idea]]"}]`)); !strings.Contains(string(out), `"[[/tools/idea]]"`) {
		t.Errorf("a shared list's closed tasks: %s", out)
	}
	out, rep, err = TasksFile(pl, "_tasks/lists.json", []byte(`{"lists": [], "pinned": ["dev/todo", "private/journal/x"], "list_tabs": {"dev/plan": {"tabs": 1}}}`))
	reg, _ := taskfiles.ParseRegistry(out)
	if err != nil || reg == nil || !slices.Equal(reg.Pinned, []string{"tools/todo", "private/journal/x"}) || !strings.Contains(string(reg.Raw("list_tabs")), `"tools/plan"`) ||
		!slices.Equal(rep.Left, []string{"private/journal/x"}) || rep.Rewritten != 2 {
		t.Errorf("the shared registry: %s %+v %v", out, rep, err)
	}
	for rel, want := range map[string][2]string{ // a user's own and her private space's: their owner from the folder, private/ hers
		"spaces/~/alice/_tasks/tasks.json":         {"[[tasks: list=private/journal/x]] [[spaces/dev/idea]]", "[[tasks: list=private/diary/x]] [[/tools/idea]]"},
		"spaces/~/alice/journal/_tasks/tasks.json": {"![j](/spaces/~alice/journal/_assets/j.png)", "![j](/uploads/~alice/diary/j.png)"},
	} {
		out, rep, err := TasksFile(pl, rel, []byte(`[{"id":"t5","title":"`+want[0]+`"}]`))
		if tasks, _ := taskmodel.Parse(out); err != nil || len(tasks) != 1 || tasks[0].Title != want[1] || rep.Rewritten == 0 {
			t.Errorf("%s: %s %+v %v, want title %q", rel, out, rep, err, want[1])
		}
	}
	for rel, raw := range map[string]string{
		"spaces/dev/_tasks/tasks.json":      `[ {"id": "t3", "title": "plain"} ]`,
		"spaces/dev/_tasks/closed.json":     `not json`,
		"spaces/dev/_tasks/lists.json":      `[1]`,
		"_tasks/lists.json":                 `{"pinned": ["todo"]}`,
		"spaces/dev/idea.md":                `[[spaces/dev/idea]]`,
		"spaces/dev/_tasks/files/t1/a.json": `[{"id":"t4","title":"[[spaces/dev/idea]]"}]`,
	} {
		if out, rep, err := TasksFile(pl, rel, []byte(raw)); string(out) != raw || rep.Rewritten != 0 || len(rep.Left) != 0 || err != nil {
			t.Errorf("%s: %s %+v %v", rel, out, rep, err)
		}
	}
	if !IsTasksFile("spaces/dev/_tasks/tasks.json") || !IsTasksFile("_tasks/lists.json") || IsTasksFile("spaces/dev/_tasks/files/t1/a.json") || IsTasksFile("spaces/dev/idea.md") {
		t.Error("IsTasksFile: a task file or registry not told from the rest")
	}
}
