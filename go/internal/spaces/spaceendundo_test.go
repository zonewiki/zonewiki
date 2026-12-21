package spaces

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// spaceEndUndoTaskFiles: the task files under the store key's folder,
// by rel, with their text: what an undo refused must leave as it was.
func spaceEndUndoTaskFiles(t *testing.T, d *twoRootsRefused, key string) map[string]string {
	t.Helper()
	files := map[string]string{}
	root := filepath.Join(d.wk.Cfg.Data, key)
	err := filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.Contains(filepath.ToSlash(p), "/_tasks/") {
			return err
		}
		b, err := os.ReadFile(p)
		files[filepath.ToSlash(p[len(root)+1:])] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// An undo of both parts of a space end that moved dev's pages into main
// (a sequence across two stores, Zone-Move: 4f3's refusal of a move's
// part, before 4h2's undo across stores plans anything) is refused,
// nothing written in either store, the pages not half put back; dev's
// task list, which closes with the space and stays in its folder (no
// task moves across stores with an end), untouched.
func TestSpaceEndUndoOfBothPartsRefused(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	alice := access.AsUser("alice")
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		list, err := d.wk.Content.Tasks.CreateListOp(ph, alice, "chores", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		data := jsonobj.Obj{}
		data.Set("title", "Sweep")
		data.Set("list", list)
		if _, err := d.wk.Content.Tasks.CreateTask(alice, data, "Create task"); err != nil {
			t.Fatal(err)
		}
	})
	before := spaceEndAcrossHeads(d)
	if err := spaceEndAcross(d); err != nil {
		t.Fatal(err)
	}
	var parts []storage.VersionAt
	for _, key := range []string{"main", "dev"} {
		sha := d.git(key, "log", "-1", "--format=%H", "--grep", "^Zone-Move: ", before[key]+"..HEAD")
		if sha == "" {
			t.Fatalf("no part of the end's move in %s", key)
		}
		parts = append(parts, storage.VersionAt{Store: storage.StoreKey(key), ID: storage.Version(sha)})
	}
	mainTasks, devTasks := spaceEndUndoTaskFiles(t, d, "main"), spaceEndUndoTaskFiles(t, d, "dev")
	if len(devTasks) == 0 {
		t.Fatal("dev keeps no task file")
	}
	heads := spaceEndAcrossHeads(d)
	var err error
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = d.wk.Content.UndoChangesOp(ph, alice, parts, "", nil)
	})
	if _, refused := refusal.RefusalOf(err); !refused || !strings.Contains(err.Error(), "moved") {
		t.Fatalf("undo of the end's two parts: %v; want refused as a move's part", err)
	}
	if after := spaceEndAcrossHeads(d); after["main"] != heads["main"] || after["dev"] != heads["dev"] {
		t.Errorf("a store committed after the refusal: %v, was %v", after, heads)
	}
	if got := d.text("main/old-dev/b"); !strings.Contains(got, "# B") || d.text("dev/b") != "" {
		t.Errorf("the pages moved back in part: main/old-dev/b %q, dev/b %q", got, d.text("dev/b"))
	}
	for key, want := range map[string]map[string]string{"main": mainTasks, "dev": devTasks} {
		if got := spaceEndUndoTaskFiles(t, d, key); !maps.Equal(got, want) {
			t.Errorf("%s's task files after the refusal: %v, want %v", key, got, want)
		}
	}
}
