package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/taskmodel"
)

// putTestFile writes text to rel in wk's data, for a test.
func putTestFile(t *testing.T, wk *Wiki, rel, text string) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const oneTaskJSON = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

// What a space's task folder holds is said by a strict read: a list folder
// the registry doesn't name is a list (by its folder's name), a task in no
// list is counted, and a registry that can't be read is an error, never
// "nothing".
func TestOwnerHoldsReadsTheFilesStrictly(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	if held, err := wk.ownerHolds(garden); err != nil || held.any() {
		t.Fatalf("an empty space holds %+v, %v", held, err)
	}
	putTestFile(t, wk, "spaces/garden/_tasks/lists/x/tasks.json", oneTaskJSON)
	held, err := wk.ownerHolds(garden)
	if err != nil || !slices.Equal(held.lists, []string{"x"}) || held.tasks != 1 {
		t.Errorf("a list folder with no entry: %+v, %v", held, err)
	}
	putTestFile(t, wk, "spaces/garden/_tasks/lists.json", "{not json")
	if _, err := wk.ownerHolds(garden); err == nil {
		t.Error("an unreadable registry read as an answer")
	}
}

// End of a space whose registry can't be read is refused, the file named,
// and removes nothing (it used to read as "no lists" and delete the folder
// with every list in it); a list folder no registry names, or a task in no
// list, refuses it as well.
func TestAnEndIsRefusedOnTaskFilesItCantRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, want string
		files      map[string]string
	}{
		{"unreadable registry", "spaces/garden/_tasks/lists.json", map[string]string{
			"spaces/garden/_tasks/lists.json":         "{not json",
			"spaces/garden/_tasks/lists/x/tasks.json": oneTaskJSON,
		}},
		{"stray list folder", "#x", map[string]string{"spaces/garden/_tasks/lists/x/tasks.json": oneTaskJSON}},
		{"task in no list", "1 task", map[string]string{"spaces/garden/_tasks/tasks.json": oneTaskJSON}},
	} {
		wk := opsWiki(t)
		for rel, text := range c.files {
			putTestFile(t, wk, rel, text)
		}
		if _, err := endIt(t, wk, AsUser("alice"), "garden", SpacePagesDelete, "", ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		for rel := range c.files {
			if !Exists(filepath.Join(wk.Cfg.Data, rel)) {
				t.Errorf("%s: %s removed", c.name, rel)
			}
		}
		if sp, _ := wk.Space("garden"); sp.Ended || !Exists(filepath.Join(wk.Cfg.Data, "spaces/garden/beds.md")) {
			t.Errorf("%s: ended, or its page gone", c.name)
		}
	}
}

// A list's move to a place that isn't one of the mover's (not in Owners)
// is refused before anything is written: its registry still names it and
// nothing is committed (it used to be taken out of its registry, then
// refused at the other's, so it was in none).
func TestAListMovesOnlyBetweenPlacesTheMoverWrites(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	alice, garden := AsUser("alice"), taskmodel.SpaceOwner("garden")
	if _, err := wk.CreateListOp(alice, "chores", false, false, "garden", ""); err != nil {
		t.Fatal(err)
	}
	head := headSHA(t, wk)
	wk.TaskFiles.Lock()
	err := wk.moveListTo(alice, ListInfo{Name: "chores", Owner: garden}, taskmodel.SpaceOwner("nowhere"), "Move", nil, nil)
	wk.TaskFiles.Unlock()
	if ref, ok := RefusalOf(err); !ok || ref.Kind != RefusedConflict {
		t.Errorf("moved: %v", err)
	}
	if reg, err := wk.TaskFiles.ReadListsStrict(garden); err != nil || reg.Find("chores") == nil {
		t.Errorf("the list left its registry: %v", err)
	}
	if headSHA(t, wk) != head {
		t.Error("committed")
	}
}
