package tasksyntax

import (
	"maps"
	"testing"
	"zonewiki/internal/taskfiles"
)

// tagUndoTexts: a registry whose texts are the arguments: a list's tags of
// a new task, its tab's filter, a tab of My tasks'; rest stands after them.
func tagUndoTexts(tags, tab, mine, rest string) string {
	return `{"lists": [{"name": "l", "new": "` + tags + `", "owners": ["alice"], "tabs": [{"name": "T", "filter": "` + tab + `"}]}],
 "mine_tabs": [{"name":"M",  "filter":"` + mine + `"}]` + rest + `}`
}

// What a tag's rename did to a registry is the texts that differ, and only
// where they are all that does: whatever else a change did, by hand under
// a rename's name, it is no such change.
func TestTagSettingsBetween(t *testing.T) {
	parse := func(text string) *taskfiles.Registry {
		reg, ok := taskfiles.ParseRegistry([]byte(text))
		if !ok {
			t.Fatalf("no registry: %s", text)
		}
		return reg
	}
	before := tagUndoTexts("old,x", "#old", "-#old y", `, "pinned": ["l"], "unknown": {"a":  1}`)
	after := tagUndoTexts("new,x", "#new", "#z", `, "unknown": {"a":  1}, "pinned": ["l"]`)
	want := map[TagSetting]TagTextChange{
		{Key: "new", List: "l"}:                {To: "old,x", Left: "new,x"},
		{Key: "tabs", List: "l", Tab: "T"}:     {To: "#old", Left: "#new"},
		{Key: "mine_tabs", List: "", Tab: "M"}: {To: "-#old y", Left: "#z"},
	}
	if got, ok := TagSettingsBetween(parse(before), parse(after), "f"); !ok || !maps.Equal(got, want) {
		t.Errorf("%v, %v", got, ok)
	}
	twins := func(a, b string) string {
		return `{"lists": [], "mine_tabs": [{"name": "T", "filter": "` + a + `"}, {"name": "T", "filter": "` + b + `"}, {"name": "U", "filter": "` + a + `"}]}`
	}
	for name, c := range map[string][2]string{
		"nothing":          {before, before},
		"a pin":            {before, tagUndoTexts("new,x", "#new", "#z", `, "unknown": {"a":  1}`)},
		"an unknown key":   {before, tagUndoTexts("new,x", "#new", "#z", `, "pinned": ["l"], "unknown": {"a":  2}`)},
		"the order":        {before, tagUndoTexts("new,x", "#new", "#z", `, "pinned": ["l"], "unknown": {"a":  1}, "order": ["1"]`)},
		"an owner":         {`{"lists": [{"name": "l", "new": "old", "owners": ["alice"]}]}`, `{"lists": [{"name": "l", "new": "new", "owners": ["bob"]}]}`},
		"a list's place":   {`{"lists": [{"name": "l", "new": "old"}]}`, `{"lists": [{"name": "l", "new": "new", "home": "dev"}]}`},
		"a list made":      {`{"lists": [{"name": "l", "new": "old"}]}`, `{"lists": [{"name": "l", "new": "new"}, {"name": "m"}]}`},
		"a list gone":      {`{"lists": [{"name": "l", "new": "old"}, {"name": "m", "new": "old"}]}`, `{"lists": [{"name": "l", "new": "new"}]}`},
		"a list renamed":   {`{"lists": [{"name": "l", "new": "old"}]}`, `{"lists": [{"name": "m", "new": "old"}]}`},
		"a tab made":       {twins("#old", "#old"), `{"lists": [], "mine_tabs": [{"name": "T", "filter": "#old"}]}`},
		"twin tabs":        {twins("#old", "#old"), twins("#new", "#new")},
		"one of two twins": {twins("#old", "#a"), twins("#old", "#b")},
		"tags where none":  {`{"lists": [{"name": "l"}]}`, `{"lists": [{"name": "l", "new": "new"}]}`},
	} {
		if got, ok := TagSettingsBetween(parse(c[0]), parse(c[1]), "f"); ok {
			t.Errorf("%s: %v", name, got)
		}
	}
	// Twins the change left alone are no obstacle.
	if got, ok := TagSettingsBetween(parse(`{"lists": [{"name": "l", "new": "old"}], "all_tabs": [{"name": "T", "filter": "a"}, {"name": "T", "filter": "b"}]}`),
		parse(`{"lists": [{"name": "l", "new": "new"}], "all_tabs": [{"name": "T", "filter": "a"}, {"name": "T", "filter": "b"}]}`), "f"); !ok || len(got) != 1 {
		t.Errorf("twins left alone: %v, %v", got, ok)
	}
}
