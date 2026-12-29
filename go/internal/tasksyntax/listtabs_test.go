package tasksyntax

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"
)

// listTabsRename: a rename of the list todo to plan, as a pin's ref.
func listTabsRename(ref string) string {
	if ref == "todo" {
		return "plan"
	}
	return ref
}

// A set as a list's entry and list_tabs keep it: a tab a line, two
// further in than a top-level key's, the "]" under the key.
func TestEncodeTabsIndent(t *testing.T) {
	tabs := []TaskTab{{Name: "Open", Open: true}, {Name: "Today", Filter: "by:today"}}
	want := "[\n      {\"name\": \"Open\", \"open\": \"1\"},\n      {\"name\": \"Today\", \"filter\": \"by:today\"}\n    ]"
	if got := string(EncodeTabs(tabs, 6)); got != want {
		t.Errorf("encoded\n%s", got)
	}
}

// A list's shared set is its entry's "tabs", kept raw by ListInfoOf and
// read when drawn: as saved, mended as everyone's of All tasks (Open
// first), and the default, Open alone, when there is none or nothing is
// left of it (a labels or limit of before format 3 makes nothing).
func TestListTabsOf(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"lists": [
		{"name": "todo", "labels": "Backlog,Now", "limit": "4", "tabs": [{"name": "Open", "open": "1"}, {"name": "Work", "filter": "#work"}]},
		{"name": "bare", "labels": "Backlog,Now"},
		{"name": "nopen", "tabs": [{"name": "Work", "filter": "#work"}, {"name": "Bad", "sort": "random"}]},
		{"name": "junk", "labels": "Backlog", "tabs": "x"}]}`)
	of := func(name string) []TaskTab { return ListTabsOf(ListInfoOf(reg.Find(name), name)) }
	if got := of("todo"); !slices.Equal(got, []TaskTab{{Name: "Open", Open: true}, {Name: "Work", Filter: "#work"}}) {
		t.Errorf("saved: %+v", got)
	}
	if got := of("bare"); !slices.Equal(got, DefaultTabs()) {
		t.Errorf("none: %+v", got)
	}
	if got := of("nopen"); !slices.Equal(got, []TaskTab{{Name: "Open", Open: true}, {Name: "Work", Filter: "#work"}}) {
		t.Errorf("mended: %+v", got)
	}
	if got := of("junk"); !slices.Equal(got, DefaultTabs()) {
		t.Errorf("no list: %+v", got)
	}
	if l := ListInfoOf(reg.Find("bare"), "bare"); l.Tabs != nil {
		t.Errorf("bare's tabs: %s", l.Tabs)
	}
}

// One's own tabs of a list: set a key at a time and read back by the
// exact ref, without Open; another spelling of the ref is neither shown
// nor touched; none takes the key out, and list_tabs when it was the
// last. The registry's text holds them a tab a line, under their key.
func TestOwnListTabsRoundTrip(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"list_tabs": {"main/todo": [{"name": "Hand"}]}}`)
	mine := []TaskTab{{Name: "Mine", Filter: "@me"}, {Name: "Soon", Filter: "by:+2", Sort: "due"}}
	if err := SetOwnListTabs(reg, "todo", mine); err != nil {
		t.Fatal(err)
	}
	back := tabsStoreRegistry(t, reg.Encode())
	if got := OwnListTabs(back, "todo", "t"); !slices.Equal(got, mine) {
		t.Errorf("read back %+v", got)
	}
	if got := OwnListTabs(back, "shop", "t"); got == nil || len(got) != 0 {
		t.Errorf("no key: %+v", got)
	}
	want := "  \"list_tabs\": {\n    \"main/todo\": [{\"name\": \"Hand\"}],\n    \"todo\": [\n      {\"name\": \"Mine\", \"filter\": \"@me\"},\n" +
		"      {\"name\": \"Soon\", \"filter\": \"by:+2\", \"sort\": \"due\"}\n    ]\n  }\n}\n"
	if text := reg.Encode(); !strings.HasSuffix(text, want) {
		t.Errorf("the registry:\n%s", text)
	}
	if err := SetOwnListTabs(reg, "todo", nil); err != nil {
		t.Fatal(err)
	}
	if got := string(reg.Raw("list_tabs")); got != "{\n    \"main/todo\": [{\"name\": \"Hand\"}]\n  }" {
		t.Errorf("after none: %s", got)
	}
	if err := SetOwnListTabs(reg, "main/todo", nil); err != nil || reg.Raw("list_tabs") != nil {
		t.Errorf("the last gone: %v, %s", err, reg.Raw("list_tabs"))
	}
	withOpen := tabsStoreRegistry(t, `{"list_tabs": {"todo": [{"name": "Open", "open": "1"}, {"name": "A", "filter": "#a"}]}}`)
	if got := OwnListTabs(withOpen, "todo", "t"); !slices.Equal(got, []TaskTab{{Name: "A", Filter: "#a"}}) {
		t.Errorf("an Open read: %+v", got)
	}
}

// A list_tabs that is no object (written by hand) is refused by a save,
// as ErrCorrupt, and stays as it is; read, it holds no tabs.
func TestSetOwnListTabsRefusesWhatItCantRead(t *testing.T) {
	for _, raw := range []string{`"x"`, `[]`, `{"todo": [{"name": "A"}]} `} {
		reg := tabsStoreRegistry(t, `{"list_tabs": `+raw+`}`)
		was := string(reg.Raw("list_tabs"))
		err := SetOwnListTabs(reg, "todo", []TaskTab{{Name: "B", Filter: "#b"}})
		if raw[0] == '{' {
			if err != nil {
				t.Errorf("%s: %v", raw, err)
			}
			continue
		}
		if !errors.Is(err, taskfiles.ErrCorrupt) || string(reg.Raw("list_tabs")) != was {
			t.Errorf("%s: %v, now %s", raw, err, reg.Raw("list_tabs"))
		}
		if got := OwnListTabs(reg, "todo", "t"); len(got) != 0 {
			t.Errorf("%s read: %+v", raw, got)
		}
	}
}

// A rename follows list_tabs a key at a time: the renamed key's value and
// every sibling's, garbage too, stay byte for byte, keys in their order;
// a registry whose tabs alone follow says it changed.
func TestRenameRefsFollowsListTabsKeepingSiblings(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"list_tabs": {"shop": 7,  "todo":[ {"name":"A" ,"filter":"#a"}],
	  "dev/x": {"not": ["tabs"]}, "weird": "`+"\\u00e9"+` x"}}`)
	if RenameRefs(reg, listTabsRename, "t") == 0 {
		t.Fatal("the rename of a key alone is no change")
	}
	want := "{\n    \"shop\": 7,\n    \"plan\": [ {\"name\":\"A\" ,\"filter\":\"#a\"}],\n    \"dev/x\": {\"not\": [\"tabs\"]},\n    \"weird\": \"\\u00e9 x\"\n  }"
	if got := string(reg.Raw("list_tabs")); got != want {
		t.Errorf("list_tabs:\n%s", got)
	}
	if RenameRefs(reg, listTabsRename, "t") != 0 {
		t.Error("nothing more to rename is a change")
	}
}

// A list_tabs that is no object, [] among them, is left as it is by a
// rename and a delete, which say no change for it; pins still follow.
func TestRefsLeaveAListTabsThatIsNoObject(t *testing.T) {
	for _, raw := range []string{`[]`, `"x"`, `{"todo": [}`} {
		reg := &taskfiles.Registry{}
		reg.SetRaw("list_tabs", []byte(raw))
		if RenameRefs(reg, listTabsRename, "t") != 0 || DropRefs(reg, func(string) bool { return true }, "t") || string(reg.Raw("list_tabs")) != raw {
			t.Errorf("%s: now %s", raw, reg.Raw("list_tabs"))
		}
	}
	reg := tabsStoreRegistry(t, `{"pinned": ["todo"], "list_tabs": []}`)
	if RenameRefs(reg, listTabsRename, "t") == 0 || !slices.Equal(reg.Pinned, []string{"plan"}) || string(reg.Raw("list_tabs")) != "[]" {
		t.Errorf("pins %v, list_tabs %s", reg.Pinned, reg.Raw("list_tabs"))
	}
}

// The lists whose unassigned tasks are in My tasks (mine_unassigned) follow
// a rename and a delete as the pins do; where they alone follow, that is a
// change.
func TestRefsOfMineUnassignedFollow(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"pinned": ["shop"], "mine_unassigned": ["shop", "todo", "gone/x"]}`)
	if n := RenameRefs(reg, listTabsRename, "t"); n != 1 || !slices.Equal(reg.MineUnassigned, []string{"shop", "plan", "gone/x"}) {
		t.Errorf("%d renamed: %q", n, reg.MineUnassigned)
	}
	drop := func(r string) bool { return r == "plan" }
	if !DropRefs(reg, drop, "t") || !slices.Equal(reg.MineUnassigned, []string{"shop", "gone/x"}) || !slices.Equal(reg.Pinned, []string{"shop"}) {
		t.Errorf("after the delete: %q, pins %q", reg.MineUnassigned, reg.Pinned)
	}
	if DropRefs(reg, drop, "t") {
		t.Error("nothing dropped is a change")
	}
}

// A key renamed onto a stale one (a list gone) takes its place; of two
// renamed onto one name the first, the other keeps its key.
func TestRenameRefsListTabsCollision(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"list_tabs": {"plan": [{"name": "Stale"}], "todo": [{"name": "Live"}]}}`)
	RenameRefs(reg, listTabsRename, "t")
	if got := string(reg.Raw("list_tabs")); got != "{\n    \"plan\": [{\"name\": \"Live\"}]\n  }" {
		t.Errorf("stale:\n%s", got)
	}
	reg = tabsStoreRegistry(t, `{"list_tabs": {"todo": [{"name": "A"}], "main/todo": [{"name": "B"}]}}`)
	RenameRefs(reg, func(ref string) string {
		if ref == "todo" || ref == "main/todo" {
			return "dev/todo"
		}
		return ref
	}, "t")
	if got := string(reg.Raw("list_tabs")); got != "{\n    \"dev/todo\": [{\"name\": \"A\"}],\n    \"main/todo\": [{\"name\": \"B\"}]\n  }" {
		t.Errorf("two onto one:\n%s", got)
	}
}

// A delete drops the list's keys of list_tabs, siblings as they were; its
// bool counts them where no pin went; a registry without list_tabs gets
// none.
func TestDropRefsDropsListTabs(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"pinned": ["shop"], "list_tabs": {"todo": [{"name": "A"}], "shop": "junk"}}`)
	if !DropRefs(reg, func(r string) bool { return r == "todo" }, "t") {
		t.Fatal("a key dropped is no change")
	}
	if got := string(reg.Raw("list_tabs")); got != "{\n    \"shop\": \"junk\"\n  }" || !slices.Equal(reg.Pinned, []string{"shop"}) {
		t.Errorf("list_tabs %s, pins %v", got, reg.Pinned)
	}
	if DropRefs(reg, func(r string) bool { return r == "todo" }, "t") {
		t.Error("nothing dropped is a change")
	}
	if !DropRefs(reg, func(r string) bool { return r == "shop" }, "t") || reg.Raw("list_tabs") != nil {
		t.Errorf("the last key: %s", reg.Raw("list_tabs"))
	}
	none := tabsStoreRegistry(t, `{"pinned": ["todo"]}`)
	if !DropRefs(none, func(r string) bool { return r == "todo" }, "t") || none.Raw("list_tabs") != nil {
		t.Errorf("no list_tabs: %s", none.Raw("list_tabs"))
	}
}

// A key whose rename was refused (another took its new name) is no stale
// key: one renamed onto its old name leaves it as it is. The two renamed
// are counted, not the refused one.
func TestRenameRefsKeepsAKeyWhoseRenameWasRefused(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"list_tabs": {"a": [{"name": "A"}], "b": [{"name": "B"}], "c": [{"name": "C"}]}}`)
	renamed := RenameRefs(reg, func(ref string) string { return map[string]string{"a": "x", "b": "x", "c": "b"}[ref] }, "t")
	want := "{\n    \"x\": [{\"name\": \"A\"}],\n    \"b\": [{\"name\": \"B\"}],\n    \"b\": [{\"name\": \"C\"}]\n  }"
	if got := string(reg.Raw("list_tabs")); got != want || renamed != 2 {
		t.Errorf("%d renamed, list_tabs:\n%s", renamed, got)
	}
}

// Two hand-written keys of one name: a save sets the first, which is the
// one read; clearing takes out both, so neither shows again.
func TestSetOwnListTabsClearsEveryKeyOfItsName(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"list_tabs": {"todo": [{"name": "A"}], "x": [], "todo": [{"name": "B"}]}}`)
	if err := SetOwnListTabs(reg, "todo", []TaskTab{{Name: "C"}}); err != nil || !slices.Equal(OwnListTabs(reg, "todo", "t"), []TaskTab{{Name: "C"}}) {
		t.Errorf("set: %v, %s", err, reg.Raw("list_tabs"))
	}
	if err := SetOwnListTabs(reg, "todo", nil); err != nil || len(OwnListTabs(reg, "todo", "t")) != 0 || string(reg.Raw("list_tabs")) != "{\n    \"x\": []\n  }" {
		t.Errorf("cleared: %v, %s", err, reg.Raw("list_tabs"))
	}
}

// A list_tabs of null holds nothing: read as none, a rename and a delete
// leave it, and a save writes an object in its place.
func TestListTabsNullIsNone(t *testing.T) {
	reg := tabsStoreRegistry(t, `{"list_tabs": null}`)
	if RenameRefs(reg, listTabsRename, "t") != 0 || DropRefs(reg, func(string) bool { return true }, "t") || len(OwnListTabs(reg, "todo", "t")) != 0 {
		t.Errorf("read: %s", reg.Raw("list_tabs"))
	}
	if err := SetOwnListTabs(reg, "todo", []TaskTab{{Name: "A"}}); err != nil || !slices.Equal(OwnListTabs(reg, "todo", "t"), []TaskTab{{Name: "A"}}) {
		t.Errorf("saved: %v, %s", err, reg.Raw("list_tabs"))
	}
	if err := SetOwnListTabs(tabsStoreRegistry(t, `{"list_tabs": null}`), "todo", nil); err != nil {
		t.Errorf("cleared: %v", err)
	}
}
