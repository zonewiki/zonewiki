package content

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// halfMovesWiki: alice in dev and ops, bob in dev, dana an admin in neither,
// eve an admin in dev; the pages plan and notes/a, notes/b in dev, each space
// a repository.
func halfMovesWiki(t *testing.T) *Content {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in one store: a move is one commit")
	}
	cn := testContent(t, map[string]string{"main/index": "# Home\n", "dev/plan": "# Plan\n", "dev/notes/a": "# A\n", "dev/notes/b": "# B\n", "ops/x": "# X\n",
		"~/alice/journal/x": "# X\n"})
	cn.SplitStores([]storage.StoreKey{"main", "dev", "ops", "~/alice/journal"})
	storetest.GitOn(t, cn.Store)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,ops", "bob:dev", "dana", "eve:dev")
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["eve"].Role = people.RoleAdmin
	return cn
}

// halfMovesCut: do cut off as a kill would at the nth of its steps step.
func halfMovesCut(t *testing.T, cn *Content, step store.Step, n int, do func() error) {
	t.Helper()
	killed := false
	cn.Steps = func(at store.Step, _ store.Landing) error {
		if at == step {
			n--
		}
		if killed = killed || n == 0; killed {
			return errors.New("killed")
		}
		return nil
	}
	err := do()
	cn.Steps = nil
	if !killed || err == nil {
		t.Fatalf("not cut off at %s: %v", step, err)
	}
}

// halfMovesPages: alice's move of the page dev/plan, or of the folder
// dev/notes, to ops.
func halfMovesPages(t *testing.T, cn *Content, folder bool) func() error {
	alice := access.AsUser("alice")
	return func() (err error) {
		ph := sharedtest.HoldPages(t, cn)
		if folder {
			_, _, _, err = cn.MoveFolderOp(ph, alice, "dev/notes", "ops/notes", "", folderYes(cn, alice, "dev/notes", "ops/notes"))
		} else {
			_, _, err = cn.RenamePageOp(ph, alice, "dev/plan", "ops/plan", "", yesTo(cn, alice, "dev/plan", "ops/plan"))
		}
		return err
	}
}

// halfMovesTasks: alice's tasks written with title, the open ones with the
// owners of open and the closed ones with those of closed, by id.
func halfMovesTasks(cn *Content, title string, open, closed map[string]string) error {
	made := func(owners map[string]string, closedAt string) (tasks []*access.Task) {
		for _, id := range []string{"t1", "t2"} {
			if space, ok := owners[id]; ok {
				owner, _ := place.FolderOwner(space)
				tasks = append(tasks, &access.Task{ID: id, Title: title + id, Owner: owner, ClosedAt: closedAt})
			}
		}
		return tasks
	}
	alice := access.AsUser("alice")
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	if _, _, err := cn.TaskFiles.ReadForWriteLocked(alice); err != nil {
		return err
	}
	return cn.TaskFiles.WriteBothLocked(alice, made(open, ""), made(closed, cn.Now().Format("2006-01-02T15:04:05")), "Change")
}

// halfMovesSaid: what HalfMoves says, a move a line: its pages, its tasks and
// how many copies of each, the spaces, and what is untold.
func halfMovesSaid(t *testing.T, cn *Content) string {
	t.Helper()
	half, err := cn.HalfMoves()
	if err != nil {
		t.Fatal(err)
	}
	said := []string{}
	for _, m := range half {
		var what []string
		for _, p := range m.Pages {
			what = append(what, p[0]+">"+p[1])
		}
		for _, copies := range m.Tasks {
			task := copies[0].Task()
			what = append(what, fmt.Sprintf("%s*%d", task.ID, len(copies)))
		}
		line := fmt.Sprintf("%s %s in %s", m.User, what, m.Spaces)
		if m.Untold > 0 {
			line += fmt.Sprintf(", untold %d in %s", m.Untold, m.UntoldSpaces)
		}
		if m.Unreadable {
			line = "unreadable " + m.ID
		}
		said = append(said, line)
	}
	return strings.Join(said, "\n")
}

// A page's and a folder's move cut off is named by what is at both places at
// the time asked: nothing before the new copy is placed or once the old is
// gone, though the note is still there; each page still double; and it ends
// with either copy, whoever takes it away. While a space of it is closed it
// isn't named, and is again when reopened. What can't be looked at is untold,
// never none, but where the other copy is gone.
func TestHalfMovesNamesThePagesInBothPlaces(t *testing.T) {
	const page, folder = "alice [dev/plan.md>ops/plan.md] in [dev ops]", "alice [dev/notes/a.md>ops/notes/a.md dev/notes/b.md>ops/notes/b.md] in [dev ops]"
	remove := func(t *testing.T, cn *Content, rel string) {
		t.Helper()
		if err := os.Remove(filepath.Join(cn.Cfg.Data, rel)); err != nil {
			t.Fatal(err)
		}
	}
	block := func(t *testing.T, cn *Content, rel string) { // a folder of that name: no page that can be told
		remove(t, cn, rel)
		if err := os.Mkdir(filepath.Join(cn.Cfg.Data, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		folder bool
		step   store.Step
		n      int
		then   func(t *testing.T, cn *Content)
		want   string
	}{
		"before the new copy":               {false, store.StepIntent, 1, nil, ""},
		"after it":                          {false, store.StepPart, 1, nil, page},
		"after the removal, before the end": {false, store.StepPart, 2, nil, ""},
		"a folder":                          {true, store.StepPart, 1, nil, folder},
		"a folder, in the removal": {true, store.StepPart, 1, func(t *testing.T, cn *Content) { remove(t, cn, "dev/notes/a.md") },
			"alice [dev/notes/b.md>ops/notes/b.md] in [dev ops]"},
		"the old copy deleted": {false, store.StepPart, 1, func(t *testing.T, cn *Content) { remove(t, cn, "dev/plan.md") }, ""},
		"the new copy deleted": {false, store.StepPart, 1, func(t *testing.T, cn *Content) { remove(t, cn, "ops/plan.md") }, ""},
		"the new space closed": {false, store.StepPart, 1, func(t *testing.T, cn *Content) {
			accesstest.WriteSpace(t, cn.Access, "ops", "members = alice:owns\nended = yes\n")
		}, ""},
		"closed and reopened": {false, store.StepPart, 1, func(t *testing.T, cn *Content) {
			accesstest.WriteSpace(t, cn.Access, "ops", "members = alice:owns\nended = yes\n")
			accesstest.WriteSpace(t, cn.Access, "ops", "members = alice:owns\n")
		}, page},
		"a copy that can't be told": {true, store.StepPart, 1, func(t *testing.T, cn *Content) { block(t, cn, "dev/notes/a.md") },
			"alice [dev/notes/b.md>ops/notes/b.md] in [dev ops], untold 1 in [dev ops]"},
		"that, its other gone": {false, store.StepPart, 1, func(t *testing.T, cn *Content) { block(t, cn, "dev/plan.md"); remove(t, cn, "ops/plan.md") }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			cn := halfMovesWiki(t)
			halfMovesCut(t, cn, c.step, c.n, halfMovesPages(t, cn, c.folder))
			if c.then != nil {
				c.then(t, cn)
			}
			if open, unread, err := cn.OpenMoves(); len(open) != 1 || len(unread) > 0 || err != nil {
				t.Fatalf("the notes: %+v, %v, %v; want the move's", open, unread, err)
			}
			if got := halfMovesSaid(t, cn); got != c.want {
				t.Errorf("said %q, want %q", got, c.want)
			}
		})
	}
}

// Tasks moved, both ways at once too, are named while a record of each is in
// both spaces, a closed one's as well; one not found where a task file can't be
// read is untold. Tasks of two spaces changed together, none of them moved,
// leave no note.
func TestHalfMovesNamesTheTasksInBothPlaces(t *testing.T) {
	was, toOps := map[string]string{"t1": "dev", "t2": "ops"}, map[string]string{"t1": "ops", "t2": "ops"}
	swapped := map[string]string{"t1": "ops", "t2": "dev"}
	devFile := func(text string) func(t *testing.T, cn *Content) {
		return func(t *testing.T, cn *Content) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "dev", "_tasks", "tasks.json"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	space := func(text string) func(t *testing.T, cn *Content) {
		return func(t *testing.T, cn *Content) { accesstest.WriteSpace(t, cn.Access, "dev", text) }
	}
	for name, c := range map[string]struct {
		open, closed map[string]string // the tasks as moved
		n            int               // cut off after this part
		then         func(t *testing.T, cn *Content)
		notes        int
		want         string
	}{
		"one":                         {toOps, nil, 1, nil, 1, "alice [t1*2] in [dev ops]"},
		"two ways, after both gains":  {swapped, nil, 2, nil, 1, "alice [t1*2 t2*2] in [dev ops]"},
		"closed as it moves":          {map[string]string{"t2": "ops"}, map[string]string{"t1": "ops"}, 1, nil, 1, "alice [t1*2] in [dev ops]"},
		"its old copy deleted":        {toOps, nil, 1, devFile("[]\n"), 1, ""},
		"its old file unreadable":     {toOps, nil, 1, devFile("{"), 1, "alice [] in [], untold 1 in [dev ops]"},
		"its old space closed":        {toOps, nil, 1, space("members = alice:owns\nended = yes\n"), 1, ""},
		"tasks that stay, all edited": {was, nil, 1, nil, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			cn := halfMovesWiki(t)
			if err := halfMovesTasks(cn, "Task ", was, nil); err != nil {
				t.Fatal(err)
			}
			halfMovesCut(t, cn, store.StepPart, c.n, func() error { return halfMovesTasks(cn, "Edited ", c.open, c.closed) })
			if c.then != nil {
				c.then(t, cn)
			}
			if open, unread, err := cn.OpenMoves(); len(open) != c.notes || len(unread) > 0 || err != nil {
				t.Fatalf("the notes: %+v, %v, %v; want %d", open, unread, err, c.notes)
			}
			if got := halfMovesSaid(t, cn); got != c.want {
				t.Errorf("said %q, want %q", got, c.want)
			}
		})
	}
}

// A task moved out of a private space whose file can't be read any more, whose
// tasks no list and no search has then: whether it is still there is untold,
// never "gone".
func TestHalfMovesOfASpaceNoOneReadsIsUntold(t *testing.T) {
	cn := halfMovesWiki(t)
	if err := halfMovesTasks(cn, "Task ", map[string]string{"t1": "~/alice/journal"}, nil); err != nil {
		t.Fatal(err)
	}
	halfMovesCut(t, cn, store.StepPart, 1, func() error { return halfMovesTasks(cn, "Task ", map[string]string{"t1": "ops"}, nil) })
	for text, want := range map[string]string{"title = Journal\n": "alice [t1*2] in [ops ~/alice/journal]", "title = \"broken\n[\n": "alice [] in [], untold 1 in [ops ~/alice/journal]"} {
		accesstest.WriteSpace(t, cn.Access, "~alice/journal", text)
		if got := halfMovesSaid(t, cn); got != want {
			t.Errorf("its file %q: said %q, want %q", text, got, want)
		}
	}
}

// An admin is shown every move cut off, by its mover, spaces and counts, and
// by name only the copies they see, each side for itself: dana, in neither
// space, none, eve those in dev. Who is no admin gets an error, alice, whose
// move it is, too; so does an admin where the notes can't be listed; a note
// that can't be read is shown as that.
func TestHalfMovesSeenNamesOnlyWhatTheAdminSees(t *testing.T) {
	cn := halfMovesWiki(t)
	if err := halfMovesTasks(cn, "Task ", map[string]string{"t1": "dev"}, nil); err != nil {
		t.Fatal(err)
	}
	halfMovesCut(t, cn, store.StepPart, 1, func() error { return halfMovesTasks(cn, "Task ", map[string]string{"t1": "ops"}, nil) })
	halfMovesCut(t, cn, store.StepPart, 1, halfMovesPages(t, cn, true))
	notes := cn.StatePath("moves", "open")
	if err := os.WriteFile(filepath.Join(notes, "zz.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[string][]string{
		"dana": {"alice 0 1 [dev ops] [] 1", "alice 2 0 [dev ops] [] 2", "zz unreadable"},
		"eve": {"alice 0 1 [dev ops] [[{ t1@dev /tasks?task=t1%40dev&view=open}]] 0",
			"alice 2 0 [dev ops] [[{dev/notes/a  }] [{dev/notes/b  }]] 0", "zz unreadable"},
	} {
		seen, err := cn.HalfMovesSeen(access.AsUser(user))
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, m := range seen {
			if m.Unreadable {
				said = append(said, m.ID+" unreadable")
				continue
			}
			said = append(said, fmt.Sprint(m.User, " ", m.Pages, " ", m.Tasks, " ", m.Spaces, " ", m.Copies, " ", m.HiddenOfThese))
		}
		slices.Sort(said) // the ids are random
		if !slices.Equal(said, want) {
			t.Errorf("%s is shown %q, want %q", user, said, want)
		}
	}
	for _, user := range []access.Asker{access.AsUser("alice"), access.AsUser(store.Visitor)} {
		if seen, err := cn.HalfMovesSeen(user); err == nil || seen != nil {
			t.Errorf("%s, no admin, is shown %+v, %v", user.Name, seen, err)
		}
	}
	if err := errors.Join(os.Rename(notes, notes+".aside"), os.WriteFile(notes, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if seen, err := cn.HalfMovesSeen(access.AsUser("dana")); err == nil {
		t.Errorf("notes that can't be listed: %+v, want an error", seen)
	}
}
