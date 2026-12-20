package web

import (
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki/wikitest"
)

// twoRootsRefusedYes: op run as a door runs it: asked first where it
// asks (a move to another space, shared.AskError), then with the yes to
// that question.
func twoRootsRefusedYes(t *testing.T, op func(yes string) error) error {
	t.Helper()
	err := op("")
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		err = op(wikitest.AskDigest(t, err))
	}
	return err
}

// Every operation that would land in both stores on two roots is
// refused whole today (storage.ErrAcrossStores), with nothing written
// in either store: no commit, no file changed. The list is the input of
// the step that splits such landings (docs/testing.md, "Landings refused
// across stores"); a row that starts to pass is that step's to change.
func TestTwoRootsRefusedAcrossStores(t *testing.T) {
	alice := access.AsUser("alice")
	for _, c := range []struct {
		name  string
		pages map[string]string // written to the wiki, by hand, before the operation
		setUp func(d *twoRootsDoors)
		op    func(t *testing.T, d *twoRootsDoors, ph shared.PagesHeld) error
	}{
		{name: "a page moved from main to dev", op: func(t *testing.T, d *twoRootsDoors, ph shared.PagesHeld) error {
			return twoRootsRefusedYes(t, func(yes string) error {
				_, _, err := d.wk.Pages.RenamePageOp(ph, alice, "main/a", "dev/a", "", yes)
				return err
			})
		}},
		{name: "a folder moved from main to dev", pages: map[string]string{"main/notes/n": "# N\n"},
			op: func(t *testing.T, d *twoRootsDoors, ph shared.PagesHeld) error {
				return twoRootsRefusedYes(t, func(yes string) error {
					_, _, _, err := d.wk.Pages.MoveFolderOp(ph, alice, "main/notes", "dev/notes", "", yes)
					return err
				})
			}},
		{name: "a tag renamed on pages of both stores", pages: map[string]string{"main/a": "# A\n\n[[tasks: tag=plan]]\n", "dev/b": "# B\n\n[[tasks: tag=plan]]\n"},
			op: func(t *testing.T, d *twoRootsDoors, ph shared.PagesHeld) error {
				_, err := d.wk.Content.RenameTagOp(ph, alice, "plan", "goal", false, "")
				return err
			}},
		{name: "an undo of changes in both stores",
			setUp: func(d *twoRootsDoors) {
				d.edit("alice", "dev/b", "# B\n\nalice in dev\n")
				d.edit("alice", "main/a", "# A\n\nalice in main\n")
			},
			op: func(t *testing.T, d *twoRootsDoors, ph shared.PagesHeld) error {
				versions := []storage.VersionAt{
					{Store: "dev", ID: storage.Version(d.git("dev", "rev-parse", "HEAD"))},
					{Store: "main", ID: storage.Version(d.git("main", "rev-parse", "HEAD"))},
				}
				_, err := d.wk.Content.UndoChangesOp(ph, alice, versions, "", nil)
				return err
			}},
		{name: "dev ended, its pages moved into main", op: func(t *testing.T, d *twoRootsDoors, ph shared.PagesHeld) error {
			return twoRootsRefusedYes(t, func(yes string) error {
				_, err := d.wk.Spaces.EndSpaceOp(ph, alice, "dev", "move" /* spaces.SpacePagesMove, as its form sends it */, place.MainSpaceFile, "old-dev", yes, false)
				return err
			})
		}},
		{name: "a task list moved from dev to the shared tasks",
			setUp: func(d *twoRootsDoors) {
				d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
					if _, err := d.wk.Tasks.CreateListOp(ph, alice, "chores", false, false, "dev", ""); err != nil {
						d.t.Fatal(err)
					}
				})
			},
			op: func(t *testing.T, d *twoRootsDoors, ph shared.PagesHeld) error {
				d.wk.Access.TaskFiles.Lock()
				defer d.wk.Access.TaskFiles.Unlock()
				return d.wk.Tasks.MoveListTo(ph, alice, tasksyntax.ListInfo{Name: "chores", Owner: taskmodel.SpaceOwner("dev")}, taskmodel.SharedOwner(), "Move", nil, nil)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := twoRootsDoorsWiki(t)
			if len(c.pages) > 0 {
				for rel, text := range c.pages { // a landing each: one store's
					wikitest.LandTexts(t, d.wk, "alice", "Set up", map[string]*string{rel + ".md": &text})
				}
			}
			if c.setUp != nil {
				c.setUp(d)
			}
			before := map[string]string{}
			for _, key := range []string{"main", "dev"} {
				before[key] = d.git(key, "rev-parse", "HEAD") + "|" + d.git(key, "status", "--porcelain")
			}
			files := twoRootsRefusedFiles(t, d)
			var err error
			d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = c.op(t, d, ph) })
			if !errors.Is(err, storage.ErrAcrossStores) {
				t.Errorf("err %v; want it refused as across stores", err)
			}
			for _, key := range []string{"main", "dev"} {
				if now := d.git(key, "rev-parse", "HEAD") + "|" + d.git(key, "status", "--porcelain"); now != before[key] {
					t.Errorf("%s changed: %q, was %q", key, now, before[key])
				}
			}
			if now := twoRootsRefusedFiles(t, d); !maps.Equal(now, files) {
				for f, text := range now {
					if files[f] != text {
						t.Errorf("%s written: %.200q", f, text)
					}
				}
				for f := range files {
					if _, ok := now[f]; !ok {
						t.Errorf("%s taken away", f)
					}
				}
			}
			if strings.Contains(d.text("dev/a")+d.text("main/c")+d.text("dev/notes/n"), "#") {
				t.Error("a page written at its new name")
			}
		})
	}
}

// twoRootsRefusedFiles: every file in the wiki's folder but the
// repositories' own, with its text.
func twoRootsRefusedFiles(t *testing.T, d *twoRootsDoors) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(d.wk.Store.Cfg.Data, func(path string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.IsDir() && e.Name() == ".git":
			return filepath.SkipDir
		case e.IsDir():
			return nil
		}
		b, err := os.ReadFile(path)
		files[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// On two roots a rename in main whose backlink is on a page of dev is no
// landing across stores: the move lands in main, and the link, in a place
// other than the page's, is re-pointed in a landing of its own in dev
// (pages' landTheirs, a landing per place), each store's commit its own.
func TestTwoRootsRenameRepointsALinkInTheOtherStore(t *testing.T) {
	d := twoRootsDoorsWiki(t)
	text := "# B\n\nSee [[/main/a|A]].\n"
	wikitest.LandTexts(t, d.wk, "alice", "Set up", map[string]*string{"dev/b.md": &text})
	if w := d.do("alice", "POST", "/rename/main/a", url.Values{"new_name": {"main/c"}}); w.Code != http.StatusFound {
		t.Fatalf("rename of main/a: %d %.300s", w.Code, w.Body.String())
	}
	if d.text("main/c") != "# A\n" || d.text("dev/b") != "# B\n\nSee [[/main/c|A]].\n" {
		t.Errorf("after the rename: main/c %q, dev/b %q", d.text("main/c"), d.text("dev/b"))
	}
	for _, key := range []string{"main", "dev"} {
		if st := d.git(key, "status", "--porcelain"); st != "" {
			t.Errorf("%s left uncommitted: %q", key, st)
		}
	}
	if !strings.Contains(d.git("dev", "show", "--name-only", "--format=", "HEAD"), "b.md") {
		t.Error("dev's last commit doesn't re-point dev/b")
	}
}
