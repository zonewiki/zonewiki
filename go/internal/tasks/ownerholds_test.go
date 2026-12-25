package tasks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// A start files no task of an ended space, nor of one whose file can't be
// read (whether it is ended isn't known): a hand-written task file there,
// which a start writes again in Zonewiki's format in an open space, is
// left as it is until Restore.
func TestAStartFilesNothingOfAClosedSpaceOnEveryStore(t *testing.T) {
	onEachStore(t, startFilesNothingOfAClosedSpace)
}

func startFilesNothingOfAClosedSpace(t *testing.T) {
	rel := layouttest.TasksFile(layouttest.Space("garden"), "x")
	for _, c := range []struct {
		name, file string
		filed      bool
	}{
		{"open", "title = The garden\nmembers = alice:owns\n", true},
		{"ended", "title = The garden\nmembers = alice:owns\nended = yes\n", false},
		{"unreadable", "members = alice:owns\n[x\n", false},
	} {
		cn := listsContentOpsWiki(t)
		movesPutFile(t, cn, layouttest.ListsFile(layouttest.Space("garden")), []byte(`{"lists":[{"name":"x"}]}`))
		movesPutFile(t, cn, rel, []byte(ownerHoldsOneTask))
		accesstest.WriteSpace(t, cn.Access, "garden", c.file)
		cn.TakeSpacesNow()
		_ = os.Remove(cn.TasksCheckedPath())
		cn.SetUpTasks()
		got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, rel))
		if filed := got != ownerHoldsOneTask; filed != c.filed {
			t.Errorf("%s: filed %v: %s", c.name, filed, got)
		}
		if held := tasksHolding(t, cn, layouttest.Tasks(layouttest.Space("garden")), `"Water"`); len(held) != 1 {
			t.Errorf("%s: the space's task is in %q", c.name, held)
		}
	}
}

// A start of a wiki not named yet over a space's task folder (spaces/ of
// a wiki before users, no space's file): its tasks are filed or skipped,
// never lost.
func TestAStartBeforeNamingLosesNoSpaceTask(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.PutFile(t, cn.Access, layouttest.ListsFile(layouttest.Space("garden")), []byte(`{"lists":[{"name":"x"}]}`))
	accesstest.PutFile(t, cn.Access, layouttest.TasksFile(layouttest.Space("garden"), "x"), []byte(ownerHoldsOneTask))
	_ = os.Remove(cn.TasksCheckedPath())
	cn.SetUpTasks()
	if held := tasksHolding(t, cn, layouttest.Tasks(layouttest.Space("garden")), `"Water"`); len(held) != 1 {
		t.Errorf("the space's task is in %q", held)
	}
}

// tasksHolding: the files under dir (in cn's data) whose text holds what;
// in the wiki's store, where one keeps it whole. A walk or a read that
// fails fails the test rather than counting as none.
func tasksHolding(t *testing.T, cn *Tasks, dir, what string) []string {
	t.Helper()
	var held []string
	if storetest.KeptWhole() {
		var rels []string
		if err := cn.FileStore().Entries(context.Background(), storage.Under(dir), func(e storage.Entry) bool { rels = append(rels, e.Rel); return true }); err != nil {
			t.Fatal(err)
		}
		for _, rel := range rels {
			text, ok := accesstest.Read(cn.Access, rel)
			if !ok {
				t.Fatalf("%s can't be read", rel)
			}
			if strings.Contains(text, what) {
				held = append(held, rel)
			}
		}
		return held
	}
	err := filepath.WalkDir(filepath.Join(cn.Cfg.Data, dir), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), what) {
			held = append(held, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return held
}
