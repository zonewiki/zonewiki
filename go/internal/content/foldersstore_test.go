package content

// The folder and task-file checks answered by the store (B6.8c2): an
// import never goes into a folder holding pages, a task's files never
// over what is in their way, and a task's id whose files lie in another
// space is seen, on git as on SQLite, where no folder is on disk.

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// foldersOnStores: run on a content kept in git's store and, under the
// tag sqlitestore, in the SQLite store (store.OpenStore with
// writersSQLiteOpen, put back after),
// alice its user. Not parallel: OpenStore is the process's.
func foldersOnStores(t *testing.T, run func(t *testing.T, cn *Content)) {
	for _, name := range []string{"git", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			if name == "sqlite" {
				if writersSQLiteOpen == nil {
					t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
				}
				before := store.OpenStore
				store.OpenStore = &store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)}
				t.Cleanup(func() { store.OpenStore = before })
			}
			cn := testContent(t, map[string]string{"index": "# Home\n"})
			withUsers(t, cn, "alice")
			cn.PageStore() // opened before the first look
			run(t, cn)
		})
	}
}

// foldersByHand: text put at rel as a hand does it: the file written in
// the wiki's folder, or landed in the SQLite store's database through a
// handle of its own (wikitest.ByHand's way).
func foldersByHand(t *testing.T, cn *Content, rel, text string) {
	t.Helper()
	if store.OpenStore == nil {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		return
	}
	all := func(string) bool { return true }
	s, err := store.OpenStore.Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if _, err := s.Land(context.Background(), storage.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// foldersRefused: err is a refusal of the kind k.
func foldersRefused(err error, k refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == k
}

const foldersTaskID = "3f2b8c1e-6d4a-4b7e-9c2f-1a5e8d7b6c40"

// An import goes into a new folder only: one holding a page is there.
// The folder's name is judged without a file (PageNamed), so the check is
// reached on SQLite too, where no page has a file on disk.
func TestAnImportIntoAFolderHoldingAPageIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		alice := access.AsUser("alice")
		foldersByHand(t, cn, "vault/deep/a.md", "# A\n")
		if _, err := cn.checkImportFolder(alice, "vault"); !foldersRefused(err, refusal.RefusedExists) {
			t.Errorf("into a folder of pages: %v, want refused as there", err)
		}
		if _, err := cn.checkImportFolder(alice, "fresh"); err != nil {
			t.Errorf("into a new folder: %v", err)
		}
	})
}

// A task's files don't go where a file lies in the place of a folder they
// need; with nothing in the way they may.
func TestACarryOntoAFileWhereAFolderGoesIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		task := &access.Task{ID: foldersTaskID, Owner: taskmodel.SharedOwner}
		garden := taskmodel.SpaceOwner("garden")
		foldersByHand(t, cn, place.TaskFilesFolder(task.Owner, task.ID)+"/_assets/scan.png", "scan")
		if err := cn.MayCarryTaskFiles(task, garden, "beds"); err != nil {
			t.Fatalf("nothing in the way: %v", err)
		}
		foldersByHand(t, cn, place.TaskFilesFolder(garden, task.ID)+"/_assets", "in the way")
		if err := cn.MayCarryTaskFiles(task, garden, "beds"); !foldersRefused(err, refusal.RefusedConflict) {
			t.Errorf("a file where their folder goes: %v, want refused", err)
		}
	})
}

// A task's files don't go where a folder lies in the place of a file
// they carry (docs/spec/tasks.md: no file where a file goes).
func TestACarryOntoAFolderWhereAFileGoesIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		task := &access.Task{ID: foldersTaskID, Owner: taskmodel.SharedOwner}
		garden := taskmodel.SpaceOwner("garden")
		foldersByHand(t, cn, place.TaskFilesFolder(task.Owner, task.ID)+"/_assets/scan.png", "scan")
		foldersByHand(t, cn, place.TaskFilesFolder(garden, task.ID)+"/_assets/scan.png/inner", "in the way")
		if err := cn.MayCarryTaskFiles(task, garden, "beds"); !foldersRefused(err, refusal.RefusedConflict) {
			t.Errorf("a folder where their file goes: %v, want refused", err)
		}
	})
}

// An id whose files lie in another space's folder is taken there.
func TestATaskFolderInAnotherSpaceIsSeenOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		if cn.TaskFolderElsewhere(foldersTaskID, taskmodel.SharedOwner) {
			t.Fatal("no files anywhere, yet elsewhere")
		}
		foldersByHand(t, cn, place.TaskFilesFolder(taskmodel.SpaceOwner("garden"), foldersTaskID)+"/_assets/x.png", "x")
		if !cn.TaskFolderElsewhere(foldersTaskID, taskmodel.SharedOwner) {
			t.Error("its files in garden's folder aren't seen")
		}
		if cn.TaskFolderElsewhere(foldersTaskID, taskmodel.SpaceOwner("garden")) {
			t.Error("garden's own folder counts as elsewhere")
		}
	})
}

// A removed private space's task folder is found, so a page's move
// re-points the links in its closed lists too (everyTaskFile). Its ids
// never were taken from closedPrivateOwners: IDsLocked reads the task
// files of every owner alone.
func TestARemovedPrivateSpacesTasksAreFoundOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		foldersByHand(t, cn, place.UserFolder("alice")+"/old/_tasks/tasks.json", "[]\n")
		got := cn.closedPrivateOwners(cn.TaskFiles.EveryOwner())
		if !slices.Contains(got, taskmodel.PrivateSpaceOwner("alice", "old")) {
			t.Errorf("closed owners %v: alice's removed space old isn't among them", got)
		}
	})
}

// A start takes the task files as checked only with git's repository
// there: on a store without one taskDirs is never asked (TasksChecked
// answers no before it).
func TestTasksAreNeverCheckedWithoutARepositoryOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		cn.Cfg.Caps.History = true
		p := cn.TasksCheckedPath()
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(cn.tasksCheckedMark("0123456789abcdef0123456789abcdef01234567")), 0o666); err != nil {
			t.Fatal(err)
		}
		if cn.TasksChecked() {
			t.Error("checked without a repository")
		}
	})
}

// A user's notes are listed from the store: a note at the top of their
// private folder, titled by its heading, and not a page there that is no
// note nor a note in a folder below.
func TestTheNotesAreListedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		own := place.UserFolder("alice")
		foldersByHand(t, cn, own+"/2026-12-01_10-00-00_idea.md", "# Seed list\n")
		foldersByHand(t, cn, own+"/diary.md", "# Diary\n")
		foldersByHand(t, cn, own+"/old/2026-11-01_10-00-00_gone.md", "# Gone\n")
		got := cn.ListQuicknote(&Req{User: access.AsUser("alice")})
		if len(got) != 1 || got[0].Slug != own+"/2026-12-01_10-00-00_idea" || got[0].Title != "Seed list" {
			t.Errorf("alice's notes: %+v, want the one at her folder's top", got)
		}
	})
}

// What a task file holds otherwise than the newest version is read from
// the store: a file as that version has it changed no task.
func TestATaskFilesChangeIsReadOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		cn.Cfg.Caps.History = true
		if store.OpenStore == nil {
			if err := cn.GitSetup(); err != nil {
				t.Fatal(err)
			}
		}
		path := cn.TaskFiles.OpenPath(taskmodel.SharedOwner)
		rel, _ := cn.WikiRel(path)
		foldersByHand(t, cn, rel, `[{"id":"`+foldersTaskID+`","title":"Water the beds"}]`+"\n")
		if store.OpenStore == nil {
			for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "By hand"}} {
				if r := cn.RunGit(args...); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			}
		}
		if ids, err := cn.taskFileChangedIDs(path); err != nil || len(ids) != 0 {
			t.Errorf("a file as the newest version has it: changed %v, %v", ids, err)
		}
	})
}
