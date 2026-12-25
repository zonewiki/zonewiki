package tasksyntax

import (
	"slices"
	"strings"
	"testing"
)

// A tab's filter names tags as the browser reads it
// (TasksCore.parseFilter): whole parts of words that start with # or -#,
// cut at JavaScript's spaces and at pipes, never at commas.
func TestRenameTagInFilter(t *testing.T) {
	for in, want := range map[string]string{
		"#work":                "#new",
		"-#Work @me":           "-#new @me",
		"by:+2  #a|work\t#b":   "by:+2  #a|new\t#b",
		"#a|#work -#work|b":    "#a|#new -#new|b",
		"#|work":               "#|new",
		"#work #work":          "#new #new",
		"#work/x #workshop":    "",
		"#work,home":           "",
		`"#work" x#work`:       "",
		"--#work work":         "",
		"##work -##work":       "",
		"#-work":               "",
		"list:work @work":      "",
		`#a\|work`:             "",
		"a\u00a0#work":         "a\u00a0#new",
		"a\ufeff#work\ufeffb":  "a\ufeff#new\ufeffb",
		"a\u0085#work":         "",
		"#work\u0085":          "",
		"#work\u2003x\u3000#A": "#new\u2003x\u3000#A",
	} {
		if want == "" {
			want = in
		}
		if got := RenameTagInFilter(in, "work", "new"); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
	if got := RenameTagInFilter(`#a\|work|b #a|work`, "a|work", "x|y"); got != `#x\|y|b #a|work` {
		t.Errorf("a tag with a pipe: %q", got)
	}
	for name, takes := range map[string]bool{"new": true, "a\ufeffb": false, "a\u00a0b": false, "a\u0085b": true} {
		if FilterTakesTag(name) != takes {
			t.Errorf("a filter takes %q: %v", name, !takes)
		}
	}
}

// tagSettingsText: a registry with every setting that names a tag, and
// beside them what no reader takes.
const tagSettingsText = `{
  "lists": [
    {"name": "todo", "new": "work,home", "tabs": [ {"name":"Open","open":"1"},{"filter" : "#work", "x": [1,  2], "name": "W"},
      {"name": "", "filter": "#work"}, 7, {"name": "Num", "filter": 5}, {"name": "Tick", "filter": "#work ` + "`" + `"}]},
    {"name": "bare", "new": "two words"}
  ],
  "all": {"new": "work"},
  "all_tabs": [{"name": "All", "filter": "#w\u006frk"}],
  "inbox_tabs": {"name": "no list"},
  "list_tabs": {"todo":   [{"name": "Mine", "filter": "-#work", "filter": "#work"}], "todo": 3,
 "gone": [{"name": "Gone", "filter": "#work"}]},
  "mine_tabs": [{"name": "Both", "filter": "#home #work"}]
}
`

// Each setting a reader takes is handed on under its place, and only the
// value answered anew changes: every other byte of the tabs stays.
func TestEditTagSettingsInPlace(t *testing.T) {
	reg := tabsStoreRegistry(t, tagSettingsText)
	var seen []string
	same := EditTagSettings(reg, "t", func(s TagSetting, text string) string {
		seen = append(seen, s.Key+"|"+s.List+"|"+s.Tab+"|"+text)
		return text
	})
	want := []string{"new|||work", "new|todo||work,home", "tabs|todo|Open|", "tabs|todo|W|#work", "mine_tabs||Both|#home #work", "all_tabs||All|#work",
		"list_tabs|todo|Mine|#work", "list_tabs|gone|Gone|#work"}
	want = slices.DeleteFunc(want, func(s string) bool { return s == "tabs|todo|Open|" }) // it has no filter
	if same || !slices.Equal(seen, want) {
		t.Errorf("changed %v, handed on:\n%s", same, strings.Join(seen, "\n"))
	}
	before := tabsStoreRegistry(t, tagSettingsText).Encode()
	if got := reg.Encode(); got != before {
		t.Errorf("left as it was, it is:\n%s", got)
	}
	changed := EditTagSettings(reg, "t", func(s TagSetting, text string) string {
		if s.List == "gone" {
			return text
		}
		return strings.ReplaceAll(text, "work", "<new>")
	})
	wanted := strings.NewReplacer(
		`"new": "work,home"`, `"new": "<new>,home"`,
		`{"filter" : "#work", "x"`, `{"filter" : "#<new>", "x"`,
		`{"new": "work"}`, `{"new": "<new>"}`,
		`"#w\u006frk"`, `"#<new>"`,
		`"-#work", "filter": "#work"`, `"-#work", "filter": "#<new>"`,
		`"#home #work"`, `"#home #<new>"`).Replace(before)
	if got := reg.Encode(); !changed || got != wanted {
		t.Errorf("changed %v:\n%s\nnot\n%s", changed, got, wanted)
	}
}

// A list_tabs that is no object is left as it is.
func TestEditTagSettingsLeavesWhatItCantRead(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"list_tabs": [{"name": "A", "filter": "#work"}], "mine_tabs": null}`)
	before := reg.Encode()
	if EditTagSettings(reg, "t", func(TagSetting, string) string { return "x" }) || reg.Encode() != before {
		t.Errorf("changed to:\n%s", reg.Encode())
	}
}

// Check holds a setting to what a save of it would take.
func TestTagSettingCheck(t *testing.T) {
	tab, tags := TagSetting{Key: "tabs", Tab: "W"}, TagSetting{Key: NewTasksKey}
	for text, ok := range map[string]bool{"#a": true, "#a`b": false, "#" + strings.Repeat("a", 300): false} {
		if (tab.Check(text) == nil) != ok || (tags.Check(text) == nil) != ok {
			t.Errorf("%q: a tab %v, tags %v", text, tab.Check(text), tags.Check(text))
		}
	}
	if tab.Check("#a #b") != nil || tags.Check("a b") == nil {
		t.Error("two words: a filter takes them, tags don't")
	}
}
