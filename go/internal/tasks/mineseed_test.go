package tasks

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// mineSeedWiki: a wiki in git of alice and bob (editors), vera (a viewer)
// and dora (disabled), and the commits it lands from here on, as the hook
// Committed hears them.
func mineSeedWiki(t *testing.T) (*Tasks, *[]store.Commit) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("vera", "role = viewer\n")+
		entriesUser("dora", "disabled = yes\n"))
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	var heard []store.Commit
	cn.Committed = func(c store.Commit) { heard = append(heard, c) }
	return cn, &heard
}

// mineSeedText: name's registry as the store holds it ("" none).
func mineSeedText(t *testing.T, cn *Tasks, name string) string {
	t.Helper()
	text, _ := storeRead(cn, storeRel(cn, cn.TaskFiles.ListsPath(taskmodel.UserOwner(name))))
	return text
}

// mineSeedGiven: name's registry holds the seed: Open and Today, a line
// each, and My tasks opening on Today.
func mineSeedGiven(t *testing.T, cn *Tasks, name string) bool {
	t.Helper()
	reg := cn.TaskFiles.ReadLists(taskmodel.UserOwner(name))
	tabs, ok := tasksyntax.DecodeTabs(reg.Raw(tasksyntax.MineTabs.Key()))
	return ok && slices.Equal(tabs, mineSeedTabs) && reg.Mine["view"] == "Today" &&
		strings.Contains(mineSeedText(t, cn, name), "\"mine_tabs\": [\n    {\"name\": \"Open\", \"open\": \"1\"},\n    {\"name\": \"Today\", \"filter\": \"by:today\"}\n  ]")
}

// A new user's My tasks is given Open and Today, opening on Today, in a
// quiet commit by Zonewiki of their registry alone, one per user; a
// viewer and a disabled user get none; a second seed writes nothing.
func TestMineSeedGivesANewUserOpenAndToday(t *testing.T) {
	t.Parallel()
	cn, heard := mineSeedWiki(t)
	before := len(x3Subjects(t, cn))
	cn.SeedMineTabs()
	for _, name := range []string{"alice", "bob"} {
		if !mineSeedGiven(t, cn, name) {
			t.Errorf("%s wasn't given the seed:\n%s", name, mineSeedText(t, cn, name))
		}
	}
	for _, name := range []string{"vera", "dora"} {
		if text := mineSeedText(t, cn, name); text != "" {
			t.Errorf("%s was given a registry:\n%s", name, text)
		}
	}
	subjects := x3Subjects(t, cn)
	if got := subjects[:len(subjects)-before]; !slices.Equal(got, []string{"Zonewiki Give My tasks its tabs", "Zonewiki Give My tasks its tabs"}) {
		t.Errorf("the commits: %q", got)
	}
	if len(*heard) != 2 {
		t.Fatalf("heard %d commits", len(*heard))
	}
	for _, c := range *heard {
		if c.Tells || c.User != "" || len(c.Changed) != 1 || !strings.HasSuffix(c.Changed[0], "/_tasks/lists.json") {
			t.Errorf("a commit that tells, by another than Zonewiki, or of more: %+v", c)
		}
	}
	cn.SeedMineTabs()
	if len(x3Subjects(t, cn)) != len(subjects) {
		t.Error("a second seed committed again")
	}
}

// The key is the mark, not the file: a registry with pins and no
// mine_tabs gets the seed beside its pins; one whose set is Open alone
// (Today deleted) keeps it, as does one whose key is null; a registry
// that can't be read is left as it is.
func TestMineSeedLeavesAKeyAndAnUnreadableRegistry(t *testing.T) {
	t.Parallel()
	cn, _ := mineSeedWiki(t)
	if err := cn.changeRegistry(access.AsUser("alice"), taskmodel.UserOwner("alice"), "Pin", func(reg *taskfiles.Registry) error {
		reg.Pinned, reg.PinsSet = []string{"todo"}, true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := cn.changeRegistry(access.AsUser("bob"), taskmodel.UserOwner("bob"), "Delete Today", func(reg *taskfiles.Registry) error {
		reg.SetRaw(tasksyntax.MineTabs.Key(), tasksyntax.EncodeTabs(mineSeedTabs[:1], 4))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	bob := mineSeedText(t, cn, "bob")
	cn.SeedMineTabs()
	if !mineSeedGiven(t, cn, "alice") || !strings.Contains(mineSeedText(t, cn, "alice"), `"pinned": ["todo"]`) {
		t.Errorf("alice's registry with pins:\n%s", mineSeedText(t, cn, "alice"))
	}
	if got := mineSeedText(t, cn, "bob"); got != bob {
		t.Errorf("bob's Open alone changed:\n%s", got)
	}
	// Alice's written null, then a registry that can't be read.
	null := "{\n  \"mine_tabs\": null\n}\n"
	storeByHand(t, cn, storeRel(cn, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))), &null)
	broken := "{\"lists\": [\n"
	storeByHand(t, cn, storeRel(cn, cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob"))), &broken)
	cn.SeedMineTabs()
	if got := mineSeedText(t, cn, "alice"); got != null {
		t.Errorf("a null key was seeded:\n%s", got)
	}
	if got := mineSeedText(t, cn, "bob"); got != broken {
		t.Errorf("an unreadable registry was written:\n%s", got)
	}
}

// Zonewiki itself ("") and the visitor, who have no private folder, are
// never seeded: HasMyTasks gives My tasks to a user of the settings
// alone, which the seed asks and nothing else (a test of that rule, as
// the seed relies on it).
func TestMineSeedNeverSeedsZonewikiOrTheVisitor(t *testing.T) {
	t.Parallel()
	cn, heard := mineSeedWiki(t)
	s := cn.Settings()
	for _, name := range []string{"", store.Visitor} {
		if err := cn.seedMineTabsLocked(s, name); err != nil || cn.PrivateFolder(access.AsUser(name)) != "" {
			t.Errorf("%q: %v", name, err)
		}
	}
	if len(*heard) != 0 || storeHas(cn, cn.TaskFiles.ListsPath(taskmodel.UserOwner(store.Visitor))) {
		t.Errorf("something was written: %+v", *heard)
	}
}
