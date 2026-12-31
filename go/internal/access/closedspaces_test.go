package access

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// A closed private space whose line on the list of the repositories is
// gone, its .git gone or not, is left out of what the wiki's stores answer
// together: with tasks in its folder, their files alone among them, which
// ids are free can't be told, nor whether a folder of a task's files is
// there; without any they can, as with a folder made by hand, and once its
// folder is moved away with no reading of the stores since; not where a link
// is left in its place, as what it leads to may hold them.
func TestAClosedSpaceOffTheListOfRepositoriesKeepsItsTaskIDs(t *testing.T) {
	accessOnDiskOnly(t, "a repository per space, and the list of them")
	for _, c := range []struct {
		what, file string // the one file below _tasks; "": none
		git, told  bool
		shut       string // the folder below the space's that can't be read
		moved      string // the folder moved away once the stores are read: "away", or "link", one to it left
	}{
		{"tasks, no .git", "tasks.json", false, false, "", ""},
		{"a task's files alone, no .git", "files/t1/a.txt", false, false, "", ""},
		{"tasks that can't be listed", "tasks.json", false, false, "_tasks", ""},
		{"a task's files that can't be listed", "files/t1/a.txt", false, false, "_tasks/files", ""},
		{"a folder that can't be searched", "", false, false, ".", ""},
		{"tasks, a .git", "tasks.json", true, false, "", ""},
		{"no tasks, no .git", "", false, true, "", ""},
		{"no tasks, a .git", "", true, true, "", ""},
		{"tasks, moved away", "tasks.json", false, true, "", "away"},
		{"tasks, a .git, moved away", "tasks.json", true, true, "", "away"},
		{"tasks, moved, a link to them", "tasks.json", false, false, "", "link"},
	} {
		t.Run(c.what, func(t *testing.T) {
			ac := closedPrivateAccess(t, "")
			storetest.GitOn(t, ac.Store)
			writeSpace(t, ac, "~alice/journal", "title = J\nended = yes\n")
			dir := filepath.Join(ac.Cfg.Data, "~", "alice", "journal")
			mustDo(t, os.RemoveAll(filepath.Join(dir, "_tasks")))
			if c.file != "" {
				mustDo(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, "_tasks", c.file)), 0o777))
				mustDo(t, os.WriteFile(filepath.Join(dir, "_tasks", c.file), []byte(oneTaskJSON), 0o666))
			}
			if !c.git {
				mustDo(t, os.RemoveAll(filepath.Join(dir, ".git")))
			}
			var listed []store.RepoMade // but the closed space's
			for _, key := range []string{"main", "~/alice/home", "~/bob/home", "~/dana/home"} {
				listed = append(listed, store.RepoMade{Key: key, How: store.RepoByFormat})
			}
			mustDo(t, store.ListRepos(ac.Cfg.Data, true, listed...))
			storetest.ReadAgain(ac.Store)
			ac.TaskFiles.ForgetParsed()
			if c.shut != "" {
				shut := filepath.Join(dir, c.shut)
				mustDo(t, os.Chmod(shut, 0))
				t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
			}
			if folders, err := ac.PageStore().Folders(t.Context(), "~/alice"); err != nil || len(folders) != 1 {
				t.Fatalf("alice's folders: %q, %v; want her home alone", folders, err)
			}
			if c.moved != "" {
				away := filepath.Join(t.TempDir(), "journal")
				mustDo(t, os.Rename(dir, away))
				if c.moved == "link" {
					mustDo(t, os.Symlink(away, dir))
				}
			}
			ac.TaskFiles.Lock()
			defer ac.TaskFiles.Unlock()
			if ids, err := ac.TaskFiles.IDsLocked(); c.told && err != nil || !c.told && !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("ids %v, %v; told: %v", ids, err, c.told)
			}
			if ids, err := ac.TaskFiles.TakenLocked([]string{"t1"}); c.told && err != nil || !c.told && !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("of t1 taken %v, %v; told: %v", ids, err, c.told)
			}
		})
	}
}

// A space whose ended is a word Zonewiki doesn't know: its folder there,
// its tasks' ids are taken and others are given; its folder gone and Zonewiki
// having made its repository, which ids are free can't be told, wiki-wide,
// until the file says what the log says it may. The log names the file.
func TestASpaceWhoseEndedIsUnknownAndTaskIDs(t *testing.T) {
	accessOnDiskOnly(t, "a repository per space, and the list of them")
	for _, c := range []struct {
		what                string
		folder, repos, told bool
	}{
		{"its folder there", true, true, true},
		{"never written in", false, false, true},
		{"its folder gone", false, true, false},
	} {
		t.Run(c.what, func(t *testing.T) {
			ac := closedSharedAccess(t, "")
			storetest.GitOn(t, ac.Store)
			dir := filepath.Join(ac.Cfg.Data, "garden")
			mustDo(t, os.WriteFile(filepath.Join(dir, "_tasks", "tasks.json"), []byte(oneTaskJSON), 0o666))
			var listed []store.RepoMade
			for _, key := range []string{"main", "~/alice/home", "~/bob/home", "~/dana/home", "~/frank/home", "~/vera/home", "garden"} {
				if key != "garden" || c.repos {
					listed = append(listed, store.RepoMade{Key: key, How: store.RepoByFormat})
				}
			}
			mustDo(t, store.ListRepos(ac.Cfg.Data, true, listed...))
			if !c.folder {
				mustDo(t, os.Rename(dir, filepath.Join(t.TempDir(), "garden")))
			}
			ids := func() (map[string]bool, error) {
				storetest.ReadAgain(ac.Store)
				ac.TaskFiles.ForgetParsed()
				ac.TaskFiles.Lock()
				defer ac.TaskFiles.Unlock()
				return ac.TaskFiles.IDsLocked()
			}
			log := plaintest.StderrOf(t, func() {
				writeSpaceFile(t, ac, "garden", "title = The garden\nmembers = alice:owns\nended = private\n")
				ac.TakeSpacesNow()
			})
			if !strings.Contains(log, people.SpaceFileName("garden")+" line 3 can't be read") || !strings.Contains(log, "ended = yes") || !strings.Contains(log, "ended = erased") {
				t.Errorf("the log: %s", log)
			}
			if got, err := ids(); c.told && (err != nil || got["t1"] != c.folder) || !c.told && !errors.Is(err, taskfiles.ErrCorrupt) {
				t.Errorf("ids %v, %v; told: %v", got, err, c.told)
			}
			if !c.told {
				writeSpaceFile(t, ac, "garden", "ended = erased\n")
				ac.TakeSpacesNow()
				if got, err := ids(); err != nil {
					t.Errorf("deleted for good by its file: %v, %v", got, err)
				}
			}
		})
	}
}
