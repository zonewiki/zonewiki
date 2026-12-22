package taskfiles

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

const registryText = `{
  "lists": [
    {"name": "shop", "view": "focus", "group": "day", "keep": "1", "labels": "Catalogue,Shopping", "limit": "8"},
    {"name": "task"}
  ],
  "pinned": ["task", "shop"],
  "mine": {"view": "focus", "limit": "5"},
  "inbox": {"view": "open", "group": "none"},
  "all": {"view": "open"}
}
`

// A registry is written as it was read: the lists a line each, their
// settings in one order; a list's labels and limit of before format 3 are
// no settings, kept as keys Zonewiki doesn't know.
func TestRegistryRoundTrips(t *testing.T) {
	r, ok := ParseRegistry([]byte(registryText))
	if !ok {
		t.Fatal("not read")
	}
	if got := r.Encode(); got != registryText {
		t.Errorf("written as\n%s\nwant\n%s", got, registryText)
	}
	shop := r.Find("shop")
	if shop == nil || shop.Settings["limit"] != "" || string(shop.Extra["limit"]) != `"8"` || shop.Settings["view"] != "focus" || r.Find("nope") != nil {
		t.Errorf("shop = %+v", shop)
	}
	if !reflect.DeepEqual(r.Pinned, []string{"task", "shop"}) || r.All["view"] != "open" || r.Mine["view"] != "focus" || r.Mine["limit"] != "5" || r.Inbox["group"] != "none" {
		t.Errorf("pins %v, all %v, mine %v, inbox %v", r.Pinned, r.All, r.Mine, r.Inbox)
	}
}

// A view's tabs are top-level keys a writer that doesn't know them (an
// older Zonewiki, a pin) writes back as they were, one tab per line; SetRaw
// changes and takes out one, the others stay.
func TestRegistryKeepsTabs(t *testing.T) {
	const text = `{
  "lists": [],
  "mine": {"view": "open"},
  "all_tabs": [
    {"name": "Mine", "filter": "#me"}
  ],
  "mine_tabs": [
    {"name": "Open", "open": "1"},
    {"name": "Soon", "filter": "by:+2", "limit": "8"}
  ]
}
`
	r, ok := ParseRegistry([]byte(text))
	if !ok {
		t.Fatal("not read")
	}
	r.Pinned, r.PinsSet = []string{"x"}, true
	want := strings.Replace(text, `"lists": [],`, `"lists": [],`+"\n  \"pinned\": [\"x\"],", 1)
	if got := r.Encode(); got != want {
		t.Errorf("written as\n%s\nwant\n%s", got, want)
	}
	if got := string(r.Raw("all_tabs")); got != "[\n    {\"name\": \"Mine\", \"filter\": \"#me\"}\n  ]" || r.Raw("nope") != nil {
		t.Errorf("all_tabs %q", got)
	}
	r.SetRaw("all_tabs", nil)
	r.SetRaw("mine_tabs", []byte(`[{"name": "Open", "open": "1"}]`))
	if got := r.Encode(); strings.Contains(got, "all_tabs") || !strings.Contains(got, `"mine_tabs": [{"name": "Open", "open": "1"}]`) {
		t.Errorf("changed:\n%s", got)
	}
	var none Registry
	none.SetRaw("mine_tabs", []byte(`[]`))
	if string(none.Raw("mine_tabs")) != "[]" {
		t.Errorf("set on an empty registry: %v", none.Extra)
	}
}

// A list's shared set of tabs ("tabs" in its entry, a tab a line) and a
// user's own tabs of lists (list_tabs) are kept as they are: written back
// byte for byte by a writer that doesn't change them (a pin, an older
// Zonewiki), a hand-written value no set of tabs among them; an entry
// without tabs, as an older one was, stays on its line.
func TestRegistryKeepsListTabs(t *testing.T) {
	const text = `{
  "lists": [
    {"name": "old", "view": "today", "owners": ["anna"]},
    {"name": "task", "limit": "8", "owners": ["anna"], "tabs": [
      {"name": "Open", "open": "1"},
      {"name": "Today", "filter": "by:today"}
    ], "zz": 1}
  ],
  "pinned": ["task"],
  "list_tabs": {
    "task": [
      {"name": "Mine", "filter": "@me"}
    ],
    "gone/x": "hand  written"
  }
}
`
	r, ok := ParseRegistry([]byte(text))
	if !ok {
		t.Fatal("not read")
	}
	if got := r.Encode(); got != text {
		t.Errorf("written as\n%s\nwant\n%s", got, text)
	}
	if l := r.Find("task"); l == nil || string(l.Extra["tabs"]) != "[\n      {\"name\": \"Open\", \"open\": \"1\"},\n      {\"name\": \"Today\", \"filter\": \"by:today\"}\n    ]" {
		t.Errorf("task's tabs: %+v", l)
	}
	r.Pinned = nil
	if got := r.Encode(); !strings.Contains(got, `"gone/x": "hand  written"`) || !strings.Contains(got, `"pinned": []`) {
		t.Errorf("after a pin's change:\n%s", got)
	}
}

// A registry has no version: .zone-format says the format of the wiki's
// files. One written before 2026-11-20 says one, which is dropped, not
// kept as a key Zonewiki doesn't know. home, a list's being left out of My
// tasks, is a setting like the others.
func TestRegistryHasNoVersion(t *testing.T) {
	if got := (&Registry{}).Encode(); strings.Contains(got, "version") {
		t.Errorf("a new registry:\n%s", got)
	}
	r, _ := ParseRegistry([]byte(`{"version": 2, "lists": [{"home": "off", "name": "someday", "group": "day"}]}`))
	if l := r.Find("someday"); l == nil || l.Settings["home"] != "off" || len(l.Extra) != 0 || len(r.Extra) != 0 {
		t.Fatalf("someday = %+v, extra %v", l, r.Extra)
	}
	if got := r.Encode(); got != "{\n  \"lists\": [\n    {\"name\": \"someday\", \"group\": \"day\", \"home\": \"off\"}\n  ]\n}\n" {
		t.Errorf("written as\n%s", got)
	}
}

// A file edited by hand still reads: values of another kind as text, a
// list without a name left out, a name twice once, unknown keys kept. Of
// what Zones before 2026-11 wrote, "default" (the list new tasks went to)
// is a key Zonewiki doesn't know, and "mine": true no settings of My tasks.
func TestRegistryReadLeniently(t *testing.T) {
	r, ok := ParseRegistry([]byte(`{"lists": [
		{"name": " Shop ", "group": 8, "keep": true, "colour": "red", "view": ["x"]},
		{"limit": "3"}, "junk", {"name": "shop", "view": "open"}, {"name": "b"}],
		"pinned": ["Shop", "shop", 7], "default": "b", "mine": true, "all": "no", "theme": {"dark": true}}`))
	if !ok {
		t.Fatal("not read")
	}
	if !reflect.DeepEqual(r.Pinned, []string{"shop", "7"}) || len(r.Mine) != 0 {
		t.Errorf("pins %v, mine %v", r.Pinned, r.Mine)
	}
	want := `{
  "lists": [
    {"name": "shop", "group": "8", "keep": "true", "colour": "red"},
    {"name": "b"}
  ],
  "pinned": ["shop", "7"],
  "default": "b",
  "theme": {"dark": true}
}
`
	if got := r.Encode(); got != want {
		t.Errorf("written as\n%s\nwant\n%s", got, want)
	}
	for _, bad := range []string{"", "[]", "nope", `"x"`} {
		if _, ok := ParseRegistry([]byte(bad)); ok {
			t.Errorf("%q read as a registry", bad)
		}
	}
	if r, _ := ParseRegistry([]byte(`{"lists": []}`)); r.PinsSet || len(r.Pinned) != 0 {
		t.Errorf("no pins read as set: %+v", r)
	}
}

// The shared lists are in _tasks/lists.json, a user's in their folder;
// each list says whose it is.
func TestListsPerOwner(t *testing.T) {
	f := newStore(t, "alice", "bob")
	if r := f.ReadLists(taskmodel.SharedOwner()); r.PinsSet || len(r.Lists) != 0 {
		t.Errorf("no file: %+v", r)
	}
	f.Lock()
	defer f.Unlock()
	shared := &Registry{Lists: []*List{{Name: "shop"}}}
	own := &Registry{Lists: []*List{{Name: "gifts", Settings: map[string]string{"view": "open"}}}}
	p1, err1 := f.WriteListsLocked(asker.User("alice"), taskmodel.SharedOwner(), shared)
	p2, err2 := f.WriteListsLocked(asker.User("alice"), taskmodel.UserOwner("alice"), own)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if !slices.Equal(p1, []string{filepath.Join(f.root, "main/_tasks", "lists.json")}) ||
		!slices.Equal(p2, []string{filepath.Join(f.root, "~", "alice", "home", "_tasks", "lists.json")}) {
		t.Errorf("written to %q and %q", p1, p2)
	}
	if l := f.ReadLists(taskmodel.UserOwner("alice")).Find("gifts"); l == nil || l.Owner != taskmodel.UserOwner("alice") || l.Settings["view"] != "open" {
		t.Errorf("alice's gifts: %+v", l)
	}
	if l := f.ReadLists(taskmodel.SharedOwner()).Find("shop"); l == nil || l.Owner != taskmodel.SharedOwner() {
		t.Errorf("the shared shop: %+v", l)
	}
	if f.ReadLists(taskmodel.UserOwner("bob")).Find("gifts") != nil {
		t.Error("bob has alice's list")
	}
	// Written again unchanged: no file to commit.
	if p, err := f.WriteListsLocked(asker.User("alice"), taskmodel.UserOwner("alice"), own); len(p) != 0 || err != nil {
		t.Errorf("an unchanged registry written: %q, %v", p, err)
	}
}

// Nobody writes another user's lists, and a viewer writes none.
func TestListsWriteRefused(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.viewer = "bob"
	f.Lock()
	defer f.Unlock()
	if _, err := f.WriteListsLocked(asker.User("alice"), taskmodel.UserOwner("bob"), &Registry{}); err == nil {
		t.Error("alice wrote bob's lists")
	}
	if _, err := f.WriteListsLocked(asker.User("bob"), taskmodel.SharedOwner(), &Registry{}); err == nil {
		t.Error("a viewer wrote the lists")
	}
	if f.holdsAt(t, f.relIn(f.ListsPath(taskmodel.UserOwner("bob")))) {
		t.Error("a refused write left a file")
	}
}

// An unreadable registry is no empty one for a write, which would then
// drop every list.
func TestListsCorruptRefusesWrite(t *testing.T) {
	f := newStore(t)
	f.put(t, "main/_tasks/lists.json", "{ half")
	if _, err := f.ReadListsStrict(taskmodel.SharedOwner()); !errors.Is(err, ErrCorrupt) {
		t.Errorf("read for a write: %v", err)
	} else if why := WhyCorrupt(err); err.Error() != ErrCorrupt.Error() || !errors.Is(why, ErrNoRegistry) {
		t.Errorf("read for a write: said %q, for the log %q", err, why)
	}
	if r := f.ReadLists(taskmodel.SharedOwner()); len(r.Lists) != 0 {
		t.Errorf("read: %+v", r)
	}
	if r, err := f.ReadListsStrict(taskmodel.UserOwner("nobody")); err != nil || len(r.Lists) != 0 {
		t.Errorf("no file, read for a write: %+v, %v", r, err)
	}
}

// A task's list is in its file after its tags, and a task without one
// has no such key, so a wiki without lists keeps its files as they were.
func TestTaskListInFile(t *testing.T) {
	f := newStore(t)
	with, without := task("a", taskmodel.SharedOwner(), ""), task("b", taskmodel.SharedOwner(), "")
	with.List = "shop"
	f.putTasks(t, f.OpenPath(taskmodel.SharedOwner()), []*Task{with, without})
	text := f.text(t, f.relIn(f.OpenPath(taskmodel.SharedOwner())))
	if strings.Count(text, `"list"`) != 1 || !strings.Contains(text, "\"tags\": [],\n    \"list\": \"shop\",\n") {
		t.Errorf("the file:\n%s", text)
	}
	back := f.ReadLenient(f.OpenPath(taskmodel.SharedOwner()))
	if back[0].List != "shop" || back[1].List != "" {
		t.Errorf("read back: %q, %q", back[0].List, back[1].List)
	}
	again, _ := taskmodel.Encode(back)
	if again != text {
		t.Error("written differently the second time")
	}
}

// The registries' read-after-write under Lock, which a pending registry
// (B6.3b3: kept in the write's session until its landing) must keep: each
// …Locked read after WriteListsOf in the same write sees the new
// registry (ReadListsStrict, ReadLists, RegistryStamp another word),
// before anything is landed.
func TestARegistryReadUnderLockAfterItsWriteSeesIt(t *testing.T) {
	f := newStore(t, "alice")
	before, err := f.RegistryStamp(taskmodel.SharedOwner())
	if err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if _, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "shop"}}}); err != nil {
		t.Fatal(err)
	}
	f.Release() // the view given back, as the write's landing gives it back before Land
	if r, err := f.ReadListsStrict(taskmodel.SharedOwner()); err != nil || r.Find("shop") == nil {
		t.Errorf("ReadListsStrict after the write: %+v, %v", r, err)
	}
	if f.ReadLists(taskmodel.SharedOwner()).Find("shop") == nil {
		t.Error("ReadLists after the write doesn't see it")
	}
	if now, err := f.RegistryStamp(taskmodel.SharedOwner()); err != nil || now == before {
		t.Errorf("RegistryStamp after the write: %q (before %q), %v", now, before, err)
	}
}

// A registry written under Lock is pending until it lands: the file on
// disk stays as it was while the write's reads see the new text, and a
// write that never lands it leaves the file as it was once it unlocks,
// its readers' caches told (Word).
func TestAPendingRegistryNeverLandedLeavesTheFileAsItWas(t *testing.T) {
	f := newStore(t, "alice")
	f.put(t, "main/_tasks/lists.json", `{"lists": [{"name": "shop"}]}`+"\n")
	before := f.Word(Everyone, []Place{{Owner: taskmodel.SharedOwner()}})
	f.Lock()
	if _, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}}}); err != nil {
		t.Fatal(err)
	}
	if got := f.text(t, "main/_tasks/lists.json"); got != `{"lists": [{"name": "shop"}]}`+"\n" {
		t.Errorf("the file while pending: %q", got)
	}
	if !f.RegistryPending(taskmodel.SharedOwner()) || f.ReadLists(taskmodel.SharedOwner()).Find("garden") == nil {
		t.Error("the pending registry isn't read")
	}
	f.Unlock()
	if f.RegistryPending(taskmodel.SharedOwner()) || f.ReadLists(taskmodel.SharedOwner()).Find("shop") == nil || f.ReadLists(taskmodel.SharedOwner()).Find("garden") != nil {
		t.Errorf("after the unlock: %+v", f.ReadLists(taskmodel.SharedOwner()).Lists)
	}
	if f.Word(Everyone, []Place{{Owner: taskmodel.SharedOwner()}}) == before {
		t.Error("the readers' word is the same after the drop: a cache keeps what was pending")
	}
	if len(f.commits) != 0 {
		t.Errorf("committed: %v", f.commits)
	}
}

// A pending registry lands as a write expecting the file as it was when
// it was first written: a hand edit since refuses it (ErrChanged), the
// edit kept; one with nothing changed since lands its text, alone, with
// the file's other paths as they are.
func TestAPendingRegistryLandsExpectingTheFileAsItWas(t *testing.T) {
	f := newStore(t, "alice")
	f.put(t, "main/_tasks/lists.json", `{"lists": [{"name": "shop"}]}`+"\n")
	f.Lock()
	paths, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.put(t, "main/_tasks/lists.json", `{"lists": [{"name": "by hand"}]}`+"\n")
	if err := f.CommitFilesLocked(asker.User("alice"), "Create list #garden", false, paths...); !errors.Is(err, storage.ErrChanged) {
		t.Errorf("landed over a hand edit: %v", err)
	}
	f.Unlock()
	if got := f.text(t, "main/_tasks/lists.json"); got != `{"lists": [{"name": "by hand"}]}`+"\n" {
		t.Errorf("the hand edit: %q", got)
	}
	f.Lock()
	paths, err = f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}}})
	if err == nil {
		err = f.CommitFilesLocked(asker.User("alice"), "Create list #garden", false, paths...)
	}
	f.Unlock()
	if err != nil || f.ReadLists(taskmodel.SharedOwner()).Find("garden") == nil || f.commits[len(f.commits)-1] != "alice|Create list #garden|main/_tasks/lists.json" {
		t.Errorf("landed: %v, %v", err, f.commits)
	}
}

// A start's #general (FileMendedLocked): the tasks of no list put in it
// as the landing that files them reads them, the registry that makes it
// pending till then and landed first in that one landing; nothing is on
// disk or committed before.
func TestAMendedFilingLandsItsRegistryAndTasksAsOne(t *testing.T) {
	f := newStore(t, "alice")
	f.put(t, "main/_tasks/tasks.json", `[{"id": "o1", "title": "loose"}, {"id": "s1", "title": "milk", "list": "shop"}]`+"\n")
	f.put(t, "main/_tasks/lists.json", `{"lists": [{"name": "shop"}]}`+"\n")
	f.Lock()
	paths, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "shop"}, {Name: "general"}}})
	if err != nil || !f.Pending(paths...) || f.Pending(filepath.Join(f.root, "main/_tasks", "tasks.json")) {
		t.Fatalf("pending: %v, %v", paths, err)
	}
	n := len(f.commits)
	err = f.FileMendedLocked(asker.Asker{}, "Put the shared tasks without a list in #general", []Owner{taskmodel.SharedOwner()}, func(t *Task) {
		if t.List == "" {
			t.List = "general"
		}
	}, paths...)
	f.Unlock()
	if err != nil || len(f.commits) != n+1 {
		t.Fatalf("the filing: %v, %v", err, f.commits[n:])
	}
	if c := f.commits[n]; !strings.HasPrefix(c, "|Put the shared tasks without a list in #general|main/_tasks/lists.json ") {
		t.Errorf("committed %q", c)
	}
	if got := f.ids(t, "main/_tasks/lists/general/tasks.json"); !reflect.DeepEqual(got, []string{"o1"}) || f.ReadLists(taskmodel.SharedOwner()).Find("general") == nil {
		t.Errorf("general holds %v, lists %+v", got, f.ReadLists(taskmodel.SharedOwner()).Lists)
	}
}
