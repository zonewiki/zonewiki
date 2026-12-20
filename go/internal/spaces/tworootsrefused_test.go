package spaces

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// twoRootsRefused: a wiki on two roots: main/a and dev/b kept in the
// stores main and dev (Data/main, Data/dev under place.SpaceStores, each
// its own repository), alice an admin in the group dev, bob in none.
// Skipped without git, or where the wiki is kept in another store.
type twoRootsRefused struct {
	t    *testing.T
	wk   *spacesTestWiki
	note string // a row's quick note, made in its setUp
}

// twoRootsRefusedHome: alice's own space's store (her quick notes, and
// where a space she makes private goes).
const twoRootsRefusedHome = "~/alice/home"

// twoRootsRefusedWiki: a twoRootsRefused, set up.
func twoRootsRefusedWiki(t *testing.T) *twoRootsRefused {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	wk := testSpaces(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", twoRootsRefusedHome + "/x": "# X\n"})
	wk.Content.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", twoRootsRefusedHome})
	wk.Content.Cfg.Caps.History = true
	if err := wk.Content.GitSetup(); err != nil {
		t.Fatal(err)
	}
	spacesWithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	return &twoRootsRefused{t: t, wk: wk}
}

// land: rel (a page's file) written with text and committed by alice, in
// its store.
func (d *twoRootsRefused) land(rel, text string) {
	d.t.Helper()
	spacesByHand(d.t, d.wk, rel, text)
	if err := spacesCommitAs(d.t, d.wk, "alice", "Set up", filepath.Join(d.wk.Cfg.Data, filepath.FromSlash(rel))); err != nil {
		d.t.Fatal(err)
	}
}

// git: git's output in the store key's repository.
func (d *twoRootsRefused) git(key string, args ...string) string {
	d.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", filepath.Join(d.wk.Cfg.Data, key)}, args...)...).Output()
	if err != nil {
		d.t.Fatalf("git %v in %s: %v", args, key, err)
	}
	return strings.TrimSpace(string(out))
}

// text: the page's file's text ("" none).
func (d *twoRootsRefused) text(rel string) string {
	b, _ := os.ReadFile(filepath.Join(d.wk.Cfg.Data, filepath.FromSlash(rel)+".md"))
	return string(b)
}

// twoRootsRefusedYes: op run as a door runs it: asked first where it
// asks (a move to another space, shared.AskError), then with the yes to
// that question.
func twoRootsRefusedYes(t *testing.T, op func(yes string) error) error {
	t.Helper()
	err := op("")
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		err = op(spacesAskDigest(t, err))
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
		setUp func(d *twoRootsRefused)
		op    func(t *testing.T, d *twoRootsRefused, ph shared.PagesHeld) error
	}{
		{name: "a tag renamed on pages of both stores", pages: map[string]string{"main/a": "# A\n\n[[tasks: tag=plan]]\n", "dev/b": "# B\n\n[[tasks: tag=plan]]\n"},
			op: func(t *testing.T, d *twoRootsRefused, ph shared.PagesHeld) error {
				_, err := d.wk.Content.RenameTagOp(ph, alice, "plan", "goal", false, "")
				return err
			}},
		{name: "an undo of changes in both stores",
			setUp: func(d *twoRootsRefused) {
				d.land("dev/b.md", "# B\n\nalice in dev\n")
				d.land("main/a.md", "# A\n\nalice in main\n")
			},
			op: func(t *testing.T, d *twoRootsRefused, ph shared.PagesHeld) error {
				versions := []storage.VersionAt{
					{Store: "dev", ID: storage.Version(d.git("dev", "rev-parse", "HEAD"))},
					{Store: "main", ID: storage.Version(d.git("main", "rev-parse", "HEAD"))},
				}
				_, err := d.wk.Content.UndoChangesOp(ph, alice, versions, "", nil)
				return err
			}},
		{name: "dev ended, its pages moved into main", op: func(t *testing.T, d *twoRootsRefused, ph shared.PagesHeld) error {
			return twoRootsRefusedYes(t, func(yes string) error {
				_, err := d.wk.Spaces.EndSpaceOp(ph, alice, "dev", "move" /* spaces.SpacePagesMove, as its form sends it */, place.MainSpaceFile, "old-dev", yes, false)
				return err
			})
		}},
		{name: "a note of alice's (her own store) moved into dev",
			setUp: func(d *twoRootsRefused) {
				body := "# Idea\n"
				d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
					var err error
					if d.note, err = d.wk.Content.Pages.CreateQuicknote(ph, alice, "idea", &body, ""); err != nil {
						d.t.Fatal(err)
					}
				})
				d.git(twoRootsRefusedHome, "add", "-A")
				d.git(twoRootsRefusedHome, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "Set up", "--allow-empty")
			},
			op: func(t *testing.T, d *twoRootsRefused, ph shared.PagesHeld) error {
				return twoRootsRefusedYes(t, func(yes string) error {
					_, _, err := d.wk.Content.Pages.MoveQuicknote(ph, alice, d.note, "dev", "idea", false, "", yes)
					return err
				})
			}},
		{name: "a task list moved from dev to the shared tasks",
			setUp: func(d *twoRootsRefused) {
				d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
					if _, err := d.wk.Content.Tasks.CreateListOp(ph, alice, "chores", false, false, "dev", ""); err != nil {
						d.t.Fatal(err)
					}
				})
			},
			op: func(t *testing.T, d *twoRootsRefused, ph shared.PagesHeld) error {
				d.wk.Content.Tasks.TaskFiles.Lock()
				defer d.wk.Content.Tasks.TaskFiles.Unlock()
				return d.wk.Content.Tasks.MoveListTo(ph, alice, tasksyntax.ListInfo{Name: "chores", Owner: taskmodel.SpaceOwner("dev")}, taskmodel.SharedOwner(), "Move", nil, nil)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := twoRootsRefusedWiki(t)
			if len(c.pages) > 0 {
				for rel, text := range c.pages { // a landing each: one store's
					d.land(rel+".md", text)
				}
			}
			if c.setUp != nil {
				c.setUp(d)
			}
			before := map[string]string{}
			for _, key := range []string{"main", "dev", twoRootsRefusedHome} {
				before[key] = d.git(key, "rev-parse", "HEAD") + "|" + d.git(key, "status", "--porcelain")
			}
			files := twoRootsRefusedFiles(t, d)
			var err error
			d.wk.WithPagesLocked(func(ph shared.PagesHeld) { err = c.op(t, d, ph) })
			if !errors.Is(err, storage.ErrAcrossStores) {
				t.Errorf("err %v; want it refused as across stores", err)
			}
			for _, key := range []string{"main", "dev", twoRootsRefusedHome} {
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
			if strings.Contains(d.text("main/c"), "#") {
				t.Error("a page written at its new name")
			}
		})
	}
}

// twoRootsRefusedFiles: every file in the wiki's folder but the
// repositories' own, with its text.
func twoRootsRefusedFiles(t *testing.T, d *twoRootsRefused) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(d.wk.Cfg.Data, func(path string, e fs.DirEntry, err error) error {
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
