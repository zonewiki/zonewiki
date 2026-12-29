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
// eve an admin in dev, fay one in both and lab; the pages plan and notes/a,
// notes/b in dev, each space a repository.
func halfMovesWiki(t *testing.T) *Content {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in one store: a move is one commit")
	}
	cn := testContent(t, map[string]string{"main/index": "# Home\n", "dev/plan": "# Plan\n", "dev/notes/a": "# A\n", "dev/notes/b": "# B\n", "ops/x": "# X\n",
		"~/alice/journal/x": "# X\n", "lab/x": "# X\n"})
	cn.SplitStores([]storage.StoreKey{"main", "dev", "ops", "lab", "~/alice/journal"})
	storetest.GitOn(t, cn.Store)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,ops", "bob:dev", "dana", "eve:dev", "fay:dev,ops,lab")
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	for _, admin := range []string{"dana", "eve", "fay"} {
		cn.Settings().Users[admin].Role = people.RoleAdmin
	}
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

// halfMovesPage: alice's move of the page from to the name to.
func halfMovesPage(t *testing.T, cn *Content, from, to string) func() error {
	alice := access.AsUser("alice")
	return func() error {
		_, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), alice, from, to, "", yesTo(cn, alice, from, to))
		return err
	}
}

// halfMovesPages: alice's move of the page dev/plan, or of the folder
// dev/notes, to ops.
func halfMovesPages(t *testing.T, cn *Content, folder bool) func() error {
	if !folder {
		return halfMovesPage(t, cn, "dev/plan", "ops/plan")
	}
	alice := access.AsUser("alice")
	return func() error {
		_, _, _, err := cn.MoveFolderOp(sharedtest.HoldPages(t, cn), alice, "dev/notes", "ops/notes", "", folderYes(cn, alice, "dev/notes", "ops/notes"))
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
// how many copies of each, the spaces, and how many untold.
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
		if m.Untold() > 0 {
			line += fmt.Sprintf(", untold %d", m.Untold())
		}
		if m.Unreadable {
			line = "unreadable " + m.ID
		}
		said = append(said, line)
	}
	return strings.Join(said, "\n")
}

// halfMovesOwn: what HalfMovesOf tells user, a move a line: the names of its
// copies, and of how many it can't be told.
func halfMovesOwn(t *testing.T, cn *Content, user string, sharing bool) string {
	t.Helper()
	seen, err := cn.HalfMovesOf(access.AsUser(user), sharing)
	if err != nil {
		t.Fatal(err)
	}
	said := []string{}
	for _, m := range seen {
		var what []string
		for _, copies := range m.Copies {
			for _, c := range copies {
				what = append(what, c.Name+c.Task)
			}
		}
		line := fmt.Sprint(what)
		if len(m.Copies)+m.NotShared != m.Pages+m.Tasks || m.Unseen > 0 || m.In != "" {
			line += fmt.Sprintf(" miscounted: %+v", m)
		}
		if m.NotShared > 0 {
			line += fmt.Sprintf(", not shared %d", m.NotShared)
		}
		if m.Untold > 0 {
			line += fmt.Sprintf(", untold %d", m.Untold)
		}
		said = append(said, line)
	}
	slices.Sort(said) // the ids are random
	return strings.Join(said, "\n")
}

// A page's and a folder's move cut off is named by what is at both places at
// the time asked: nothing before the new copy is placed or once the old is
// gone, though the note is still there; each page still double; and it ends
// with either copy, whoever takes it away. While a space of it is closed it
// isn't named, and is again when reopened. What can't be looked at is untold,
// never none, but where the other copy is gone.
func TestHalfMovesNamesThePagesInBothPlaces(t *testing.T) {
	const own = "[dev/plan ops/plan]"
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
		own    string // what alice is told on her Tasks page
	}{
		"before the new copy":               {false, store.StepIntent, 1, nil, "", ""},
		"after it":                          {false, store.StepPart, 1, nil, page, own},
		"after the removal, before the end": {false, store.StepPart, 2, nil, "", ""},
		"a folder":                          {true, store.StepPart, 1, nil, folder, "[dev/notes/a ops/notes/a dev/notes/b ops/notes/b]"},
		"a folder, in the removal": {true, store.StepPart, 1, func(t *testing.T, cn *Content) { remove(t, cn, "dev/notes/a.md") },
			"alice [dev/notes/b.md>ops/notes/b.md] in [dev ops]", "[dev/notes/b ops/notes/b]"},
		"the old copy deleted": {false, store.StepPart, 1, func(t *testing.T, cn *Content) { remove(t, cn, "dev/plan.md") }, "", ""},
		"the new copy deleted": {false, store.StepPart, 1, func(t *testing.T, cn *Content) { remove(t, cn, "ops/plan.md") }, "", ""},
		"the new space closed": {false, store.StepPart, 1, func(t *testing.T, cn *Content) {
			accesstest.WriteSpace(t, cn.Access, "ops", "members = alice:owns\nended = yes\n")
		}, "", ""},
		"closed and reopened": {false, store.StepPart, 1, func(t *testing.T, cn *Content) {
			accesstest.WriteSpace(t, cn.Access, "ops", "members = alice:owns\nended = yes\n")
			accesstest.WriteSpace(t, cn.Access, "ops", "members = alice:owns\n")
		}, page, own},
		"a copy that can't be told": {true, store.StepPart, 1, func(t *testing.T, cn *Content) { block(t, cn, "dev/notes/a.md") },
			"alice [dev/notes/b.md>ops/notes/b.md] in [dev ops], untold 1", "[dev/notes/b ops/notes/b], untold 1"},
		"that, its other gone": {false, store.StepPart, 1, func(t *testing.T, cn *Content) { block(t, cn, "dev/plan.md"); remove(t, cn, "ops/plan.md") }, "", ""},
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
			if got := halfMovesOwn(t, cn, "alice", false); got != c.own {
				t.Errorf("alice is told %q, want %q", got, c.own)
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
	bothUnreadable := func(t *testing.T, cn *Content) {
		t.Helper()
		devFile("{")(t, cn)
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "ops", "_tasks", "tasks.json"), []byte("{"), 0o644); err != nil {
			t.Fatal(err)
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
		own          string // what alice is told on her Tasks page
	}{
		"one":                         {toOps, nil, 1, nil, 1, "alice [t1*2] in [dev ops]", "[t1@ops t1@dev]"},
		"two ways, after both gains":  {swapped, nil, 2, nil, 1, "alice [t1*2 t2*2] in [dev ops]", "[t1@dev t1@ops t2@dev t2@ops]"},
		"closed as it moves":          {map[string]string{"t2": "ops"}, map[string]string{"t1": "ops"}, 1, nil, 1, "alice [t1*2] in [dev ops]", "[t1@ops t1@dev]"},
		"its old copy deleted":        {toOps, nil, 1, devFile("[]\n"), 1, "", ""},
		"its old file unreadable":     {toOps, nil, 1, devFile("{"), 1, "alice [] in [dev ops], untold 1", "[], untold 1"},
		"both files unreadable":       {toOps, nil, 1, bothUnreadable, 1, "alice [] in [dev ops], untold 1", "[], untold 1"},
		"its old space closed":        {toOps, nil, 1, space("members = alice:owns\nended = yes\n"), 1, "", ""},
		"tasks that stay, all edited": {was, nil, 1, nil, 0, "", ""},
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
			if got := halfMovesOwn(t, cn, "alice", false); got != c.own {
				t.Errorf("alice is told %q, want %q", got, c.own)
			}
		})
	}
}

// A page and a task moved out of a private space: named while it is open; closed,
// neither is, though the task's old record is in no walk; while its file can't be
// read, the task, whose list no walk reads then, is untold, never "gone", also
// where the spaces no walk reads can't be told, but not once its copy in ops is
// gone or ops closed; and the page, which is there, is named.
func TestHalfMovesOutOfAPrivateSpace(t *testing.T) {
	const page, task, in, broken = "alice [~/alice/journal/x.md>ops/j.md]", "alice [t1*2]", " in [ops ~/alice/journal]", "title = \"broken\n[\n"
	cn := halfMovesWiki(t)
	if err := halfMovesTasks(cn, "Task ", map[string]string{"t1": "~/alice/journal"}, nil); err != nil {
		t.Fatal(err)
	}
	halfMovesCut(t, cn, store.StepPart, 1, func() error { return halfMovesTasks(cn, "Task ", map[string]string{"t1": "ops"}, nil) })
	halfMovesCut(t, cn, store.StepPart, 1, halfMovesPage(t, cn, "~/alice/journal/x", "ops/j"))
	spaces := cn.TaskFiles.ClosedSpaces
	const members = "members = alice:owns\n"
	for _, c := range []struct {
		file     string
		unlisted bool
		ops      string // the file of ops
		opsTasks string // its task file, "" as it is
		want     []string
	}{
		{"title = Journal\n", false, members, "", []string{task + in, page + in}},
		{"title = Journal\nended = yes\n", false, members, "", nil},
		{broken, false, members, "", []string{"alice []" + in + ", untold 1", page + in}},
		{broken, true, members, "", []string{"alice []" + in + ", untold 1", page + in}},
		{broken, false, members + "ended = yes\n", "", nil},
		{broken, false, members, "[]\n", []string{page + in}},
	} {
		accesstest.WriteSpace(t, cn.Access, "ops", c.ops)
		if c.opsTasks != "" {
			if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "ops", "_tasks", "tasks.json"), []byte(c.opsTasks), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		accesstest.WriteSpace(t, cn.Access, "~alice/journal", c.file)
		cn.TaskFiles.ClosedSpaces = spaces
		if c.unlisted {
			cn.TaskFiles.ClosedSpaces = func([]access.Owner) ([]access.Owner, error) { return nil, errors.New("not listed") }
		}
		got := strings.FieldsFunc(halfMovesSaid(t, cn), func(r rune) bool { return r == '\n' })
		slices.Sort(got) // the ids are random
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("its file %q, unlisted %v, ops %q %q: said %q, want %q", c.file, c.unlisted, c.ops, c.opsTasks, got, c.want)
		}
	}
}

// An admin is shown every move cut off, by its mover, spaces and counts, and
// by name only the copies they see, each side for itself, a closed task's with
// its own tab: dana, in neither space, none, eve those in dev, fay both; the
// others are counted. A page with a copy not for sharing is counted in sharing
// mode, neither copy named. Who to ask is the mover, but not the admin themselves
// nor who is no user any more. Who is no admin gets an error, alice, whose move it
// is, too; so does an admin where the notes can't be listed; a note that can't be
// read is shown as that.
func TestHalfMovesSeenNamesOnlyWhatTheAdminSees(t *testing.T) {
	cn := halfMovesWiki(t)
	cn.Settings().NoshareFolder = []string{"ops/notes/"}
	if err := halfMovesTasks(cn, "Task ", map[string]string{"t1": "dev"}, map[string]string{"t2": "dev"}); err != nil {
		t.Fatal(err)
	}
	halfMovesCut(t, cn, store.StepPart, 1, func() error {
		return halfMovesTasks(cn, "Task ", map[string]string{"t1": "ops"}, map[string]string{"t2": "ops"})
	})
	halfMovesCut(t, cn, store.StepPart, 1, halfMovesPages(t, cn, true))
	notes := cn.StatePath("moves", "open")
	if err := os.WriteFile(filepath.Join(notes, "zz.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	const tasks, pages, unread = "alice 0 2 both dev and ops ", "alice 2 0 both dev and ops ", "zz unreadable"
	task := func(ref, tab string) string {
		return "{ " + ref + " /tasks?task=" + strings.Replace(ref, "@", "%40", 1) + "&view=" + tab + "}"
	}
	eves := tasks + "[[" + task("t1@dev", "open") + "] [" + task("t2@dev", "closed") + "]] unseen 2 not shared 0"
	fays := tasks + "[[" + task("t1@ops", "open") + " " + task("t1@dev", "open") + "] [" + task("t2@ops", "closed") + " " + task("t2@dev", "closed") + "]] unseen 0 not shared 0"
	for _, c := range []struct {
		user    string
		sharing bool
		want    []string
	}{
		{"dana", false, []string{tasks + "[] unseen 2 not shared 0", pages + "[] unseen 2 not shared 0", unread}},
		{"dana", true, []string{tasks + "[] unseen 2 not shared 0", pages + "[] unseen 2 not shared 0", unread}},
		{"eve", false, []string{eves, pages + "[[{dev/notes/a  }] [{dev/notes/b  }]] unseen 2 not shared 0", unread}},
		{"fay", false, []string{fays, pages + "[[{dev/notes/a  } {ops/notes/a  }] [{dev/notes/b  } {ops/notes/b  }]] unseen 0 not shared 0", unread}},
		{"fay", true, []string{fays, pages + "[] unseen 0 not shared 2", unread}},
	} {
		seen, err := cn.HalfMovesSeen(access.AsUser(c.user), c.sharing)
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, m := range seen {
			if m.Unreadable {
				said = append(said, m.ID+" unreadable")
				continue
			}
			said = append(said, fmt.Sprintf("%s %d %d %s %v unseen %d not shared %d", m.User, m.Pages, m.Tasks, m.In, m.Copies, m.Unseen, m.NotShared))
		}
		slices.Sort(said) // the ids are random
		if !slices.Equal(said, c.want) {
			t.Errorf("%s, sharing %v, is shown\n%q, want\n%q", c.user, c.sharing, said, c.want)
		}
	}
	for mover, ask := range map[string]string{"alice": "alice", "dana": "", "gone": "", "": ""} {
		if got := cn.halfMoveSeen(access.AsUser("dana"), false, HalfMove{User: mover}).Ask; got != ask {
			t.Errorf("a move by %q: dana is to ask %q, want %q", mover, got, ask)
		}
	}
	for _, user := range []access.Asker{access.AsUser("alice"), access.AsUser(store.Visitor)} {
		if seen, err := cn.HalfMovesSeen(user, false); err == nil || seen != nil {
			t.Errorf("%s, no admin, is shown %+v, %v", user.Name, seen, err)
		}
	}
	if err := errors.Join(os.Rename(notes, notes+".aside"), os.WriteFile(notes, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if seen, err := cn.HalfMovesSeen(access.AsUser("dana"), false); err == nil {
		t.Errorf("notes that can't be listed: %+v, want an error", seen)
	}
}

// Where a move's pages and tasks are names an admin no private space but their
// own, a personal one, a closed one and a removed user's neither, and every made
// space.
func TestHalfMovesSeenNamesNoPrivateSpace(t *testing.T) {
	cn := halfMovesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/shut", "title = Shut\nended = yes\n")
	for _, c := range []struct {
		keys []storage.StoreKey
		want string
	}{
		{[]storage.StoreKey{"dev", "ops"}, "both dev and ops"},
		{[]storage.StoreKey{"dev", "main", "ops"}, "two of these spaces: dev, main, ops"},
		{[]storage.StoreKey{"ops", "~/alice/journal"}, "both ops and a private space"},
		{[]storage.StoreKey{"ops", "~/alice/shut"}, "both ops and a private space"},
		{[]storage.StoreKey{"main", "~/ghost/home"}, "both main and a private space"},
		{[]storage.StoreKey{"~/alice/home", "~/alice/journal"}, "two private spaces"},
		{[]storage.StoreKey{"~/alice/journal", "~/dana/home"}, "both ~/dana/home and a private space"},
		{[]storage.StoreKey{"ops", "~/alice/home", "~/alice/journal"}, "two of these spaces: ops, 2 private spaces"},
	} {
		if got := cn.halfMoveSeen(access.AsUser("dana"), false, HalfMove{Spaces: c.keys}).In; got != c.want {
			t.Errorf("%s: dana is told %q, want %q", c.keys, got, c.want)
		}
	}
}

// The mover alone is told of their move, and only of what they see both copies of
// now: not an admin in both spaces, not who is in one, not the visitor; the mover
// out of one of the spaces nothing, no count either. A page not for sharing is
// counted in sharing mode. A file they don't see that can't be read says nothing of
// theirs, one of their own private space neither. With no note of theirs that names
// a task no task file is read; notes that can't be listed are an error.
func TestHalfMovesOfTellsTheMoverAlone(t *testing.T) {
	cn := halfMovesWiki(t)
	cn.Settings().NoshareFolder = []string{"ops/notes/"}
	expect := func(when, user string, sharing bool, want string) {
		t.Helper()
		if got := halfMovesOwn(t, cn, user, sharing); got != want {
			t.Errorf("%s: %s, sharing %v, is told %q, want %q", when, user, sharing, got, want)
		}
	}
	noTaskRead := func(when string) {
		t.Helper()
		if cn.TaskRecs.Done {
			t.Errorf("%s: the task files are read", when)
		}
	}
	const pages, journal, task = "[dev/notes/a ops/notes/a dev/notes/b ops/notes/b]", "[~/alice/journal/x ops/j]", "[t1@ops t1@dev]"
	expect("no notes", "alice", false, "")
	noTaskRead("no notes")
	t.Run("the folder", func(t *testing.T) { halfMovesCut(t, cn, store.StepPart, 1, halfMovesPages(t, cn, true)) }) // its hold of the pages ends with it
	cn.TaskRecs.Done = false
	expect("pages", "alice", false, pages)
	noTaskRead("pages alone")
	if err := halfMovesTasks(cn, "Task ", map[string]string{"t1": "dev"}, nil); err != nil {
		t.Fatal(err)
	}
	halfMovesCut(t, cn, store.StepPart, 1, func() error { return halfMovesTasks(cn, "Task ", map[string]string{"t1": "ops"}, nil) })
	halfMovesCut(t, cn, store.StepPart, 1, halfMovesPage(t, cn, "~/alice/journal/x", "ops/j"))
	cn.TaskRecs.Done = false
	for _, user := range []string{"bob", "dana", "fay", store.Visitor, ""} {
		expect("all three", user, false, "")
	}
	noTaskRead("another's task")
	expect("all three", "alice", false, pages+"\n"+task+"\n"+journal)
	expect("all three", "alice", true, "[], not shared 2\n"+task+"\n"+journal)

	accesstest.WriteSpace(t, cn.Access, "ops", "members = fay:owns\n")
	expect("out of ops", "alice", false, "")
	accesstest.WriteSpace(t, cn.Access, "ops", "members = alice:owns\n")
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = \"broken\n[\n")
	expect("journal unreadable", "alice", false, pages+"\n"+task)
	write := func(rel, text string) {
		t.Helper()
		path := filepath.Join(cn.Cfg.Data, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	write("dev/_tasks/tasks.json", "[]\n")
	write("lab/_tasks/tasks.json", "{")
	if got := halfMovesSaid(t, cn); !strings.Contains(got, "alice [] in [dev ops], untold 1") {
		t.Fatalf("lab's file unreadable: said %q, want the task untold", got)
	}
	expect("lab's file unreadable, the task deleted in dev", "alice", false, pages)
	write("dev/_tasks/tasks.json", "{")
	expect("dev's file unreadable", "alice", false, "[], untold 1\n"+pages)
	accesstest.WriteSpace(t, cn.Access, "ops", "members = fay:owns\n")
	b := filepath.Join(cn.Cfg.Data, "dev", "notes", "b.md")
	if err := errors.Join(os.Remove(b), os.Mkdir(b, 0o755)); err != nil { // no page that can be told
		t.Fatal(err)
	}
	expect("out of ops, dev's file and a page unreadable", "alice", false, "")

	notes := cn.StatePath("moves", "open")
	if err := errors.Join(os.Rename(notes, notes+".aside"), os.WriteFile(notes, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if seen, err := cn.HalfMovesOf(access.AsUser("alice"), false); err == nil {
		t.Errorf("notes that can't be listed: %+v, want an error", seen)
	}
}
