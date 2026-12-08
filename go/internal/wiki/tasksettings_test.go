package wiki_test

import (
	"errors"
	"reflect"
	"testing"
	"zonewiki/internal/tasksyntax"
)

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
		{"keep=1 odd", map[string]string{"limit": "3", "tag": "a|b"}, "keep=1 odd tag=a|b limit=3"},
		// A param written twice is written once, where it first was.
		{"View=open list=shop view=plan", map[string]string{"view": "focus"}, "view=focus list=shop"},
	}
	for _, c := range cases {
		if got := tasksyntax.SetEmbedArgs(c.args, c.set); got != c.want {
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
		{1, "list=shop  keep=1 ", map[string]string{"limit": "4"}, "[[Tasks: list=shop keep=1 limit=4]]"},
		{1, "list=shop  keep=1 ", map[string]string{"keep": ""}, "[[Tasks: list=shop]]"},
		{2, "", map[string]string{"group": "none"}, "[[TASKS: group=none]]"},
		{3, "tag=a", map[string]string{"tag": ""}, "[[tasks:]]"},
	}
	for _, c := range cases {
		got, err := tasksyntax.SetEmbedParams(text, c.n, c.was, c.set)
		if err != nil {
			t.Errorf("SetEmbedParams(%d, %q): %v", c.n, c.was, err)
			continue
		}
		embeds := tasksyntax.TasksRE.FindAllString(got, -1)
		// The one in code is found here (the text isn't masked) and stays.
		if embeds[0] != "[[tasks: tag=code]]" || embeds[c.n+1] != c.want {
			t.Errorf("SetEmbedParams(%d, %v): embeds %q, want %q", c.n, c.set, embeds, c.want)
		}
		if len(got)-len(c.want) != len(text)-len(tasksyntax.TasksRE.FindAllString(text, -1)[c.n+1]) {
			t.Errorf("SetEmbedParams(%d, %v) changed more than the embed: %q", c.n, c.set, got)
		}
	}
	// The embed isn't as the dialog saw it, or isn't there.
	for _, c := range []struct {
		n   int
		was string
	}{{0, "view=open"}, {1, "list=shop keep=1"}, {4, ""}, {-1, ""}} {
		if _, err := tasksyntax.SetEmbedParams(text, c.n, c.was, map[string]string{"view": "open"}); !errors.Is(err, tasksyntax.ErrEmbedChanged) {
			t.Errorf("SetEmbedParams(%d, %q): %v, want ErrEmbedChanged", c.n, c.was, err)
		}
	}
}

func TestCheckEmbedSettings(t *testing.T) {
	t.Parallel()
	got, err := tasksyntax.CheckEmbedSettings(map[string]string{"view": " Open ", "group": "NONE", "tag": "a|b", "assignee": "me"}, tasksyntax.EmbedSettingKeys)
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
		if _, err := tasksyntax.CheckEmbedSettings(bad, tasksyntax.EmbedSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed", bad)
		}
	}
	got, err = tasksyntax.CheckEmbedSettings(map[string]string{"view": "open", "limit": "7", "new": "#a,b", "labels": "To_buy,Cart"}, tasksyntax.AllSettingKeys)
	want = map[string]string{"view": "open", "limit": "7", "new": "a,b", "labels": "To_buy,Cart"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("CheckEmbedSettings for All tasks = %v, %v, want %v", got, err, want)
	}
	for _, bad := range []map[string]string{{"limit": "0"}, {"limit": "100"}, {"limit": "x"}, {"labels": "a`b"}} {
		if _, err := tasksyntax.CheckEmbedSettings(bad, tasksyntax.AllSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%v) passed for All tasks", bad)
		}
	}
	// All tasks has no filter, list or pin.
	for _, k := range []string{"tag", "list", "pin"} {
		if _, err := tasksyntax.CheckEmbedSettings(map[string]string{k: "1"}, tasksyntax.AllSettingKeys); err == nil {
			t.Errorf("CheckEmbedSettings(%s) passed for All tasks", k)
		}
	}
}
