package tasks

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// listDelStoresDelete: ref deleted by alice into the list to, asked and
// answered yes.
func listDelStoresDelete(t *testing.T, ph shared.PagesHeld, tk *Tasks, ref, to string) {
	t.Helper()
	alice := access.AsUser("alice")
	_, asked := tk.DeleteListOp(ph, alice, ref, to, false, "", "")
	if _, err := tk.DeleteListOp(ph, alice, ref, to, false, askDigest(t, asked), ""); err != nil {
		t.Fatalf("the delete: %v", err)
	}
}

// listDelStoresSaid: the store own, the list's, says the delete in one
// of its last commits (a pin's unpin may follow); other's last commit
// lands the tasks in neutral words, naming neither the list, the delete
// nor any of hidden.
func listDelStoresSaid(t *testing.T, tk *Tasks, own, other, list string, hidden ...string) {
	t.Helper()
	if log := listMove4g2Git(t, tk, own, "log", "-3", "--format=%s"); !slices.Contains(strings.Split(log, "\n"), "Delete list #"+list) {
		t.Errorf("%s's commits say %q", own, log)
	}
	msg := listMove4g2Git(t, tk, other, "log", "-1", "--format=%B")
	if !strings.HasPrefix(msg, "Change tasks\n") {
		t.Errorf("%s's commit says %q, want Change tasks", other, msg)
	}
	for _, word := range append([]string{list, "Delete"}, hidden...) {
		if strings.Contains(msg, word) {
			t.Errorf("%s's commit names %q: %q", other, word, msg)
		}
	}
}

// A list of dev deleted into main's board on two roots: dev's commit
// says the delete; main's, which bob reads whole, lands the tasks in
// neutral words and names no list of dev's.
func TestListDeleteIntoAnotherStoreNamesTheListOnlyInItsOwn(t *testing.T) {
	tk := listMove4g2Tasks(t)
	ph := sharedtest.HoldPages(t, tk)
	if _, err := tk.CreateListOp(ph, access.AsUser("alice"), "devplans", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, ph, tk, "alice", "board", false)
	newTestTask(t, ph, tk, "alice", "Plan the year", false, "list", "dev/devplans")
	listDelStoresDelete(t, ph, tk, "dev/devplans", "board")
	listDelStoresSaid(t, tk, "dev", "main", "devplans")
}

// alice's private list deleted into main's board, her home its own
// store: her home's commit says the delete; main's names no private
// list.
func TestListDeletePrivateIntoMainNamesNoPrivateList(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	home := "~/alice/home"
	tk := testTasks(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", home + "/c": "# C\n"})
	tk.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", storage.StoreKey(home)})
	tk.Cfg.Caps.History = true
	if err := tk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	tk.HistoryKeys()
	ph := sharedtest.HoldPages(t, tk)
	mustList(t, ph, tk, "alice", "hideout", true)
	mustList(t, ph, tk, "alice", "board", false)
	newTestTask(t, ph, tk, "alice", "Private one", false, "list", "private/hideout")
	listDelStoresDelete(t, ph, tk, "private/hideout", "board")
	listDelStoresSaid(t, tk, home, "main", "hideout", "alice")
}

// A list's move whose old store can't be told (its registry's rel is no
// store's) says the move's words in the new store's part alone; every
// other part, the old store's among them, says "Change tasks", naming
// neither the list nor its new place.
func TestListMoveFromAStoreThatCantBeToldSaysTheMoveOnlyWhereItGoes(t *testing.T) {
	storeOf := func(rel string) (storage.StoreKey, string, bool) {
		key, inner, ok := place.StoreOf(place.SpaceStores, rel)
		return storage.StoreKey(key), inner, ok
	}
	say := listMoveSays(storeOf, "_tasks/lists.json", "dev/_tasks/lists.json", "board", "Move list #board to the space dev", " (via x)")
	for key, want := range map[storage.StoreKey]string{"dev": "Move list #board to the space dev (via x)", "main": "Change tasks (via x)", "ops": "Change tasks (via x)"} {
		if got := say(store.SequencePart{Key: key}); got != want {
			t.Errorf("%s's part says %q, want %q", key, got, want)
		}
	}
}
