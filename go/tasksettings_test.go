package main

import (
	"errors"
	"reflect"
	"testing"
)

func TestSetEmbedArgs(t *testing.T) {
	cases := []struct {
		args string
		set  map[string]string
		want string
	}{
		{"", map[string]string{"view": "open"}, "view=open"},
		{"tag=work view=focus", map[string]string{"view": "plan"}, "tag=work view=plan"},
		{"tag=work view=focus limit=5", map[string]string{"view": ""}, "tag=work limit=5"},
		// New ones go last, in the keys' order; what it doesn't know stays.
		{"keep=1 odd", map[string]string{"limit": "3", "tag": "a|b"}, "keep=1 odd tag=a|b limit=3"},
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
	text := "# Shop\n\n`[[tasks: tag=code]]`\n\n[[tasks:]]\n\ntext [[Tasks: list=shop  keep=1 ]] more\n\n[[TASKS:]]\n\n[[tasks: tag=a]]\n"
	cases := []struct {
		n    int
		was  string
		set  map[string]string
		want string
	}{
		{0, "", map[string]string{"view": "open"}, "[[tasks: view=open]]"},
		{1, "list=shop  keep=1 ", map[string]string{"limit": "4"}, "[[Tasks: list=shop keep=1 limit=4]]"},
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
	got, err := CheckEmbedSettings(map[string]string{"view": " Open ", "group": "NONE", "tag": "a|b", "assignee": "me"}, EmbedSettingKeys)
	want := map[string]string{"view": "open", "group": "none", "tag": "a|b", "assignee": "me"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("CheckEmbedSettings = %v, %v, want %v", got, err, want)
	}
	// An embed says which tasks and how: what they are is set where they are.
	for _, bad := range []map[string]string{
		{"view": "week"}, {"view": "focus"}, {"view": "plan"}, {"plan": "off"}, {"group": "week"}, {"pin": "1"},
		{"tag": "a b"}, {"tag": "a]]"}, {"keep": "1"}, {"list": "shop"},
		{"limit": "7"}, {"labels": "To_buy,Cart"}, {"new": "a"},
	} {
		if _, err := CheckEmbedSettings(bad, EmbedSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed", bad)
		}
	}
	got, err = CheckEmbedSettings(map[string]string{"view": "open", "limit": "7", "new": "#a,b", "labels": "To_buy,Cart"}, AllSettingKeys)
	want = map[string]string{"view": "open", "limit": "7", "new": "a,b", "labels": "To_buy,Cart"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("CheckEmbedSettings for All tasks = %v, %v, want %v", got, err, want)
	}
	for _, bad := range []map[string]string{{"limit": "0"}, {"limit": "100"}, {"limit": "x"}, {"labels": "a`b"}} {
		if _, err := CheckEmbedSettings(bad, AllSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed for All tasks", bad)
		}
	}
	// All tasks has no filter, list or pin.
	for _, k := range []string{"tag", "list", "pin"} {
		if _, err := CheckEmbedSettings(map[string]string{k: "1"}, AllSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%s) passed for All tasks", k)
		}
	}
}

// Where a task app's settings dialog writes is asked of what it writes:
// the page's embed of who may write the page, All tasks' of who may write
// the shared tasks, a list's own settings of who may manage the list; with
// none of them, there is no dialog.
func TestWhereAnEmbedsSettingsGo(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob")
	mustList(t, wk, "alice", "gifts", true)
	alice, bob := AsUser("alice"), AsUser("bob")
	embed := func(raw string, index int) TasksParams {
		p := ParseTasksParams(raw)
		p.Src = &EmbedSrc{index, raw}
		return p
	}
	onPage := embed("view=open", 0)
	if at := web(wk).embedSettingsFor(alice, onPage, "notes", ListInfo{}, false); at == nil || !at.Embed || at.Page != "notes" || at.Index != 0 || at.Raw != "view=open" || at.List != "" {
		t.Errorf("an embed on a page she may write: %+v", at)
	}
	if at := web(wk).embedSettingsFor(alice, onPage, "private/bob/notes", ListInfo{}, false); at != nil {
		t.Errorf("an embed on a page she may not write: %+v", at)
	}
	all := embed("view=open", -1)
	if at := web(wk).embedSettingsFor(bob, all, "", ListInfo{}, false); at == nil || at.Embed || at.Mine || at.Raw != "view=open" || at.Index != -1 {
		t.Errorf("All tasks: %+v", at)
	}
	if at := web(wk).embedSettingsFor(Asker{Name: "bob", ReadOnly: true}, all, "", ListInfo{}, false); at != nil {
		t.Errorf("All tasks for a connection that only reads: %+v", at)
	}
	gifts, ok := ResolveList("gifts", wk.TaskLists(alice))
	if !ok {
		t.Fatal("no list gifts")
	}
	at := web(wk).embedSettingsFor(alice, embed("list=gifts", 0), "private/bob/notes", gifts, true)
	if at == nil || at.Embed || at.Index != -1 || at.List != gifts.Ref || !at.Home {
		t.Errorf("her own list, on a page she may not write: %+v", at)
	}
	if at := web(wk).embedSettingsFor(bob, embed("list=gifts", 0), "private/alice/notes", gifts, true); at != nil {
		t.Errorf("her list for bob: %+v", at)
	}
}
