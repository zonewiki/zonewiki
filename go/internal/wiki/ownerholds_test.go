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

// Whatever in the task folder can't be read, or isn't what Zonewiki
// writes there, is an error naming it (relative to the data folder), not
// "nothing": a registry that is a link leading nowhere or of the wrong
// shape, a link among the list folders, a folder or file it may not read.
func TestOwnerHoldsNamesWhatItCantRead(t *testing.T) {
	t.Parallel()
	const dir = "spaces/garden/_tasks"
	for _, c := range []struct {
		name, want string
		put        func(t *testing.T, root string)
	}{
		{"dangling registry", dir + "/lists.json", func(t *testing.T, root string) {
			mustDo(t, os.Symlink("/nowhere", filepath.Join(root, dir, "lists.json")))
		}},
		{"registry's shape", dir + "/lists.json", func(t *testing.T, root string) {
			mustDo(t, os.WriteFile(filepath.Join(root, dir, "lists.json"), []byte(`{"lists": 5}`), 0o644))
		}},
		{"linked list folder", dir + "/lists/x", func(t *testing.T, root string) {
			mustDo(t, os.MkdirAll(filepath.Join(root, dir, "lists"), 0o755))
			mustDo(t, os.Symlink(t.TempDir(), filepath.Join(root, dir, "lists/x")))
		}},
		{"lists folder", dir + "/lists/", func(t *testing.T, root string) {
			mustDo(t, os.MkdirAll(filepath.Join(root, dir, "lists/x"), 0o755))
			mustDo(t, os.Chmod(filepath.Join(root, dir, "lists"), 0))
		}},
		{"task folder", dir + "/", func(t *testing.T, root string) {
			mustDo(t, os.Chmod(filepath.Join(root, dir), 0))
		}},
	} {
		wk := opsWiki(t)
		mustDo(t, os.MkdirAll(filepath.Join(wk.Cfg.Data, dir), 0o755))
		c.put(t, wk.Cfg.Data)
		if _, err := os.ReadDir(filepath.Join(wk.Cfg.Data, c.want)); strings.HasSuffix(c.want, "/") && err == nil {
			continue // root reading past the mode: run with DAC_OVERRIDE and DAC_READ_SEARCH dropped
		}
		_, err := wk.ownerHolds(taskmodel.SpaceOwner("garden"))
		if err == nil || !strings.HasPrefix(err.Error(), c.want+" ") {
			t.Errorf("%s: %v", c.name, err)
		}
		os.Chmod(filepath.Join(wk.Cfg.Data, dir), 0o755)
		os.Chmod(filepath.Join(wk.Cfg.Data, dir, "lists"), 0o755)
	}
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// End of a space whose registry can't be read is refused, the file named,
// and removes nothing (it used to read as "no lists" and delete the folder
// with every list in it); a task in no list, which no list brings back,
// refuses it as well.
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

// A start files no task of an ended space, nor of one whose file can't be
// read (whether it is ended isn't known): a hand-written task file there,
// which a start writes again in Zonewiki's format in an open space, is
// left as it is until Restore.
func TestAStartFilesNothingOfAClosedSpace(t *testing.T) {
	t.Parallel()
	const rel = "spaces/garden/_tasks/lists/x/tasks.json"
	for _, c := range []struct {
		name, file string
		filed      bool
	}{
		{"open", "title = The garden\nmembers = alice:owns\n", true},
		{"ended", "title = The garden\nmembers = alice:owns\nended = yes\n", false},
		{"unreadable", "members = alice:owns\n[x\n", false},
	} {
		wk := opsWiki(t)
		putTestFile(t, wk, "spaces/garden/_tasks/lists.json", `{"lists":[{"name":"x"}]}`)
		putTestFile(t, wk, rel, oneTaskJSON)
		writeSpace(t, wk, "garden", c.file)
		wk.takeSpacesNow()
		_ = os.Remove(wk.TasksCheckedPath())
		wk.SetUpTasks()
		got, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, rel))
		if filed := string(got) != oneTaskJSON; filed != c.filed {
			t.Errorf("%s: filed %v: %s", c.name, filed, got)
		}
	}
}

// An end never follows a link: a space's folder, or its task folder, that
// is a link (made on the host; Zonewiki writes none) refuses it with
// nothing changed, as a folder that can't be read does (the delete used
// to empty the folder linked to, whose files are in no history); a linked
// folder among its pages is removed as a link, what it leads to kept.
func TestAnEndNeverFollowsALink(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, link, want string
	}{
		{"linked space folder", "spaces/garden", "spaces/garden/ can't be read"},
		{"linked task folder", "spaces/garden/_tasks", "spaces/garden/_tasks/ can't be read"},
		{"linked folder among its pages", "spaces/garden/sub", ""},
	} {
		wk := opsWiki(t)
		outside := t.TempDir()
		mustDo(t, os.WriteFile(filepath.Join(outside, "kept.md"), []byte("# Kept\n"), 0o644))
		at := filepath.Join(wk.Cfg.Data, c.link)
		if c.link == "spaces/garden" {
			mustDo(t, os.Rename(filepath.Join(at, "beds.md"), filepath.Join(outside, "beds.md")))
			mustDo(t, os.Remove(at))
		}
		mustDo(t, os.Symlink(outside, at))
		_, err := endIt(t, wk, AsUser("alice"), "garden", SpacePagesDelete, "", "")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v", c.name, err)
		}
		if !Exists(filepath.Join(outside, "kept.md")) {
			t.Errorf("%s: the file linked to is gone", c.name)
		}
		if sp, _ := wk.Space("garden"); c.want != "" && sp.Ended {
			t.Errorf("%s: ended", c.name)
		}
	}
}

// The removal itself refuses a place's folder that is a link, whoever
// calls it: nothing of the folder linked to is deleted.
func TestRemovePlaceFolderNeverReadsThroughALink(t *testing.T) {
	t.Parallel()
	wk := opsWiki(t)
	outside := t.TempDir()
	mustDo(t, os.WriteFile(filepath.Join(outside, "kept.md"), []byte("# Kept\n"), 0o644))
	mustDo(t, os.Symlink(outside, filepath.Join(wk.Cfg.Data, "spaces/linked")))
	if err := wk.removePlaceFolder(AsUser("alice"), "spaces/linked", "Remove"); err == nil {
		t.Error("a linked folder was removed")
	}
	if !Exists(filepath.Join(outside, "kept.md")) {
		t.Error("the file linked to is gone")
	}
}
