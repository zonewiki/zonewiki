package tasks

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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
	cn, _ := configContent(t, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("vera", "role = viewer\n")+
		storetest.EntriesUser("dora", "disabled = yes\n"))
	storetest.GitOn(t, cn.Store)
	var heard []store.Commit
	cn.Committed = func(c store.Commit) { heard = append(heard, c) }
	return cn, &heard
}

// storeSubjectsOf: the first lines of the store key's versions (its
// history's, main's as any other), newest first, as "author
// subject": a user's registry is committed in their own store.
func storeSubjectsOf(t *testing.T, cn *Tasks, key storage.StoreKey) []string {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	err = h.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		out = append(out, c.Author+" "+subject)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// mineSeedText: name's registry as the store holds it ("" none).
func mineSeedText(t *testing.T, cn *Tasks, name string) string {
	t.Helper()
	text, _ := accesstest.Read(cn.Access, accesstest.Rel(cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner(name))))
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
	users := []storage.StoreKey{"~/alice/home", "~/bob/home"} // made by the seed's write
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
	subjects := map[storage.StoreKey]int{}
	for _, key := range users {
		got := storeSubjectsOf(t, cn, key)
		if len(got) == 0 || got[0] != "Zonewiki Give My tasks its tabs" || slices.Index(got[1:], got[0]) >= 0 {
			t.Errorf("the commits in %s: %q", key, got)
		}
		subjects[key] = len(got)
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
	for _, key := range users {
		if len(storeSubjectsOf(t, cn, key)) != subjects[key] {
			t.Errorf("a second seed committed again in %s", key)
		}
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
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))), &null)
	broken := "{\"lists\": [\n"
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob"))), &broken)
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
	if len(*heard) != 0 || accesstest.Has(cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner(store.Visitor))) {
		t.Errorf("something was written: %+v", *heard)
	}
}
