package spaces

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/tasksyntax"

	"zonewiki/internal/history"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// journalWithLists: alice's private space journal with the lists errands
// (two open tasks) and reading (one open, one closed), made by
// CreateListOp; the folder of its task files.
func journalWithLists(t *testing.T, ph shared.PagesHeld, wk *spacesTestWiki) string {
	t.Helper()
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	alice := access.AsUser("alice")
	for _, l := range []string{"errands", "reading"} {
		if _, err := wk.CreateListOp(ph, alice, l, true, false, "journal", ""); err != nil {
			t.Fatal(err)
		}
	}
	spacesWriteTasks(t, wk, journalOwner,
		&access.Task{ID: "j1", Title: "milk", List: "errands", Owner: journalOwner},
		&access.Task{ID: "j2", Title: "bread", List: "errands", Owner: journalOwner},
		&access.Task{ID: "j3", Title: "a book", List: "reading", Owner: journalOwner})
	spacesPathByHand(t, wk, wk.TaskFiles.Dir(journalOwner)+"/closed.json", `[{"id":"j4","title":"read","list":"reading","done":true,"closed_at":"2026-12-01T10:00:00"}]`, 0o600)
	return wk.TaskFiles.Dir(journalOwner)
}

// filesUnder: every file under dir with its bytes.
func filesUnder(t *testing.T, wk *spacesTestWiki, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if rel, ok := spacesInStore(wk, dir); ok {
		for _, r := range spacesEntriesUnder(t, wk, rel) {
			p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(r))
			raw, err := spacesReadFile(t, wk, p)
			if err != nil {
				t.Fatal(err)
			}
			files[p] = string(raw)
		}
		return files
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := spacesReadFile(t, wk, p)
		files[p] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// removeYes: the yes to the question Remove of user's private space name
// asks now, as its door shows it: the question's digest; "" where it is
// refused, not asked.
func removeYes(ph shared.PagesHeld, wk *spacesTestWiki, user access.Asker, name string) string {
	var ask *shared.AskError
	if !errors.As(wk.RemovePrivateSpaceOp(ph, user, name, ""), &ask) {
		return ""
	}
	return ask.Digest()
}

// removeAsked: alice's Remove of journal answered yes to its question.
func removeAsked(t *testing.T, ph shared.PagesHeld, wk *spacesTestWiki) error {
	t.Helper()
	return wk.RemovePrivateSpaceOp(ph, access.AsUser("alice"), "journal", removeYes(ph, wk, access.AsUser("alice"), "journal"))
}

// Remove of a private space asks with its lists named and their open
// tasks counted, a yes to another state asks again, and after the yes its
// lists and tasks are no one's (not among alice's owners or lists, no
// task seen, nothing written there), their files as they were; Only me of
// the name brings them back with the same ids.
func TestRemovingAPrivateSpaceClosesItsLists(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	dir := journalWithLists(t, ph, wk)
	alice := access.AsUser("alice")
	var ask *shared.AskError
	if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", ""); !errors.As(err, &ask) ||
		!strings.Contains(ask.Error(), "#errands, #reading (3 open tasks) close with it") || !strings.Contains(ask.Error(), "Make the space journal again") {
		t.Fatalf("the question: %v", err)
	}
	stale := ask.Digest() // the yes to the question shown, as its door pairs them
	spacesWriteTasks(t, wk, journalOwner, &access.Task{ID: "j1", Title: "milk", List: "errands", Owner: journalOwner})
	if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", stale); !errors.As(err, &ask) || !strings.Contains(ask.Error(), "(1 open task)") {
		t.Fatalf("a yes to another state: %v", err)
	}
	spacesWriteTasks(t, wk, journalOwner,
		&access.Task{ID: "j1", Title: "milk", List: "errands", Owner: journalOwner},
		&access.Task{ID: "j2", Title: "bread", List: "errands", Owner: journalOwner},
		&access.Task{ID: "j3", Title: "a book", List: "reading", Owner: journalOwner})
	before := filesUnder(t, wk, dir)
	if err := removeAsked(t, ph, wk); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(wk.TaskFiles.Owners(alice), journalOwner) || wk.CanSeeTask(alice, &access.Task{Owner: journalOwner}) {
		t.Error("alice still has the journal's tasks")
	}
	for ref := range wk.TaskLists(alice) {
		if strings.HasPrefix(ref, "private/journal/") {
			t.Errorf("alice still has the list %s", ref)
		}
	}
	for _, task := range wk.TaskFiles.All(alice) {
		if strings.HasPrefix(task.ID, "j") {
			t.Errorf("alice still has the task %s", task.ID)
		}
	}
	if !maps.Equal(before, filesUnder(t, wk, dir)) {
		t.Error("the journal's task files changed")
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	lists := wk.TaskLists(alice)
	if _, ok := lists["private/journal/errands"]; !ok {
		t.Errorf("errands isn't back: %v", slices.Collect(maps.Keys(lists)))
	}
	var ids []string
	for _, task := range wk.TaskFiles.All(alice) {
		if task.Owner == journalOwner {
			ids = append(ids, task.ID)
		}
	}
	if slices.Sort(ids); !slices.Equal(ids, []string{"j1", "j2", "j3", "j4"}) {
		t.Errorf("the journal's tasks back: %v", ids)
	}
}

// What of the journal's task folder can't be read, or isn't what
// Zonewiki writes there, refuses Remove naming it, the space left as it
// was: never read as "no lists".
func TestRemoveRefusesWhereItsListsCantBeRead(t *testing.T) {
	spacesOnDiskOnly(t, "modes, a link and a stray file in a task folder (which the store's rules refuse)")
	t.Parallel()
	for name, spoil := range map[string]func(t *testing.T, dir string){
		"lists.json unreadable": func(t *testing.T, dir string) { unreadable(t, filepath.Join(dir, "lists.json")) },
		"lists/ unreadable":     func(t *testing.T, dir string) { unreadable(t, filepath.Join(dir, "lists")) },
		"_tasks a link": func(t *testing.T, dir string) {
			if err := os.Rename(dir, dir+"-real"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(dir+"-real", dir); err != nil {
				t.Fatal(err)
			}
		},
		"a file in lists/": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "lists", "stray"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk := spacesSpacesWiki(t)
			var dir string
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				dir = journalWithLists(t, ph, wk)
			})
			if err := os.MkdirAll(filepath.Join(dir, "lists", "errands"), 0o700); err != nil {
				t.Fatal(err)
			}
			spoil(t, dir)
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				err = wk.RemovePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "")
			})
			var ask *shared.AskError
			if err == nil || errors.As(err, &ask) || !strings.Contains(err.Error(), layouttest.Private("alice", "journal", "_tasks")) {
				t.Errorf("Remove: %v", err)
			}
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if removeYes(ph, wk, access.AsUser("alice"), "journal") != "" {
					t.Error("a yes is offered")
				}
			})
			if !wk.ownPrivateSpace(access.AsUser("alice"), "journal") {
				t.Error("the space was removed")
			}
		})
	}
}

// Remove's door holds the page lock, as every door that makes a list does, so a
// list is made before it (and counted in its question) or after it; and
// after it none is made in the removed space, even by a request that runs
// before the change is in effect, nor does an undo write its task file.
func TestNoListIsMadeInARemovedPrivateSpace(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	dir := journalWithLists(t, ph, wk)
	alice := access.AsUser("alice")
	tasksFile := strings.TrimPrefix(filepath.Join(dir, "tasks.json"), wk.Cfg.Data+"/")
	refused := func(when string) {
		t.Helper()
		_, err := wk.CreateListOp(ph, access.AsUser("alice"), "late", true, false, "journal", "")
		_, never := wk.CreateListOp(ph, access.AsUser("alice"), "late", true, false, "nospace", "")
		if err == nil || never == nil || err.Error() != strings.ReplaceAll(never.Error(), "nospace", "journal") {
			t.Errorf("%s: making a list in the removed journal: %v (one never made: %v)", when, err, never)
		}
		if err := wk.MayWriteTasksAt(access.AsUser("alice"), wk.OwnerPlace(journalOwner)); err == nil || err.Error() != strings.ReplaceAll(never.Error(), "nospace", "journal") {
			t.Errorf("%s: writing the removed journal's tasks: %v", when, err)
		}
		if tasksyntax.RegTaken(wk.TaskFiles.ReadLists(journalOwner), "late") {
			t.Errorf("%s: written into the journal's registry", when)
		}
		if _, err := wk.UndoFileRefusal(access.AsUser("alice"), "", "abc1234", history.FileChange{Path: tasksFile, Kind: 'M'}, nil, nil); err == nil {
			t.Errorf("%s: an undo writes the removed journal's task file", when)
		}
	}
	if _, err := wk.UndoFileRefusal(alice, "", "abc1234", history.FileChange{Path: tasksFile, Kind: 'M'}, nil, nil); err != nil {
		t.Fatalf("the journal's task file isn't alice's to undo: %v", err)
	}
	whileHeld(t, wk, func() {
		if err := removeAsked(t, ph, wk); err != nil {
			t.Fatal(err)
		}
	}, func() { refused("before the swap") })
	wk.TakeSpacesNow()
	refused("after the swap")
}

// The start's filing writes nothing into a removed private space's task
// files (never one of EveryOwner's), while it writes alice's own in
// Zonewiki's format.
func TestTheStartWritesNothingIntoARemovedPrivateSpace(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	dir := journalWithLists(t, ph, wk)
	if err := removeAsked(t, ph, wk); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, wk.Store, "~/alice/home") // alice's personal space, its first write made
	hand := `[{"id":"j1","title":"milk","list":"errands"}]`
	own := filepath.Join(wk.TaskFiles.Dir(taskmodel.UserOwner("alice")), "tasks.json")
	for _, f := range []string{filepath.Join(dir, "tasks.json"), own} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		spacesPathByHand(t, wk, f, hand, 0o600)
	}
	before := filesUnder(t, wk, dir)
	_ = os.Remove(wk.TasksCheckedPath())
	wk.SetUpTasks()
	if !maps.Equal(before, filesUnder(t, wk, dir)) {
		t.Error("the start wrote into the removed journal's task files")
	}
	if raw, _ := spacesReadFile(t, wk, own); string(raw) == hand {
		t.Error("the start left alice's own hand-edited file: the test proves nothing")
	}
}

// Who puts a task or a list into a private space of theirs they removed,
// or never had, is told they have no private space of that name, in the
// same words for both (MayWriteTasksAt's); a connection not given the
// private pages is told so, as before.
func TestPuttingIntoARemovedPrivateSpaceSaysItIsGone(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	journalWithLists(t, ph, wk)
	if err := removeAsked(t, ph, wk); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	alice := access.AsUser("alice")
	gone := wk.MayPutAt(alice, journalOwner)
	never := wk.MayPutAt(alice, taskmodel.PrivateSpaceOwner("alice", "nospace"))
	want := wk.MayWriteTasksAt(alice, wk.OwnerPlace(journalOwner))
	if gone == nil || want == nil || gone.Error() != want.Error() || never == nil || gone.Error() != strings.ReplaceAll(never.Error(), "nospace", "journal") {
		t.Errorf("putting into the removed journal: %v (one never made: %v; a write there: %v)", gone, never, want)
	}
	if err := wk.MayPutAt(access.Asker{Name: "alice", NoPrivate: true}, journalOwner); err == nil || err.Error() != string(access.MsgNoPrivate) {
		t.Errorf("a connection not given the private pages: %v", err)
	}
}

// End's refusal over a stray entry in a space's lists/ names the entry
// to an admin who is in the space, and to one who isn't only the space's task
// folder: they get no name of its lists.
func TestEndOverAStrayListEntryNamesItOnlyToTheSpace(t *testing.T) {
	spacesOnDiskOnly(t, "a stray file in a task folder's lists/, which the store's rules refuse")
	t.Parallel()
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	storetest.GitOn(t, wk.Store, "dev") // a space's folder is there with its repository
	dir := filepath.Join(wk.TaskFiles.Dir(taskmodel.SpaceOwner("dev")), "lists")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secretplans"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	folder := strings.TrimPrefix(filepath.Dir(dir), wk.Cfg.Data+"/") + "/"
	if _, err := wk.EndSpaceOp(ph, access.AsUser("dana"), "dev", "", "", "", "", false); err == nil || strings.Contains(err.Error(), "secretplans") || !strings.Contains(err.Error(), folder+" can't be read") {
		t.Errorf("an admin outside the space: %v", err)
	}
	wk.Settings().Users["alice"].Role = people.RoleAdmin // in dev, to manage it
	if _, err := wk.EndSpaceOp(ph, access.AsUser("alice"), "dev", "", "", "", "", false); err == nil || !strings.Contains(err.Error(), folder+"lists/secretplans can't be read") {
		t.Errorf("a member: %v", err)
	}
}

// Remove's yes is to its space: two private spaces of one title and no
// lists ask the same question, and the yes to one removes not the other.
func TestRemovesYesIsToItsOwnSpace(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	spacesWriteSpace(t, wk, "~alice/diary", "title = Journal\n")
	alice := access.AsUser("alice")
	yes := removeYes(ph, wk, alice, "journal")
	var ask *shared.AskError
	if err := wk.RemovePrivateSpaceOp(ph, alice, "diary", yes); !errors.As(err, &ask) {
		t.Fatalf("the journal's yes for the diary: %v", err)
	}
	if err := wk.RemovePrivateSpaceOp(ph, alice, "journal", yes); err != nil {
		t.Fatal(err)
	}
}

// A page's rename re-points the links in a removed private space's tasks
// too, as in an ended space's, so the tasks Only me brings back still
// lead to the page; a task file of it that can't be read stays as it
// lies, never written from an empty read, and the rest still follow.
func TestARenameRepointsARemovedPrivateSpacesTasks(t *testing.T) {
	t.Parallel()
	wk := spacesGitOpsWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	alice := access.AsUser("alice")
	spacesPutTestFile(t, wk, "main/notes.md", "# Notes\n")
	mustDo(t, spacesCommitAs(t, wk, "alice", "Save", filepath.Join(wk.Cfg.Data, "main/notes.md")))
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	if _, err := wk.CreateListOp(ph, alice, "errands", true, false, "journal", ""); err != nil {
		t.Fatal(err)
	}
	spacesWriteTasks(t, wk, journalOwner, &access.Task{ID: "j1", Title: "Read [[/main/notes]]", List: "errands", Owner: journalOwner})
	if err := removeAsked(t, ph, wk); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	dir := wk.TaskFiles.Dir(journalOwner)
	broken := filepath.Join(dir, "closed.json")
	spacesPathByHand(t, wk, broken, `[{"id":"j2","title":"[[main/notes]]"`, 0o600)
	if _, _, err := wk.RenamePageOp(ph, alice, "main/notes", "main/notes2", "", spacesYesTo(wk, alice, "main/notes", "main/notes2")); err != nil {
		t.Logf("the rename: %v", err) // the broken file is told as a link left
	}
	if text, _ := spacesReadFile(t, wk, filepath.Join(dir, "tasks.json")); !strings.Contains(string(text), "[[/main/notes2]]") {
		t.Errorf("the removed space's task link isn't re-pointed:\n%s", text)
	}
	if text, _ := spacesReadFile(t, wk, broken); string(text) != `[{"id":"j2","title":"[[main/notes]]"` {
		t.Errorf("the file that can't be read was written:\n%s", text)
	}
	if mine := spacesGitIn(t, wk, "~/alice/journal", "log", "-1", "--author=alice", "--format=%s", "--name-only"); strings.Contains(mine, "_tasks") {
		t.Errorf("the renamer's commit holds the removed space's task file:\n%s", mine)
	}
	if st := spacesGitIn(t, wk, "~/alice/journal", "status", "--porcelain"); strings.Contains(st, "_tasks/tasks.json") {
		t.Errorf("the re-pointed task file isn't committed:\n%s", st)
	}
	if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if got := wk.FindTasks(alice, "j1"); len(got) != 1 || got[0].Title != "Read [[notes2]]" {
		t.Errorf("brought back: %d, %+v", len(got), got)
	}
}
