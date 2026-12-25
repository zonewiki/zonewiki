//go:build unix

package wiki_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// What the child process of deletionKilled is told in its environment: the
// store it is on, what it does, the space's file, and the step it kills
// itself at.
const (
	deletionKilledOn   = "ZONE_TEST_DELETION_KILLED_ON"
	deletionKilledDo   = "ZONE_TEST_DELETION_KILLED_DO"
	deletionKilledFile = "ZONE_TEST_DELETION_KILLED_FILE"
	deletionKilledAt   = "ZONE_TEST_DELETION_KILLED_AT"
)

// TestDeletionKilledChild: Zonewiki's start, only in the child
// process of deletionKilled. "make": then the spaces' pages written;
// "delete": then the space deleted for good; "start": nothing more, killed
// in the start; "look": then what is left of the space printed.
func TestDeletionKilledChild(t *testing.T) {
	on, do, file := os.Getenv(deletionKilledOn), os.Getenv(deletionKilledDo), os.Getenv(deletionKilledFile)
	if on == "" {
		return
	}
	spacesAwayOn(t, on)
	wk := wiki.NewWiki()
	s := wk.OpenFolder(false)
	kill := func(step store.Step, _ store.Landing) error {
		if string(step) == os.Getenv(deletionKilledAt) {
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
		return nil
	}
	if do == "start" {
		wk.Store.Steps = kill
	}
	kind := wk.StartFromSettings(s)
	wk.MakeReady(kind)
	switch dana := access.AsUser("dana"); do {
	case "make":
		page, lists := "# Plan\n", `{"lists":[{"name":"attic"}]}`
		for _, rel := range []string{"yard/plan.md", "shed/plan.md", "~/alice/journal/plan.md"} {
			wikitest.LandTexts(t, wk, "alice", "Write", map[string]*string{rel: &page})
		}
		wikitest.LandTexts(t, wk, "alice", "Rename #attic", map[string]*string{"shed/_tasks/lists.json": &lists})
	case "delete":
		wk.Store.Steps = kill
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err := wk.Spaces.DeleteSpaceOp(ph, dana, file, "", "", wk.Search.DropSpace)
			answer, err := wk.Spaces.DeleteSpaceOp(ph, dana, file, file[strings.LastIndex(file, "/")+1:], wikitest.AskDigest(t, err), wk.Search.DropSpace)
			t.Fatalf("not killed: %q, %v", answer, err)
		})
	case "look":
		there := func(folder string) (there bool) {
			if err := wk.Access.PageStore().Names(t.Context(), storage.Under(folder), func(string) bool { there = true; return true }); err != nil {
				t.Error(err)
			}
			return there
		}
		folder := strings.Replace(file, "~", "~/", 1)
		_, listed, err := wk.Store.RepoFirstCommit(storage.StoreKey(folder))
		fmt.Printf("LEFT pages %v, history %v, listed %v %v; yard %v\n", there(folder), wk.Access.FolderHasHistory(folder), listed, err, there("yard"))
		for _, user := range []string{"alice", "dana"} {
			if strings.Contains(wk.Access.HideCommitNames(access.AsUser(user), storage.VersionAt{}, "Rename #attic to x", nil), "attic") {
				fmt.Println("SHOWN to", user)
			}
		}
	}
	wk.Settle()
}

// deletionKilledChild: the child process on the wiki in dir: its output,
// and whether it was killed.
func deletionKilledChild(t *testing.T, dir, on, do, file, at string) (out string, killed bool) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestDeletionKilledChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), deletionKilledOn+"="+on, deletionKilledDo+"="+do, deletionKilledFile+"="+file, deletionKilledAt+"="+at, "ZONE_DATA="+dir)
	b, err := cmd.CombinedOutput()
	if killed = err != nil && strings.Contains(err.Error(), "killed"); err != nil && !killed {
		t.Fatalf("%s %s: %v\n%s", do, at, err, b)
	}
	return string(b), killed
}

// deletionKilled: on the store on, a deletion for good killed at every step
// of it, its finish at the next start at the step after and at the same one
// again, and finished by the start after that: nothing of the space is
// left, in a watch and the semantic search's file neither, another is whole,
// its list's name shown to no one.
func deletionKilled(t *testing.T, on string) {
	spacesAwayOn(t, on)
	steps := []string{"erase-intent", "erase-folder", "erase-list", "erase-file", "erase-taken", "erase-gone", "erase-places", "erase-clean", "erase-bytes"}
	if on == "SQLite" {
		steps = slices.DeleteFunc(steps, func(s string) bool { return s == "erase-list" }) // git's alone
	}
	for _, file := range []string{"shed", "~alice/journal"} {
		for i, at := range steps {
			t.Run(file+" "+at, func(t *testing.T) {
				dir := t.TempDir()
				put := func(name, text string) {
					path := filepath.Join(dir, people.StateDirName, filepath.FromSlash(name))
					if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
						t.Fatal(err)
					}
				}
				password := "password = " + people.HashPassword("pw") + "\n"
				put("config", "[user alice]\n"+password+"[user dana]\nrole = admin\n"+password)
				put("spaces/yard", "title = Yard\nmembers = alice:owns\n")
				put("spaces/shed", "title = The shed\nmembers = alice:owns\n")
				put("spaces/~alice/journal", "title = Quillwort\n")
				if out, killed := deletionKilledChild(t, dir, on, "make", file, ""); killed {
					t.Fatalf("killed: %s", out)
				}
				put("spaces/shed", "title = The shed\nmembers = alice:owns\nended = yes\n")
				put("spaces/~alice/journal", "title = Quillwort\nended = yes\n")
				key := strings.Replace(file, "~", "~/", 1)
				put("watch/dana.json", `{"watch":{"`+key+`/plan":1,"yard/plan":1}}`)
				put("index/embeddings.json", `{"pages":{"`+key+`/plan":{"stamp":"1","chunks":[]},"yard/plan":{"stamp":"1","chunks":[]}},"tasks":{},"vectors":{}}`)
				if out, killed := deletionKilledChild(t, dir, on, "delete", file, at); !killed {
					t.Fatalf("not killed: %s", out)
				}
				if out, killed := deletionKilledChild(t, dir, on, "start", file, steps[min(i+1, len(steps)-1)]); !killed && at != "erase-clean" {
					t.Errorf("the start wasn't killed after %s: %s", at, out)
				}
				deletionKilledChild(t, dir, on, "start", file, at)
				out, _ := deletionKilledChild(t, dir, on, "look", file, "")
				if !strings.Contains(out, "LEFT pages false, history false, listed false <nil>; yard true") || file == "shed" && strings.Contains(out, "SHOWN") {
					t.Errorf("after: %s", out)
				}
				deletionKilledFiles(t, dir, file)
			})
		}
	}
}

// deletionKilledFiles: t fails unless in the wiki in dir no deletion is
// open, the space file's own file is its tombstone (a made one's, with one
// line in the log) or gone, and no file or folder has its name.
func deletionKilledFiles(t *testing.T, dir, file string) {
	t.Helper()
	state := filepath.Join(dir, people.StateDirName)
	if open, err := os.ReadDir(filepath.Join(state, "sequences")); err != nil || len(open) > 0 {
		t.Errorf("open: %v, %v", open, err)
	}
	text, err := os.ReadFile(filepath.Join(state, people.SpaceFilesDir, filepath.FromSlash(file)))
	log, _ := os.ReadFile(filepath.Join(state, people.SpacesLogName))
	if lines := strings.Count(string(log), `"deleted":true`); file == "shed" && (string(text) != "ended = erased\nlists = attic\n" || lines != 1) ||
		file != "shed" && (!errors.Is(err, fs.ErrNotExist) || lines != 0) {
		t.Errorf("its file: %q, %v; the log: %s", text, err, log)
	}
	key := strings.Replace(file, "~", "~/", 1)
	for _, name := range []string{"watch/dana.json", "index/embeddings.json"} { // one of the spaces' own, one of the search's
		if b, err := os.ReadFile(filepath.Join(state, filepath.FromSlash(name))); err != nil || strings.Contains(string(b), key+"/plan") || !strings.Contains(string(b), "yard/plan") {
			t.Errorf("%s: %s, %v", name, b, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(key))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("its folder: %v", err)
	}
}

// A deletion for good killed at any step is finished by the next starts,
// each its own process, on git and on SQLite.
func TestADeletionKilledIsFinishedAtTheStartGit(t *testing.T)    { deletionKilled(t, "git") }
func TestADeletionKilledIsFinishedAtTheStartSQLite(t *testing.T) { deletionKilled(t, "SQLite") }
