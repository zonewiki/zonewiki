package wiki

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// moveUncommittedMoves: the doors that move out of dev into ops, each with a
// text that what it moves alone holds.
var moveUncommittedMoves = map[string]struct {
	text string
	move func(t *testing.T, wk *Wiki, ph shared.PagesHeld, alice access.Asker) error
}{
	"a task": {"Moved task", func(t *testing.T, wk *Wiki, _ shared.PagesHeld, alice access.Asker) error {
		for _, x := range wk.Tasks.TaskFiles.Open(alice) {
			if x.Title == "Moved task" {
				data := jsonobj.Obj{}
				data.Set("list", "ops/plans")
				_, asked := wk.Tasks.UpdateTask(alice, x.ID, data, "")
				data.Set("confirm", sharedtest.ConfirmOf(t, asked, "ops/plans"))
				_, err := wk.Tasks.UpdateTask(alice, x.ID, data, "")
				return err
			}
		}
		return errors.New("no such task")
	}},
	"a list with tasks":    {"Moved task", moveUncommittedList("dev/board")},
	"a list without tasks": {`"bare"`, moveUncommittedList("dev/bare")},
	"a list deleted into the other space": {"Moved task", func(_ *testing.T, wk *Wiki, ph shared.PagesHeld, alice access.Asker) error {
		_, err := wk.Tasks.DeleteListOp(ph, alice, "dev/board", "ops/plans", false, "", "")
		if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
			_, err = wk.Tasks.DeleteListOp(ph, alice, "dev/board", "ops/plans", false, ask.Digest(), "")
		}
		return err
	}},
	"a page": {"Text of the page", func(_ *testing.T, wk *Wiki, ph shared.PagesHeld, alice access.Asker) error {
		_, _, err := wk.Pages.RenamePageOp(ph, alice, "dev/plan", "ops/plan", "", yesTo(wk, alice, "dev/plan", "ops/plan"))
		return err
	}},
}

// moveUncommittedList: the list ref moved to ops.
func moveUncommittedList(ref string) func(*testing.T, *Wiki, shared.PagesHeld, access.Asker) error {
	return func(_ *testing.T, wk *Wiki, ph shared.PagesHeld, alice access.Asker) error {
		_, asked := wk.Tasks.SetListPlaceOp(ph, alice, ref, "ops", "", "")
		_, err := wk.Tasks.SetListPlaceOp(ph, alice, ref, "ops", sharedtest.DigestOf(asked), "")
		return err
	}
}

// moveUncommittedWiki: a started wiki with the spaces dev and ops, and in dev
// what moveUncommittedMoves moves.
func moveUncommittedWiki(t *testing.T, alice access.Asker) *Wiki {
	t.Helper()
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	wk := namingWiki(t, true)
	namingStart(wk)
	for _, name := range []string{"dev", "ops"} {
		if _, err := wk.Spaces.MakeSpaceOp(alice, name, "", nil); err != nil {
			t.Fatal(err)
		}
	}
	text := "# Plan\n\nText of the page\n"
	if _, err := wk.Store.LandWrites(t.Context(), store.Landing{User: "alice", Message: "Add a page", Writes: []storage.Write{{Rel: "dev/plan.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range [][2]string{{"board", "dev"}, {"bare", "dev"}, {"plans", "ops"}} {
			if _, err := wk.Tasks.CreateListOp(ph, alice, l[0], false, false, l[1], ""); err != nil {
				t.Fatal(err)
			}
		}
		for title, list := range map[string]string{"Moved task": "dev/board", "Task of ops": "ops/plans"} {
			data := jsonobj.Obj{}
			data.Set("title", title)
			data.Set("list", list)
			if _, err := wk.Tasks.CreateTask(alice, data, "Add a task"); err != nil {
				t.Fatal(err)
			}
		}
	})
	return wk
}

// moveUncommittedFiles: every file of the space, but its repository's own,
// with its bytes, as one text.
func moveUncommittedFiles(t *testing.T, wk *Wiki, space string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(filepath.Join(wk.Store.Cfg.Data, space), func(path string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.IsDir() && e.Name() == ".git":
			return filepath.SkipDir
		case !e.IsDir():
			text, err := os.ReadFile(path)
			b.WriteString(path + "\n" + string(text) + "\n")
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// What a move across spaces takes stays where it was, byte for byte, where the
// new space refuses the commit of its copy, by each door; also once a person
// puts the new space back to its last commit, and after two starts. The
// answer is no success.
func TestAMoveWhoseCopyIsNotCommittedKeepsTheOriginal(t *testing.T) {
	alice := access.AsUser("alice")
	for name, c := range moveUncommittedMoves {
		t.Run(name, func(t *testing.T) {
			wk := moveUncommittedWiki(t, alice)
			was, ops := moveUncommittedFiles(t, wk, "dev"), filepath.Join(wk.Store.Cfg.Data, "ops")
			if !strings.Contains(was, c.text) || strings.Contains(moveUncommittedFiles(t, wk, "ops"), c.text) {
				t.Fatalf("before: %q isn't in dev alone", c.text)
			}
			branchlocktest.Lock(t, ops)
			var err error
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = c.move(t, wk, ph, alice) })
			branchlocktest.Unlock(t, ops)
			if err == nil {
				t.Error("the move is answered as made")
			}
			if now := moveUncommittedFiles(t, wk, "dev"); now != was {
				t.Errorf("stopped (%v): dev holds\n%s\nwant\n%s", err, now, was)
			}
			if !strings.Contains(moveUncommittedFiles(t, wk, "ops"), c.text) {
				t.Errorf("stopped (%v): %q isn't in ops: the move wasn't cut", err, c.text)
			}
			if r := storetest.GitIn(t, wk.Store, "ops", "reset", "-q", "--hard"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			for _, when := range []string{"after a start", "after a second start"} {
				log := plaintest.StderrOf(t, func() {
					wk = namingNext(t, wk)
					namingStart(wk)
					wk.Settle() // its pack logs too, till then
				})
				if now := moveUncommittedFiles(t, wk, "dev"); now != was {
					t.Errorf("%s: dev holds\n%s\nwant\n%s\nlog %s", when, now, was, log)
				}
				if strings.Contains(moveUncommittedFiles(t, wk, "ops"), c.text) {
					t.Errorf("%s: %q is in ops again", when, c.text)
				}
			}
		})
	}
}
