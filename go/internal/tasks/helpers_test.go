package tasks

// The helpers tasks' own tests call: tasks alone (testTasks), made as
// content's testContent makes a content, without pages, and content's
// test helpers its moved tests use, copied with a *Tasks.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// TestMain: a change of the settings file is read at once (no wait of
// people.ReloadEvery since the last look), for every test, set once
// before any runs, as content's tests do.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(m.Run())
}

// testTasks gives the test tasks of their own, kept in a repository per
// space (place.SpaceStores): a fresh folder made a wiki as a start makes
// a new one (StartFolder), the settings testContent writes (pages under
// main/secret/ are not for sharing) and the main space's first list
// written, then these pages put in it by hand (wiki rel without .md →
// text: main/x, dev/x, ~/alice/home/x); a rel in no store's folder fails
// the test, as wikitest.New's. The tasks' catch-up is bound as
// content.New binds it; of the store's hooks, a commit marks the task
// files (NoteTaskCommit) and a change of the settings ends the grants of
// users gone; a task written tells no one. No git: storetest.GitOn turns
// it on. When the test ends, what it still had running has ended, as
// Wiki.Settle waits for it.
func testTasks(t testing.TB, pages map[string]string) *Tasks {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	var tk *Tasks
	st, err := store.NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n",
		func(c store.Commit) {
			if c.Sha.ID != "" {
				tk.NoteTaskCommit(c.Changed, c.Sha)
			}
		},
		func() {},
		func(old, s *people.Settings) { tk.EndGoneUsersGrants(old, s) })
	if err != nil {
		t.Fatal(err)
	}
	sh := shared.New(st, func(paths []string) error { return tk.CatchUpTasks(paths) })
	tk = New(sh, Hooks{TaskWritten: func(TaskWrite) {}})
	t.Cleanup(func() { settleTasks(tk) })
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := tk.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	storetest.PagesInStores(t, st, pages)
	for rel, text := range pages {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return tk
}

// settleTasks: what the tasks still have running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds), a
// change of the settings waiting for the requests running, and the mark
// that follows a commit of task files not written (EndTasksMark).
func settleTasks(tk *Tasks) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		tk.Packing.Lock()
		running := tk.Packing.Running
		tk.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	tk.Draining.Wait()
	tk.EndTasksMark()
}

// askDigest: the digest of the question err asks (an AskError: a move to
// another space), as an operation is given its yes; fails where err asks
// nothing.
func askDigest(t *testing.T, err error) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Digest()
}

// b3cTaskFilesWiki: pastContentTaskPastWiki's task files as its upgrade
// leaves them (pastContentTaskPastMove), landed through the wiki's store:
// t-alice's in alice's folder, t-dev's in dev's, t-shared's and t-gone's
// in the main space's.
func b3cTaskFilesWiki(t *testing.T) *Tasks {
	t.Helper()
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	storetest.GitOn(t, cn.Store, "dev", "~/alice/home") // the stores the landing writes into, each with a repository
	// One landing per store: a landing reaches one space's store.
	storeLand(t, cn, "alice", "Tasks and their files", map[string]*string{
		layouttest.TaskUpload(layouttest.Own("alice"), "t-alice", "scan.png"): storeText("PNG"),
	})
	storeLand(t, cn, "alice", "Tasks and their files", map[string]*string{
		layouttest.TaskUpload(layouttest.Space("dev"), "t-dev", "spec.txt"): storeText("spec"),
	})
	storeLand(t, cn, "alice", "Tasks and their files", map[string]*string{
		layouttest.TaskUpload(layouttest.Main, "t-shared", "s.txt"): storeText("s"),
		layouttest.TaskUpload(layouttest.Main, "t-gone", "g.txt"):   storeText("g"),
	})
	return cn
}

// carryTaskWiki: taskMoveWiki with git, a task Sow in the main space's
// board, and an upload of it (scan.png, "scan") in that space's folder of
// its files; the task, and the folder's path on disk for owner.
func carryTaskWiki(t *testing.T) (cn *Tasks, id string, folder func(owner taskmodel.Owner) string) {
	t.Helper()
	cn = taskMoveWiki(t)
	storetest.GitOn(t, cn.Store)
	cn.WithPagesLocked(func(ph shared.PagesHeld) { id = newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board").ID })
	folder = func(owner taskmodel.Owner) string {
		return filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.TaskFiles(place.SpaceStores.OwnerFolder(owner), id)))
	}
	put := filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(place.SpaceStores.OwnerFolder(taskmodel.SharedOwner()), id), "scan.png")))
	storeByHandAt(t, cn, put, "scan")
	return cn, id, folder
}

// carryToGarden: the task id moved to garden/beds by alice, confirmed.
func carryToGarden(t *testing.T, cn *Tasks, id string) error {
	t.Helper()
	return moveTask(cn, "alice", id, "garden/beds", confirmOf(t, moveTask(cn, "alice", id, "garden/beds", ""), "garden/beds"))
}

// catchUpCommit: the commit rev's author, subject and Task trailers, one a line.
func catchUpCommit(cn *Tasks, rev string) string {
	out, _ := exec.Command("git", "-C", filepath.Join(cn.Cfg.Data, "main"), "log", "-1", "--format=%an%n%s%n%(trailers:key=Task,valueonly)", rev).Output()
	return strings.TrimSpace(string(out))
}

// catchUpLeftover: alice's create of "second" in the team list is written
// but its commit refused (the file holds it uncommitted, her draft); commits
// are allowed again after. The task, and the team list's file.
func catchUpLeftover(t *testing.T, ph shared.PagesHeld, cn *Tasks) (*access.Task, string) {
	t.Helper()
	newTestTask(t, ph, cn, "alice", "first", false)
	refuseCommits(t, cn)
	data := jsonobj.Obj{}
	data.Set("title", "second")
	data.Set("list", "team")
	second, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err == nil || !pagefiles.WrittenAnyway(err) || second == nil {
		t.Fatalf("the refused write: %v", err)
	}
	allowCommits(t, cn)
	files := must(cn.UncommittedFiles())
	if len(files) != 1 || draftWriterOf(cn, filepath.Join(cn.Cfg.Data, files[0].Filepath)) != "alice" {
		t.Fatalf("not one file left uncommitted, alice's draft: %v", files)
	}
	return second, filepath.Join(cn.Cfg.Data, files[0].Filepath)
}

// clock replaces now for a test.
func clock(t *testing.T, cn *Tasks, at time.Time) *time.Time {
	t.Helper()
	cur := at
	set(t, &cn.Clock, func() time.Time { return cur })
	return &cur
}

// configContent: a test content with this settings file, Zonewiki started
// on it, and a space's file for each group it names (WriteGroupSpaces).
func configContent(t *testing.T, text string) (*Tasks, string) {
	t.Helper()
	cn := testTasks(t, nil)
	return cn, configTake(t, cn, text)
}

// confirmOf: the yes to the question err asks of a move to the name to, as a
// door sends it back; fails where err asks nothing.
func confirmOf(t *testing.T, err error, to string) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Confirm(to)
}

// draftWriterOf: Writer of the file at path ("" outside the wiki), its
// error said in the answer, which no test's name matches.
func draftWriterOf(cn *Tasks, path string) string {
	w, err := cn.PathWriter(path)
	if err != nil {
		return "error: " + err.Error()
	}
	return w
}

// entriesUser: a user's section of a settings file, with more lines.
func entriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// failingGit: from here to the test's end git exits 1, saying nothing on
// its standard output, when one of its arguments is sub, and is itself
// otherwise ("": it always fails). It changes PATH: no t.Parallel().
func failingGit(t *testing.T, sub string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ -z '" + sub + "' ] || [ \"$a\" = '" + sub + "' ] && { echo 'fatal: failing on purpose' >&2; exit 1; }; done\n" +
		"[ -z '" + sub + "' ] && exit 1\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// foldersOnStores: run on a content kept in git's store and, under the
// tag sqlitestore, in the SQLite store (store.OpenerInUse() with
// writersSQLiteOpen, put back after),
// alice its user, the space garden hers. Not parallel: store.OpenerInUse() is the process's.
func foldersOnStores(t *testing.T, run func(t *testing.T, cn *Tasks)) {
	for _, name := range []string{"git", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			if name == "sqlite" {
				if writersSQLiteOpen == nil {
					t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
				}
				before := store.OpenerInUse()
				store.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)})
				t.Cleanup(func() { store.UseStore(before) })
			}
			cn := testTasks(t, map[string]string{"main/index": "# Home\n"})
			withUsers(t, cn, "alice")
			writeSpace(t, cn, "garden", "members = alice:owns\n")                                   // a space's folder a task's files may go to
			storeLand(t, cn, "alice", "Garden", map[string]string{"garden/index.md": "# Garden\n"}) // its store made by its first write, not by hand
			run(t, cn)
		})
	}
}

// foldersRefused: err is a refusal of the kind k.
func foldersRefused(err error, k refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == k
}

const foldersTaskID = "3f2b8c1e-6d4a-4b7e-9c2f-1a5e8d7b6c40"

// freshUsage: the next UsedBytes walks the wiki (the figure is the
// process's, not a test's).
func freshUsage(t *testing.T, cn *Tasks) {
	cn.ForgetUsage()
	t.Cleanup(cn.ForgetUsage)
}

// gitRefuses: on git's store, the wiki's git refuses a landing's commit
// when refuse says so, as a commit hook did before Zonewiki's git ran no
// hook: stopped at the commit step (cn.Steps), its files placed and left
// uncommitted. Nothing on another store.
func gitRefuses(t *testing.T, cn *Tasks, refuse func(store.Landing) bool) {
	t.Helper()
	if store.OpenerInUse() != nil {
		return
	}
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && refuse(l) {
			return errors.New("refused by the commit step")
		}
		return nil
	}
	t.Cleanup(func() { cn.Steps = nil })
}

func headSHA(t *testing.T, cn *Tasks) string {
	t.Helper()
	return storetest.HeadSHA(t, cn.Store, "main")
}

// importOpContent: a content with git and users: alice in the group dev,
// bob, and vera a viewer; its home page committed; dev's and each user's
// store a repository already, for a test's files committed by hand.
func importOpContent(t *testing.T) *Tasks {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	_ = os.MkdirAll(filepath.Join(cn.Cfg.Data, "main"), 0o777) // a store other than files on disk has made no folder
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, cn.Store, "dev", "~/alice/home", "~/bob/home", "~/vera/home") // each a repository before a hand commits in it
	storeMirror(t, cn, "main/index.md")                                              // the home in the store too, where it isn't git's files
	return cn
}

// lastCommitsWiki: a wiki with users (alice, bob) in git, and LastCommits
// starting over in it.
func lastCommitsWiki(t *testing.T) *Tasks {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	storetest.GitOn(t, cn.Store)
	return cn
}

// listsContentGeneralLookalike: a list name that looks like general
// (listNameKey), a full-width one: names are kept in lower case, so
// General is general.
const listsContentGeneralLookalike = "ｇｅｎｅｒａｌ"

// listsContentGeneralMoveRefusal: err is generalNameRefused's refusal of a list
// called name brought into owner's place (Who sees…, Make shared…).
func listsContentGeneralMoveRefusal(err error, name string, owner access.Owner) bool {
	return listsContentRefusedWith(err, refusal.RefusedInvalid) && err.Error() == MsgListGeneralMoveNotOwner.With(name, tasksyntax.PlaceWords(owner)).String()
}

// listsContentGeneralNameRefusal: err is generalNameRefused's refusal of the name
// given to a list of owner's place.
func listsContentGeneralNameRefusal(err error, name string, owner access.Owner) bool {
	return listsContentRefusedWith(err, refusal.RefusedInvalid) && err.Error() == MsgListGeneralNotOwner.With(name, tasksyntax.PlaceWords(owner)).String()
}

func listsContentInList(list string, tasks ...*access.Task) []*access.Task {
	for _, t := range tasks {
		t.List = list
	}
	return tasks
}

// listsContentJournalList: alice's private space journal with the list
// name of its own (written past Zonewiki: no door makes one yet), a task
// in it.
func listsContentJournalList(t *testing.T, cn *Tasks, name string) {
	t.Helper()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: name, Owner: listsContentJournalOwner}}}
	if _, err := pendingListsLanded(cn.TaskFiles, listsContentJournalOwner, reg); err != nil {
		t.Fatal(err)
	}
	listsContentWriteTasks(t, cn, listsContentJournalOwner, &access.Task{ID: "j-" + name, Title: "day", List: name, Owner: listsContentJournalOwner})
}

var listsContentJournalOwner = taskmodel.PrivateSpaceOwner("alice", "journal")

// listsContentMakeGeneral: the list general of the place owner, as Zonewiki makes it
// for a task that loses its list (no one makes one by hand).
func listsContentMakeGeneral(t *testing.T, cn *Tasks, owner access.Owner) {
	t.Helper()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	if owner.Personal() { // one made before the name was kept
		reg := cn.TaskFiles.ReadLists(owner)
		reg.Lists = append(reg.Lists, &taskfiles.List{Name: tasksyntax.GeneralListName, Settings: map[string]string{}})
		if _, err := pendingListsLanded(cn.TaskFiles, owner, reg); err != nil {
			t.Fatal(err)
		}
		return
	}
	path, err := cn.EnsureGeneralLocked(owner)
	if err == nil && path != "" { // pending till it lands
		err = cn.TaskFiles.CommitFilesLocked(access.Asker{}, "Set up lists", false, path)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func listsContentOldTask(id, title string, tags ...string) *access.Task {
	return &access.Task{ID: id, Title: title, Tags: tags, CreatedAt: "2026-01-01T10:00:00"}
}

// listsContentOpsWiki: membersWiki (alice in dev and ops, bob in design, carol in dev
// and disabled, dana an admin in no group, vera a viewer in ops) with
// frank, an editor in no group, and the space garden that alice owns and
// bob writes in, with a page.
func listsContentOpsWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := membersWiki(t)
	cn.Settings().Users["frank"] = &people.User{Name: "frank"}
	writeSpace(t, cn, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	// Landed, not put on disk: garden's first write makes its store.
	storeLand(t, cn, "", "Pages", map[string]string{layouttest.Space("garden", "beds.md"): "# P\n"})
	return cn
}

// listsContentOrdinaryGeneralYes: op, given the yes to the listsContentQuestion it asks first
// (a move to another space) when it asks one.
func listsContentOrdinaryGeneralYes(t *testing.T, op func(yes string) error) error {
	t.Helper()
	err := op("")
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		return op(ask.Digest())
	}
	return err
}

func listsContentPlainNameUnderABrokenFile(t *testing.T, how string) {
	{
		cn := testTasks(t, map[string]string{layouttest.Private("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n"})
		withUsers(t, cn, "alice", "bob")
		ph := sharedtest.HoldPages(t, cn)
		mustList(t, ph, cn, "alice", "todo", true)
		writeSpace(t, cn, "~alice/journal", "title = Journal\n")
		file := cn.StatePath(people.SpaceFilesDir, "~alice/journal")
		switch how {
		case "unparsable":
			writeSpace(t, cn, "~alice/journal", "[[[\n")
		case "file unreadable":
			listsContentUnreadable(t, file)
		case "folder unreadable":
			listsContentUnreadable(t, filepath.Dir(file))
		case "empty folder made unreadable": // as read before, empty: the same count
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			cn.TakeSpacesNow()
			listsContentUnreadable(t, filepath.Dir(file))
		case "spaces' folder unreadable":
			listsContentUnreadable(t, cn.StatePath(people.SpaceFilesDir))
		}
		cn.TakeSpacesNow()
		alice, day := access.AsUser("alice"), layouttest.Private("alice", "journal", "day")
		if l, ok := cn.ListOnPage("todo", day, cn.TaskLists(alice)); ok {
			t.Errorf("%s: the plain name is %+v", how, l)
		}
		if refs := cn.ListRefsOn(day, cn.TaskLists(alice)); slices.Contains(refs, "todo") {
			t.Errorf("%s: the editor offers %v", how, refs)
		}
		if _, _, _, ok := cn.NewListAt(alice, "errands", day); ok {
			t.Errorf("%s: a plain name makes a list", how)
		}
		if _, err := cn.CreateListOp(ph, alice, "errands", true, false, "journal", ""); err == nil {
			t.Errorf("%s: a list is made in the space", how)
		}
		if _, err := os.Stat(filepath.Join(cn.Cfg.Data, layouttest.Tasks(layouttest.Private("alice", "journal")))); err == nil {
			t.Errorf("%s: written into the space's folder", how)
		}
		if l, ok := cn.ListOnPage("todo", layouttest.Own("alice", "note"), cn.TaskLists(alice)); !ok || l.Owner != taskmodel.UserOwner("alice") {
			t.Errorf("%s: her own page's plain name: %+v %v", how, l, ok)
		}
	}
}

func listsContentPtr[T any](v T) *T { return &v }

func listsContentRefsOf(lists []tasksyntax.ListInfo) []string {
	out := []string{}
	for _, l := range lists {
		out = append(out, l.Ref)
	}
	return out
}

func listsContentRefusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// listsContentStartAgain: a second start changes nothing.
func listsContentStartAgain(t *testing.T, cn *Tasks) {
	t.Helper()
	before := listsContentTaskFilesText(t, cn)
	if err := cn.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if after := listsContentTaskFilesText(t, cn); after != before {
		t.Errorf("a second start changed the files:\n%s", after)
	}
}

// listsContentTaskFilesOf: TaskFiles.Files of owners, every folder listed.
func listsContentTaskFilesOf(t *testing.T, cn *Tasks, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := cn.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func listsContentTitles(tasks []*access.Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	sort.Strings(out)
	return out
}

// listsContentUnreadable: path made listsContentUnreadable for the test (back at its end); skips
// where the process reads it anyway (root keeping DAC_OVERRIDE).
func listsContentUnreadable(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	} else if _, err := os.ReadDir(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	}
}

// listsContentWriteTasks writes owner's open tasks as a file edited by hand has them.
func listsContentWriteTasks(t *testing.T, cn *Tasks, owner access.Owner, tasks ...*access.Task) {
	t.Helper()
	if err := taskfiles.Write(cn.TaskFiles.OpenPath(owner), tasks, false); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, storeRel(cn, cn.TaskFiles.OpenPath(owner)))
}

// listsContentWriteWikiFiles writes each path's text (path, text, path, text …) into
// the wiki, and commits them when message is given.
func listsContentWriteWikiFiles(t *testing.T, cn *Tasks, message string, files ...string) {
	t.Helper()
	var paths []string
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[i+1]), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if message != "" {
		if err := storeCommit(t, cn, "", message, paths...); err != nil {
			t.Fatal(err)
		}
		for _, p := range paths {
			if store.OpenerInUse() != nil { // in the store now: none left on disk, which it takes for a hand's files
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// moveQuestion: the moveQuestion err asks, "" for none.
func moveQuestion(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Text()
	}
	return ""
}

// moveRefusedWith: err is a refusal of this kind (wiki's refusedWith,
// helpers_test.go).
func moveRefusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// moveTask: the task id moved to the list to by user, with confirm ("":
// none); the error the write answers.
func moveTask(cn *Tasks, user, id, to, confirm string) error {
	data := jsonobj.Obj{}
	data.Set("list", to)
	if confirm != "" {
		data.Set("confirm", confirm)
	}
	_, err := cn.UpdateTask(access.AsUser(user), id, data, "")
	return err
}

// movesPutFile: data at rel in cn's wiki, put there by hand.
func movesPutFile(t *testing.T, cn *Tasks, rel string, data []byte) {
	t.Helper()
	storeByHand(t, cn, rel, storeText(string(data)))
}

// must: v, where err is nil; a panic, failing the test, otherwise.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// mustList makes a list, unpinned (as an assistant's create_task_list does).
func mustList(t *testing.T, ph shared.PagesHeld, cn *Tasks, user, name string, private bool) string {
	t.Helper()
	ref, err := cn.CreateListOp(ph, access.AsUser(user), name, private, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// narrowedMain: spacesWiki with the main space narrowed to the group dev
// (alice) and its owners the admins (dana): bob, frank and vera are
// outside it, and every page outside spaces/ is no page to them.
func narrowedMain(t *testing.T) *Tasks {
	t.Helper()
	cn := spacesWiki(t)
	writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return cn
}

// newGeneralContent: listsContentOpsWiki (garden alice's and bob's, dev
// alice's, ops alice's and vera's, a viewer; frank in no space) in git,
// for a test of a new task that names its space's general before there
// is one.
func newGeneralContent(t *testing.T) *Tasks {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := listsContentOpsWiki(t)
	storetest.GitOn(t, cn.Store, "garden") // garden's page written by hand: its folder made a repository too
	return cn
}

// newGeneralTask: user's new task titled title in the list ref.
func newGeneralTask(cn *Tasks, user access.Asker, title, ref string) (*access.Task, error) {
	data := jsonobj.Obj{}
	data.Set("title", title)
	data.Set("list", ref)
	return cn.CreateTask(user, data, "Add task "+title)
}

// newTestTask creates a task as user through the API's path; private asks
// for it to be theirs alone: in their private list "own". With users a
// shared task is always in a list: one that isn't private and names none
// (more: "list") is in the shared list "team"; pass "list", "" for the
// user's Inbox. Without users it is in no list.
func newTestTask(t *testing.T, ph shared.PagesHeld, cn *Tasks, user, title string, private bool, more ...string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if private {
		data.Set("list", ownList(t, ph, cn, user))
	} else if !cn.InboxOwner(access.AsUser(user)).Shared() && !slices.Contains(more, "list") {
		data.Set("list", teamList(t, ph, cn, user))
	}
	for i := 0; i+1 < len(more); i += 2 {
		data.Set(more[i], more[i+1])
	}
	task, err := cn.CreateTask(access.AsUser(user), data, commitwords.TaskCreated.Say())
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// openByID: the open tasks user sees, by id.
func openByID(cn *Tasks, user string) map[string]*access.Task {
	out := map[string]*access.Task{}
	for _, t := range cn.TaskFiles.Open(access.AsUser(user)) {
		out[t.ID] = t
	}
	return out
}

// ownList: user's private list "own", made when it isn't there.
func ownList(t *testing.T, ph shared.PagesHeld, cn *Tasks, user string) string {
	t.Helper()
	if _, ok := cn.TaskLists(access.AsUser(user))["private/own"]; !ok {
		if _, err := cn.CreateListOp(ph, access.AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "private/own"
}

// ownerHoldsOneTask: a hand-written file of one task (the wiki's
// oneTaskJSON, ownerholds_test.go).
const ownerHoldsOneTask = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

// pastContentCommitFiles writes each file (by its path in the wiki) and commits them
// all, in alice's name.
func pastContentCommitFiles(t *testing.T, cn *Tasks, msg string, files map[string]string) {
	t.Helper()
	var paths []string
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := cn.GitCommit("alice", msg, paths...); err != nil {
		t.Fatal(err)
	}
}

func pastContentGitIn(t *testing.T, cn *Tasks, args ...string) string {
	t.Helper()
	r := storeGitMain(t, cn, args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// pastContentGitOut: what git says to args in the wiki, trimmed; nothing where it fails.
func pastContentGitOut(cn *Tasks, args ...string) string {
	out, _ := exec.Command("git", append([]string{"-C", filepath.Join(cn.Cfg.Data, "main")}, args...)...).Output()
	return strings.TrimSpace(string(out))
}

// pastContentSyncWiki: a wiki with git and the user alice, her list made and a task
// on it (so its file is there), ZONE_SYNC on or off (a test's wiki has
// it off: the suite pays no fsync per write); what it syncs from then on
// is seen (pastContentSelectiveSyncs).
func pastContentSyncWiki(t *testing.T, on bool) (*Tasks, func() []string) {
	t.Helper()
	cn := testTasks(t, nil)
	if cn.Cfg.Sync {
		t.Error("a test's wiki has ZONE_SYNC on")
	}
	withUsers(t, cn, "alice")
	storetest.GitOn(t, cn.Store)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		teamList(t, ph, cn, "alice")
		newTestTask(t, ph, cn, "alice", "First", false)
	})
	cn.Cfg.Sync = on
	return cn, pastContentSelectiveSyncs(t, nil)
}

// pastContentTaskPastMove: what Zonewiki 0.8's move into spaces/ did to
// pastContentTaskPastWiki, in one commit under its words: alice's and dev's tasks,
// with their files, into their spaces' folders (the main task's and those
// of the task deleted for good stay), and format 2; the format then, as
// the move returned it.
func pastContentTaskPastMove(t *testing.T, cn *Tasks) (int, error) {
	t.Helper()
	for from, to := range map[string]string{
		"private/alice/_tasks/tasks.json":                layouttest.TasksFile(layouttest.Own("alice")),
		"groups/dev/_tasks/tasks.json":                   layouttest.TasksFile(layouttest.Space("dev")),
		layouttest.TaskFiles(layouttest.Main, "t-alice"): layouttest.TaskFiles(layouttest.Own("alice"), "t-alice"),
		layouttest.TaskFiles(layouttest.Main, "t-dev"):   layouttest.TaskFiles(layouttest.Space("dev"), "t-dev"),
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(to))), 0o777); err != nil {
			t.Fatal(err)
		}
		pastContentGitIn(t, cn, "mv", from, to)
	}
	pastContentWriteRel(t, cn, ".zone-format", "2\n")
	pastContentGitIn(t, cn, "add", "-A")
	pastContentGitIn(t, cn, "commit", "-q", "-m", commitwords.FoldersMoved.Say())
	return cn.CheckWikiFormat()
}

// pastContentTaskPastWiki: a wiki with git and users (alice in dev, bob) whose
// history holds every task's files in the main space's folder, as an
// earlier Zonewiki kept them: alice's private task's (t-alice), dev's
// (t-dev), the main task's (t-shared) and those of a task deleted for
// good (t-gone), each task in its owner's tasks file of the earlier
// layout; written by hand, in the format before spaces (1).
// pastContentTaskPastMove then moves them as Zonewiki 0.8's move did.
func pastContentTaskPastWiki(t *testing.T) *Tasks {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", ""))
	storetest.GitOn(t, cn.Store)
	for rel, text := range map[string]string{
		".zone-format": "1\n",
		layouttest.TaskUpload(layouttest.Main, "t-alice", "scan.png"): "PNG",
		layouttest.TaskUpload(layouttest.Main, "t-dev", "spec.txt"):   "spec",
		layouttest.TaskUpload(layouttest.Main, "t-dev", "old.txt"):    "old",
		layouttest.TaskUpload(layouttest.Main, "t-shared", "s.txt"):   "s",
		layouttest.TaskUpload(layouttest.Main, "t-gone", "g.txt"):     "g",
	} {
		pastContentWriteRel(t, cn, rel, text)
	}
	pastContentTaskPastTasks(t, cn, "private/alice/_tasks/tasks.json", "t-alice")
	pastContentTaskPastTasks(t, cn, "groups/dev/_tasks/tasks.json", "t-dev")
	pastContentTaskPastTasks(t, cn, layouttest.TasksFile(layouttest.Main), "t-shared")
	pastContentGitIn(t, cn, "add", "-A")
	pastContentGitIn(t, cn, "commit", "-q", "-m", "Tasks and their files in the earlier layout")
	return cn
}

// pendingListsLanded: a test's registry written (WriteListsOf: pending)
// and landed at once as Zonewiki's (CommitFilesLocked), as what a test
// sets up before what it tests; WriteListsOf's paths.
func pendingListsLanded(s *taskfiles.Store, owner taskfiles.Owner, r *taskfiles.Registry) ([]string, error) {
	paths, err := s.WriteListsOf(owner, r)
	if err != nil {
		return nil, err
	}
	return paths, s.CommitFilesLocked(access.Asker{}, "Set up lists", false, paths...)
}

// putFile writes data at rel in the wiki, its folders made (by hand in
// the store too, where it isn't git: storeMirror).
func putFile(t *testing.T, cn *Tasks, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, rel) // and in the store, where it isn't git
}

// refuseCommits: the wiki's git refuses every commit from here on, in
// each store's repository there now, until allowCommits (branchlocktest).
func refuseCommits(t *testing.T, cn *Tasks) {
	t.Helper()
	storeOnDiskOnly(t, "a commit git's pre-commit hook refuses, the write left uncommitted")
	for _, dir := range storeRepoDirs(t, cn) {
		branchlocktest.Lock(t, dir)
	}
}

// allowCommits: the wiki's git commits again (refuseCommits' locks gone).
func allowCommits(t *testing.T, cn *Tasks) {
	t.Helper()
	for _, dir := range storeRepoDirs(t, cn) {
		branchlocktest.Unlock(t, dir)
	}
}

// storeRepoDirs: the folder of each store's repository in the wiki's
// folder (main, a space's, a user's private one); the test fails where
// main has none, so a lock never falls on no repository.
func storeRepoDirs(t *testing.T, cn *Tasks) []string {
	t.Helper()
	var dirs []string
	for _, pattern := range []string{"*", "~/*/*"} {
		gits, err := filepath.Glob(filepath.Join(cn.Cfg.Data, filepath.FromSlash(pattern), ".git"))
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range gits {
			dirs = append(dirs, filepath.Dir(g))
		}
	}
	if !slices.Contains(dirs, filepath.Join(cn.Cfg.Data, "main")) {
		t.Fatal("main/ holds no repository to refuse commits in")
	}
	return dirs
}

// registryFailopenContent: alice's list secretboard, made in dev with a task,
// deleted into main's board; the delete's commit of dev's registry (dev
// is the list's own store, the one part of the delete that names it:
// main's part says no list's name), its files (wiki rels) and message.
func registryFailopenContent(t *testing.T) (*Tasks, string, []string, string) {
	t.Helper()
	cn := importOpContent(t)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		ref, err := cn.CreateListOp(ph, access.AsUser("alice"), "secretboard", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		mustList(t, ph, cn, "alice", "board", false)
		newTestTask(t, ph, cn, "alice", "Secret one", false, "list", ref)
		if _, asked := cn.DeleteListOp(ph, access.AsUser("alice"), ref, "board", false, "", ""); asked != nil {
			if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), ref, "board", false, askDigest(t, asked), ""); err != nil {
				t.Fatal(err)
			}
		}
	})
	sha := strings.TrimSpace(storetest.GitIn(t, cn.Store, "dev", "log", "-1", "--format=%H", "--", "_tasks/lists.json").Stdout)
	files := strings.Fields(storeKeyRels("dev", storetest.GitIn(t, cn.Store, "dev", "diff-tree", "--no-commit-id", "--name-only", "-r", sha).Stdout))
	msg := "Delete list #secretboard"
	if got := strings.TrimSpace(storetest.GitIn(t, cn.Store, "dev", "log", "-1", "--format=%s", sha).Stdout); got != msg {
		t.Fatalf("dev's commit of its registry says %q, want %q", got, msg)
	}
	return cn, sha, files, msg
}

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := membersWiki(t)
	s := cn.Settings()
	s.Users["erin"] = &people.User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &people.User{Name: "frank"}
	s.JoinGroups()
	return cn
}

// stderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in parallel,
// or the log of another test races with the swap.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// storeByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written in (or removed from) the wiki's folder on
// git, or landed in the SQLite store's database by hand.
func storeByHand(t testing.TB, cn *Tasks, rel string, text *string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		storeLandByHand(t, cn, "", "", []storage.Write{{Rel: rel, Text: text}})
		return
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if text == nil {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(*text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// storeByHandAt: text put at path (absolute) as a hand does it.
func storeByHandAt(t testing.TB, cn *Tasks, path, text string) {
	t.Helper()
	storeByHand(t, cn, storeRel(cn, path), &text)
}

// storeCommit: GitCommit of the files at paths (absolute; a folder: every
// file in it but hidden ones and the store's database) as the test wrote
// them on disk: on git a commit in each store's repository, in the order
// paths first name them; on the SQLite store, which can't land
// files written on disk, their texts landed through it as user's version
// with message (storeLand's way), one whose file is gone removed; the
// files that aren't pages by hand (storeMirror).
func storeCommit(t testing.TB, cn *Tasks, user, message string, paths ...string) error {
	if store.OpenerInUse() == nil { // a commit in each store's repository, as a hand would make it
		var keys []string
		byKey := map[string][]string{}
		for _, p := range paths {
			key, _, ok := place.StoreOf(place.SpaceStores, storeRel(cn, p))
			if !ok {
				t.Fatalf("storeCommit: %s is in no store", p)
			}
			if byKey[key] == nil {
				keys = append(keys, key)
			}
			byKey[key] = append(byKey[key], p)
		}
		for _, key := range keys {
			if err := cn.GitCommit(user, message, byKey[key]...); err != nil {
				return err
			}
		}
		return nil
	}
	var writes []storage.Write
	var files []string
	for _, p := range paths {
		err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			rel := storeRel(cn, path)
			switch {
			case errors.Is(err, fs.ErrNotExist) && path == p:
				writes = append(writes, storage.Write{Rel: rel})
				return nil
			case err != nil:
				return err
			case path != cn.Cfg.Data && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), store.DBName)):
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			case d.IsDir():
				return nil
			}
			if strings.Contains("/"+rel, "/_assets/") {
				files = append(files, rel) // an upload: landed by hand, as Zonewiki's Writes take no upload
				return nil
			}
			b, err := os.ReadFile(path)
			writes = append(writes, storage.Write{Rel: rel, Text: storeText(string(b))})
			return err
		})
		if err != nil {
			return err
		}
	}
	storeMirror(t, cn, files...)
	if len(writes) == 0 {
		return nil
	}
	cn.PageStore()
	_, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	return err
}

// storeFile: the text of the file at path (absolute) as the wiki's store
// has it ("" where it has none): fileText's on git.
func storeFile(t *testing.T, cn *Tasks, path string) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return fileText(t, path)
	}
	return storePage(cn, storeRel(cn, path))
}

// storeHas: the wiki's store holds a file at path (absolute).
func storeHas(cn *Tasks, path string) bool {
	_, ok := storeRead(cn, storeRel(cn, path))
	return ok
}

// storeHead: the version the wiki's history holds last.
// storeGitMain: git run in the main space's repository (storetest.GitIn),
// where a test's wiki keeps its pages and the shared task files.
func storeGitMain(t testing.TB, cn *Tasks, args ...string) store.GitResult {
	t.Helper()
	return storetest.GitIn(t, cn.Store, "main", args...)
}

// storeKeyRels: git's output in the repository of the store key with
// each line that names a file there (a .md, .json or a path) given as
// the wiki's rel (key/…), as the SQLite store names them; subjects and
// blank lines as they are.
func storeKeyRels(key, out string) string {
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if l != "" && !strings.Contains(l, " ") && (strings.Contains(l, "/") || strings.Contains(l, ".")) {
			lines[i] = key + "/" + l
		}
	}
	return strings.Join(lines, "\n")
}

// storeMainHistory: the history of the store that keeps the main space:
// main where the wiki is kept in a repository per space, else the one
// store "" (r5History) of a wiki kept whole; its rels the wiki's.
func storeMainHistory(t testing.TB, cn *Tasks) storage.History {
	t.Helper()
	key := storage.StoreKey("")
	if slices.Contains(cn.HistoryKeys(), place.MainSpaceName) {
		key = place.MainSpaceName
	}
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func storeHead(t testing.TB, cn *Tasks) string {
	t.Helper()
	v, err := storeMainHistory(t, cn).Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(v)
}

// storeHeadFiles: the rels the version v of the wiki's history changed
// ("": its last), sorted.
func storeHeadFiles(t testing.TB, cn *Tasks, v string) []string {
	t.Helper()
	if v == "" {
		v = storeHead(t, cn)
	}
	c, err := storeMainHistory(t, cn).Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, f := range c.Files {
		rels = append(rels, f.Rel)
	}
	slices.Sort(rels)
	return rels
}

// storeLand: texts (rel to text; a nil *string removes) landed as user's
// version with message through the wiki's store, whichever keeps it: a
// test's setup of pages as Zonewiki writes them (wikitest.LandTexts), in
// place of files written on disk and committed by path. Returns the
// version's id.
func storeLand[S string | *string](t testing.TB, cn *Tasks, user, message string, texts map[string]S) string {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		w := storage.Write{Rel: rel}
		switch v := any(texts[rel]).(type) {
		case string:
			w.Text = &v
		case *string:
			w.Text = v
		}
		writes = append(writes, w)
	}
	cn.PageStore() // opens the pages, which a Landing of Writes lands in
	id, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// storeMirror: the files at rels (paths from the wiki's folder) as the
// test wrote them on disk, taken into the wiki's store as a hand does it:
// nothing more on git, which reads the disk; on the SQLite store each
// landed by hand, the file there now or gone. A hidden one (.zone, .git)
// stays on disk alone.
func storeMirror(t testing.TB, cn *Tasks, rels ...string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		return
	}
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		if strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			continue // Zonewiki's and git's own (.zone, .git), on disk on every store
		}
		w := storage.Write{Rel: rel}
		if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err == nil {
			w.Text = storeText(string(b))
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		writes = append(writes, w)
	}
	storeLandByHand(t, cn, "", "", writes)
}

// storeNotYet: the test skipped on a store other than git's, since
// Zonewiki doesn't yet do there what it checks (why: the gap, and who
// owes it; wikitest.NotYetOnSQLite).
func storeNotYet(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("not yet on this store: " + why)
	}
}

// storeOnDiskOnly: the test skipped on a store other than git's, since
// what it looks at only a disk or git has (wikitest.OnDiskOnly).
func storeOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// storeOneAfter: the wiki's history holds one version after head, as its
// last: its parent is head.
func storeOneAfter(t testing.TB, cn *Tasks, head string) bool {
	t.Helper()
	c, err := storeMainHistory(t, cn).Change(context.Background(), storage.Version(storeHead(t, cn)))
	if err != nil {
		t.Fatal(err)
	}
	return len(c.Parents) == 1 && string(c.Parents[0]) == head
}

// storeRead: the text at rel as the wiki's store holds it (a page's
// through its pages, a file's through its files); false where it can't
// be read.
func storeRead(cn *Tasks, rel string) (string, bool) {
	ctx := context.Background()
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, _, err := cn.PageStore().Read(ctx, slug)
		return text, err == nil
	}
	f, err := cn.FileStore().Open(ctx, rel)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err == nil
}

// storeRel: path's path from the wiki's folder, as the store names it.
func storeRel(cn *Tasks, path string) string {
	rel, _ := filepath.Rel(cn.Cfg.Data, path)
	return filepath.ToSlash(rel)
}

// storeTasksByHand: tasks put in the task file at path (absolute) as a
// hand does it.
func storeTasksByHand(t testing.TB, cn *Tasks, path string, tasks ...*access.Task) {
	t.Helper()
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		t.Fatal(err)
	}
	storeByHandAt(t, cn, path, text)
}

// storeText: the address of a copy of s, a text for storeLand.
func storeText(s string) *string { return &s }

const strictFindID = "0a1b2c3d-0000-4000-8000-00000000eeee"

// taskMoveWiki: alice (in dev), bob and carol, editors, and vera, a viewer;
// the spaces garden (alice owns it, bob writes), yard (alice and carol
// write) and wide (everyone writes); a list in each, board and later in
// the main space, devboard in dev, and alice's private own.
func taskMoveWiki(t *testing.T) *Tasks {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", "")+user("carol", "")+user("vera", "role = viewer\n"))
	writeSpace(t, cn, "garden", "members = alice:owns, bob:writes\n")
	writeSpace(t, cn, "yard", "members = alice:writes, carol:writes\n")
	writeSpace(t, cn, "wide", "members = everyone:writes\n")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range []struct{ name, space string }{{"board", ""}, {"later", ""}, {"devboard", "dev"}, {"beds", "garden"}, {"plots", "yard"}, {"commons", "wide"}} {
			if _, err := cn.CreateListOp(ph, access.AsUser("alice"), l.name, false, false, l.space, ""); err != nil {
				t.Fatal(err)
			}
		}
		ownList(t, ph, cn, "alice")
	})
	return cn
}

// taskRecordsByID: every task's record, by its id (search's,
// taskrecords_test.go).
func taskRecordsByID(cn *Tasks) map[string]*TaskRecord {
	out := map[string]*TaskRecord{}
	for _, r := range cn.TaskRecords() {
		out[r.Task.ID] = r
	}
	return out
}

// taskStampsRewrite rewrites the file p in place with old put for new (the
// same length), and sets its mtime back to what it was.
func taskStampsRewrite(t *testing.T, p, old, new string) {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	text := fileText(t, p)
	if !strings.Contains(text, old) || len(old) != len(new) {
		t.Fatalf("%s: no %q in %s", p, old, text)
	}
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(text, old, new)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
}

// taskStampsTitles: the titles of the task records, A-Z by nothing: as
// TaskRecords hands them out, joined.
func taskStampsTitles(cn *Tasks) string {
	var out []string
	for _, r := range cn.TaskRecords() {
		out = append(out, r.Task.Title)
	}
	return strings.Join(out, " ")
}

// taskWrittenContent: a content of alice, bob and carol, with alice's shared
// list team, whose hook Hooks.TaskWritten
// records what each task write tells it, in place of testContent's, which
// tells no one (the wiki's taskWrittenWiki, taskwritten_test.go).
func taskWrittenContent(t *testing.T) (*Tasks, *[]TaskWrite) {
	t.Helper()
	config := ""
	for _, name := range []string{"alice", "bob", "carol"} {
		config += "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	cn, _ := configContent(t, config)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	var got []TaskWrite
	cn.Hooks.TaskWritten = func(w TaskWrite) { got = append(got, w) }
	return cn, &got
}

// teamList: the shared list "team", made when it isn't there.
func teamList(t *testing.T, ph shared.PagesHeld, cn *Tasks, user string) string {
	t.Helper()
	if _, ok := tasksyntax.ResolveList("team", cn.TaskLists(access.AsUser(user))); !ok {
		if _, err := cn.CreateListOp(ph, access.AsUser(user), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "team"
}

// undoHistoryTaskFile: the task file the commit sha of main's store
// changed that holds a task titled title there, as the wiki's rel (main/…).
func undoHistoryTaskFile(t *testing.T, cn *Tasks, sha, title string) string {
	t.Helper()
	for _, rel := range strings.Split(changesLogGit(t, cn, "show", "--name-only", "--format=", sha), "\n") {
		if strings.Contains(changesLogGit(t, cn, "show", sha+":"+rel), title) {
			return "main/" + rel
		}
	}
	t.Fatalf("no task file of %s holds %q", sha, title)
	return ""
}

// usedKnown: what the wiki holds (UsedBytes), the test failed where its
// size can't be told.
func usedKnown(t *testing.T, cn *Tasks, fresh bool) int64 {
	t.Helper()
	n, err := cn.UsedBytes(fresh)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces); the stores read again by them, so each
// user's personal space is a store.
func withGroups(t *testing.T, cn *Tasks, includes map[string][]string, users ...string) {
	t.Helper()
	s := cn.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	if err := cn.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.StartStores(cn.Settings()); err != nil { // a user's own space, which no space's file makes
		t.Fatal(err)
	}
}

// withUsers: the users are these names alone, each an editor, as a
// settings file gives a user with no role; the stores read again by
// them, so each user's personal space is a store.
func withUsers(t *testing.T, cn *Tasks, names ...string) {
	t.Helper()
	cn.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		cn.Settings().Users[n] = &people.User{Name: n, Role: people.RoleEditor}
	}
	if _, err := cn.StartStores(cn.Settings()); err != nil {
		t.Fatal(err)
	}
}

// writePages: pages "# P" at these slugs.
func writePages(t *testing.T, cn *Tasks, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		writeTestPage(t, cn, s+".md")
	}
}

// writeRegistry writes owner's lists.json as written by hand.
func writeRegistry(t *testing.T, cn *Tasks, owner access.Owner, text string) {
	t.Helper()
	if err := os.MkdirAll(cn.TaskFiles.Dir(owner), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cn.TaskFiles.ListsPath(owner), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, storeRel(cn, cn.TaskFiles.ListsPath(owner)))
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up between requests; a space
// with no file before is a store at once (the stores read again).
func writeSpace(t *testing.T, cn *Tasks, name, text string) {
	t.Helper()
	p := cn.StatePath(people.SpaceFilesDir, name)
	_, err := os.Stat(p)
	made := errors.Is(err, os.ErrNotExist)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
	if made { // a space's store, read as a start reads it; a change of its file waits as it would
		if _, err := cn.StartStores(cn.Settings()); err != nil {
			t.Fatal(err)
		}
	}
}

// x1FolderMade: the folder rel (from the wiki's folder) is there: on git
// on disk; on the SQLite store, which keeps no folders, where it holds a
// task registry or task file in it.
func x1FolderMade(cn *Tasks, rel string) bool {
	if store.OpenerInUse() == nil {
		_, err := os.Stat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
		return err == nil
	}
	for _, f := range []string{"lists.json", "tasks.json"} {
		if _, ok := storeRead(cn, rel+"/"+f); ok {
			return true
		}
	}
	return false
}

// x1HeadCommit: the last version's author and subject, a line each, then
// its Task: trailers' values (catchUpCommit of HEAD on git).
func x1HeadCommit(t *testing.T, cn *Tasks) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return catchUpCommit(cn, "HEAD")
	}
	c, err := storeMainHistory(t, cn).Change(context.Background(), storage.Version(storeHead(t, cn)))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(c.Message), "\n")
	out := []string{c.Author, lines[0]}
	for _, l := range lines[1:] {
		if v, ok := strings.CutPrefix(l, "Task: "); ok {
			out = append(out, v)
		}
	}
	return strings.Join(out, "\n")
}

// x1InTheWay: a landing that writes rel fails in the store, its error
// naming the file's path: on git a folder put by hand where the file
// goes; elsewhere the landing's commit failed so (cn.Steps).
func x1InTheWay(t *testing.T, cn *Tasks, rel string) {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if store.OpenerInUse() == nil {
		if err := os.MkdirAll(filepath.Join(path, "in-the-way"), 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == rel }) {
			return errors.New("rename " + path + ": is a directory")
		}
		return nil
	}
}

// x1LandDraft: user's draft of rel with text, landed through the wiki's
// store (a write that places its text and commits it later).
func x1LandDraft(t *testing.T, cn *Tasks, rel, user, text string) {
	t.Helper()
	cn.PageStore()
	if _, err := cn.Land(store.Landing{User: user, Message: "Save " + rel, Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x1LogNames: the last n versions as git log -n --name-only --format=%s
// says them: each one's subject, a blank line, its files a line each.
func x1LogNames(t *testing.T, cn *Tasks, n int) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return storeKeyRels("main", storeGitMain(t, cn, "log", "-"+strconv.Itoa(n), "--name-only", "--format=%s").Stdout)
	}
	var b strings.Builder
	for i, c := range x1Versions(t, cn, "") {
		if i == n {
			break
		}
		subject, _, _ := strings.Cut(c.Message, "\n")
		files := []string{}
		for _, f := range c.Files {
			files = append(files, f.Rel)
		}
		slices.Sort(files)
		b.WriteString(subject + "\n\n" + strings.Join(files, "\n") + "\n")
	}
	return b.String()
}

// x1LookAtTasks: lookAtTasks's d filled from the wiki's store (a store
// other than git's): every task file's tasks, by id, and whose
// _tasks/files/<id>/ holds a file, by id.
func x1LookAtTasks(t *testing.T, cn *Tasks, d taskDisk) {
	t.Helper()
	var rels []string
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		rels = append(rels, e.Rel)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	owners := cn.TaskFiles.EveryOwner()
	for _, rel := range rels {
		if owner, ok := cn.TaskFiles.FileOwner(rel); ok {
			raw, ok := storeRead(cn, rel)
			tasks, parsed := taskmodel.Parse([]byte(raw))
			if !ok || !parsed {
				t.Fatalf("%s: unreadable", rel)
			}
			for _, x := range tasks {
				d.tasks[x.ID] = append(d.tasks[x.ID], heldBy{owner, x})
			}
		}
		for _, o := range owners {
			prefix := strings.TrimPrefix(place.SpaceStores.OwnerFolder(o)+"/"+place.TaskFilesDir+"/", "/")
			if id, ok := strings.CutPrefix(rel, prefix); ok {
				id, _, _ = strings.Cut(id, "/")
				if !slices.Contains(d.files[id], o) {
					d.files[id] = append(d.files[id], o)
				}
			}
		}
	}
}

// x1PageText: the page slug's text as the wiki's store holds it
// (pagefiles.ReadText of its file on git); an error where it can't be
// read.
func x1PageText(cn *Tasks, slug string) (string, error) {
	if store.OpenerInUse() == nil {
		return pagefiles.ReadText(cn.SafePath(slug))
	}
	text, _, err := cn.PageStore().Read(context.Background(), slug)
	return text, err
}

// x1Pending: the files under any of rels (a file or a folder) with text
// not in a version yet (git status --porcelain -- rels; the store's
// unversioned entries elsewhere), a line each.
func x1Pending(t *testing.T, cn *Tasks, rels ...string) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		var b strings.Builder
		for _, rel := range rels {
			key, inner, ok := place.StoreOf(place.SpaceStores, rel)
			if k, _, whole := place.StoreOf(place.SpaceStores, rel+"/x"); !ok && whole && k == rel {
				key, inner, ok = k, ".", true // a store's whole folder
			}
			if !ok {
				t.Fatalf("x1Pending: %q is in no store", rel)
			}
			b.WriteString(storetest.GitIn(t, cn.Store, key, "status", "--porcelain", "--", inner).Stdout)
		}
		return b.String()
	}
	us, err := storeMainHistory(t, cn).Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, u := range us {
		for _, rel := range rels {
			if u.Rel == rel || strings.HasPrefix(u.Rel, rel+"/") {
				b.WriteString(u.Rel + "\n")
			}
		}
	}
	return b.String()
}

// x1RefuseCommit: on a store other than git's, every landing whose
// message starts with prefix refused at its commit (cn.Steps at
// StepCommit), as a git hook refuses it on git, where nothing changes.
func x1RefuseCommit(cn *Tasks, prefix string) {
	if store.OpenerInUse() == nil {
		return
	}
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && strings.HasPrefix(l.Message, prefix) {
			return errors.New("the commit refused")
		}
		return nil
	}
}

// x1Subjects: the subject of each version of the wiki's history, the
// last first, a line each (git log --format=%s).
func x1Subjects(t *testing.T, cn *Tasks) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return storeGitMain(t, cn, "log", "--format=%s").Stdout
	}
	var b strings.Builder
	for _, c := range x1Versions(t, cn, "") {
		subject, _, _ := strings.Cut(c.Message, "\n")
		b.WriteString(subject + "\n")
	}
	return b.String()
}

// x1SubjectsOf: the subject of each version that changed rel, the last
// first (git log --format=%s -- rel, a line each).
func x1SubjectsOf(t *testing.T, cn *Tasks, rel string) []string {
	t.Helper()
	if store.OpenerInUse() == nil {
		key, inner, ok := place.StoreOf(place.SpaceStores, rel)
		if !ok {
			t.Fatalf("x1SubjectsOf: %q is in no store", rel)
		}
		return strings.Split(strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "log", "--format=%s", "--", inner).Stdout), "\n")
	}
	var out []string
	err := storeMainHistory(t, cn).Log(context.Background(), storage.LogAsk{Rel: rel}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		out = append(out, subject)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// x1Under: what is left of the folder at path (absolute): on git the
// folder itself, there at all (its error but "not there" said too); on
// another store the rels its files hold under it. nil: nothing.
func x1Under(t *testing.T, cn *Tasks, path string) []string {
	t.Helper()
	if store.OpenerInUse() == nil {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			return []string{fmt.Sprint(path, ": ", err)}
		}
		return nil
	}
	var left []string
	prefix := storeRel(cn, path) + "/"
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		if strings.HasPrefix(e.Rel, prefix) {
			left = append(left, e.Rel)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return left
}

// x1VersionFiles: the files each version whose message starts with
// prefix changed, the last first (git log --grep, git show --name-only).
func x1VersionFiles(t *testing.T, cn *Tasks, prefix string) [][]string {
	t.Helper()
	var out [][]string
	if store.OpenerInUse() == nil {
		for _, sha := range strings.Fields(storeGitMain(t, cn, "log", "--format=%H", "--grep=^"+prefix).Stdout) {
			out = append(out, strings.Fields(storeKeyRels("main", storeGitMain(t, cn, "show", "--name-only", "--format=", sha).Stdout)))
		}
		return out
	}
	for _, c := range x1Versions(t, cn, prefix) {
		var files []string
		for _, f := range c.Files {
			files = append(files, f.Rel)
		}
		out = append(out, files)
	}
	return out
}

// x3FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store fails as *fail names (x3Failing), users and spaces as config and
// spaces give them (name to its members line).
func x3FailingWiki(t *testing.T, config string, spaces map[string]string) (*Tasks, *string) {
	t.Helper()
	fail := new(string)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return x3Failing{Store: s, fail: fail} })
	configTake(t, cn, config)
	for name, members := range spaces {
		writeSpace(t, cn, name, members)
	}
	return cn, fail
}

// x3Files: the rels the version v changed.
func x3Files(t testing.TB, cn *Tasks, v string) []string {
	t.Helper()
	var rels []string
	for _, f := range x3Version(t, cn, v).Files {
		rels = append(rels, f.Rel)
	}
	return rels
}

// x3Subjects: the first lines of the history's versions, newest first, as
// "author subject".
func x3Subjects(t testing.TB, cn *Tasks) []string {
	t.Helper()
	var out []string
	err := storeMainHistory(t, cn).Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		out = append(out, c.Author+" "+subject)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// x4Failing: a fault failing each op of ops whatever its arg.
func x4Failing(ops ...string) x4Fault {
	return func(op, _ string) error {
		if slices.Contains(ops, op) {
			return errX4Unreadable
		}
		return nil
	}
}

// x4FailingAtRel: a fault failing the "At" reads of rel, any version's.
func x4FailingAtRel(rel string) x4Fault {
	return func(op, arg string) error {
		if op == "At" && strings.HasSuffix(arg, ":"+rel) {
			return errX4Unreadable
		}
		return nil
	}
}

// x4OnSQLite: the SQLite store's opener swapped in for the rest of the
// test (x4WrapStores), each store it opens an x4Store asking *fault (nil:
// none fails); skipped in a build without the tag sqlitestore, git's
// store's case being the disk's tests (of: which). inner: the store under the double opened last and still open,
// to land on beside the wiki's own landings.
func x4OnSQLite(t *testing.T, of string) (fault *x4Fault, inner func() storage.Store) {
	t.Helper()
	fault = new(x4Fault)
	inner = x4WrapStores(t, "the SQLite store's case of "+of+", which is git's", func(s storage.Store) storage.Store {
		return x4Store{Store: s, fault: fault}
	})
	return fault, inner
}

// x4ReadDisk: the file at p on disk (a cache of Zonewiki's own, kept
// beside any store), "" where it isn't there.
func x4ReadDisk(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// x4TaskFileOf: the task file the newest version changed that holds a
// task titled title.
func x4TaskFileOf(t *testing.T, cn *Tasks, title string) string {
	t.Helper()
	for _, rel := range storeHeadFiles(t, cn, "") {
		if text, _ := storeRead(cn, rel); strings.HasSuffix(rel, ".json") && strings.Contains(text, title) {
			return rel
		}
	}
	t.Fatalf("no task file of the newest version holds %q", title)
	return ""
}

// x4Unreadable: a fault failing the files' reads (Files.Stat, Open,
// List, Entries) of each of rels and of what lies under it: rows the
// store can't read through Files (its pages' reads still answer).
func x4Unreadable(rels ...string) x4Fault {
	return func(op, arg string) error {
		if !strings.HasPrefix(op, "Files.") {
			return nil
		}
		for _, rel := range rels {
			if arg == rel || strings.HasPrefix(arg, strings.TrimSuffix(rel, "/")+"/") {
				return errX4Unreadable
			}
		}
		return nil
	}
}

// x5Commit: the subject of the version back versions before the wiki's
// last and the files it changed, in the order of their names (x5Show's).
func x5Commit(t testing.TB, cn *Tasks, back int) (string, []string) {
	t.Helper()
	subject, rest, _ := strings.Cut(strings.TrimSpace(x5Show(t, cn, back)), "\n")
	return subject, strings.Fields(rest)
}

// storeChangeIn: the version back versions before the last of the store
// key's history, with its files (the wiki's rels), on every store.
func storeChangeIn(t testing.TB, cn *Tasks, key storage.StoreKey, back int) storage.Change {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	var cs []storage.Change
	if err := h.Log(context.Background(), storage.LogAsk{In: storage.Whole(), Max: back + 1, Files: true}, func(c storage.Change) bool {
		cs = append(cs, c)
		return true
	}); err != nil || len(cs) <= back {
		t.Fatalf("%s's history, %d back: %d versions, %v", key, back, len(cs), err)
	}
	return cs[back]
}

// x5CommitIn: x5Commit of the store key's history (storeChangeIn): the
// subject of the version back versions before its last and the files it
// changed (the wiki's rels), in the order of their names.
func x5CommitIn(t testing.TB, cn *Tasks, key storage.StoreKey, back int) (string, []string) {
	t.Helper()
	c := storeChangeIn(t, cn, key, back)
	subject, _, _ := strings.Cut(c.Message, "\n")
	var rels []string
	for _, f := range c.Files {
		rels = append(rels, f.Rel)
	}
	slices.Sort(rels)
	return subject, rels
}

// x5Show: the version back versions before the wiki's last as git show
// --name-only --format=%s shows it: its subject, a blank line, the files
// it changed one a line in the order of their names (storeHeadFiles); on
// git that show.
func x5Show(t testing.TB, cn *Tasks, back int) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return storeKeyRels("main", storeGitMain(t, cn, "show", "--name-only", "--format=%s", fmt.Sprintf("HEAD~%d", back)).Stdout)
	}
	v := x5Back(t, cn, back)
	c, err := storeMainHistory(t, cn).Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	subject, _, _ := strings.Cut(c.Message, "\n")
	return subject + "\n\n" + strings.Join(storeHeadFiles(t, cn, v), "\n") + "\n"
}

// x5Untouched: a check that nothing was written since it was made: on
// git no file of the wiki's folder changed (listsContentOnDisk) and HEAD
// stayed; on another store its newest version stayed and nothing is
// held that isn't in it (x5Unversioned: no draft).
func x5Untouched(t *testing.T, cn *Tasks) func() bool {
	t.Helper()
	head := storeHead(t, cn)
	if store.OpenerInUse() == nil {
		before := listsContentOnDisk(t, cn)
		return func() bool { return maps.Equal(listsContentOnDisk(t, cn), before) && storeHead(t, cn) == head }
	}
	return func() bool { return storeHead(t, cn) == head && x5Unversioned(t, cn) == "" }
}

// changesLogGit: git run in cn's wiki as alice (an author's name and
// address Zonewiki writes for her), its output trimmed.
func changesLogGit(t *testing.T, cn *Tasks, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(cn.Cfg.Data, "main")
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@zone", "GIT_COMMITTER_NAME=alice", "GIT_COMMITTER_EMAIL=alice@zone")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// configTake: configContent's settings, text, written into cn and taken;
// the stores read by them (StartStores); the settings file's path.
func configTake(t *testing.T, cn *Tasks, text string) string {
	t.Helper()
	path := cn.ConfigPath()
	if text != "" {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.StartStores(s); err != nil {
		t.Fatal(err)
	}
	return path
}

// errX4Unreadable: what the double fails with.
var errX4Unreadable = errors.New("the store can't read it (a test's double)")

// listsContentOnDisk: what is in the wiki's folder, but git's and Zonewiki's own
// folders, by path.
func listsContentOnDisk(t *testing.T, cn *Tasks) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(cn.Cfg.Data, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".zone") {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			files[path] = fileText(t, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// listsContentTaskFilesText: every owner's task files and registries, to see whether a
// start changed any.
func listsContentTaskFilesText(t *testing.T, cn *Tasks) string {
	t.Helper()
	out := ""
	for _, o := range cn.TaskFiles.EveryOwner() {
		out += fileText(t, cn.TaskFiles.OpenPath(o)) + fileText(t, cn.TaskFiles.ClosedPath(o)) + fileText(t, cn.TaskFiles.ListsPath(o))
	}
	return out
}

// pastContentSelectiveSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path. at, when not nil, is called at each before it is kept. Not for a
// test that runs in parallel.
func pastContentSelectiveSyncs(t *testing.T, at func(path string)) func() []string {
	var mu sync.Mutex
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		path := f.Name()
		if at != nil {
			at(path)
		}
		mu.Lock()
		defer mu.Unlock()
		synced = append(synced, path)
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(synced)
	}
}

// pastContentTaskPastTasks writes a tasks file at rel in cn holding the task id.
func pastContentTaskPastTasks(t *testing.T, cn *Tasks, rel, id string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(p, []*access.Task{{ID: id, Title: "Task " + id, CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
}

func pastContentWriteRel(t *testing.T, cn *Tasks, rel, text string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// storeLandByHand: writes landed in the SQLite store's database through a
// handle of its own, no hook told (wikitest.ByHand's way), as user's
// version with message ("": "By hand"; any name, an upload too, a move by
// From); the version's id ("" for no writes).
func storeLandByHand(t testing.TB, cn *Tasks, user, message string, writes []storage.Write) string {
	t.Helper()
	return storeLandByHandAs(t, cn, user, "", message, writes)
}

// storePage: the file rel as the wiki's store has it ("" where it has
// none).
func storePage(cn *Tasks, rel string) string {
	text, _ := storeRead(cn, rel)
	return text
}

func writeTestPage(t *testing.T, cn *Tasks, rel string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, rel) // and in the store, where it isn't git
}

// writersOnSQLiteAs: writersOnSQLite, each store opened handed out as
// wrap makes it (a test's double around it).
func writersOnSQLiteAs(t *testing.T, wrap func(storage.Store) storage.Store) *Tasks {
	t.Helper()
	x4WrapStores(t, "the SQLite store is in the build with the tag sqlitestore alone", wrap)
	cn := testTasks(t, nil)
	cn.Cfg.Caps = store.OpenerInUse().Caps
	cn.PageStore()
	return cn
}

// writersSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (writers_sqlite_test.go); nil:
// the tests on it are skipped.
var writersSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// x1Versions: the versions of the wiki's history whose message starts
// with prefix, the last first, each with the files it changed.
func x1Versions(t *testing.T, cn *Tasks, prefix string) []storage.Change {
	t.Helper()
	var out []storage.Change
	err := storeMainHistory(t, cn).Log(context.Background(), storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
		if strings.HasPrefix(c.Message, prefix) {
			out = append(out, c)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// x3Failing: a store whose Folders, Names and TextAt of a rel fail while
// set: fail names the method ("Folders", "Names", "TextAt <rel>"; "TextAt" every rel, "Read <slug>" a page's read, "Stat <slug>" a page's stat, "Open <rel>" a file's open, "Deleted texts" a walk of the deleted with their texts).
type x3Failing struct {
	storage.Store
	fail *string
}

func (f x3Failing) Folders(ctx context.Context, under string) ([]string, error) {
	if *f.fail == "Folders" {
		return nil, errX3Failing
	}
	return f.Store.Folders(ctx, under)
}

func (f x3Failing) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if *f.fail == "Names" {
		return errX3Failing
	}
	return f.Store.Names(ctx, in, see)
}

func (f x3Failing) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if *f.fail == "Read "+slug {
		return "", storage.Stamp{}, errX3Failing
	}
	return f.Store.Read(ctx, slug)
}

func (f x3Failing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.fail == "Stat "+slug {
		return storage.PageInfo{}, errX3Failing
	}
	return f.Store.Stat(ctx, slug)
}

func (f x3Failing) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if *f.fail == "TextAt" || *f.fail == "TextAt "+rel {
		return "", errX3Failing
	}
	return f.Store.TextAt(ctx, v, rel)
}

func (f x3Failing) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if *f.fail == "Deleted texts" && ask.Texts {
		return errX3Failing
	}
	return f.Store.Deleted(ctx, ask, see)
}

// Files: the store's files, whose Open of a rel fails while *fail names
// it ("Open <rel>").
func (f x3Failing) Files() storage.Files { return x3FailingFiles{Files: f.Store.Files(), fail: f.fail} }

func (f x3Failing) Close() error { return f.Store.(interface{ Close() error }).Close() }

// x3Version: the version v of the wiki's history, read through its store.
func x3Version(t testing.TB, cn *Tasks, v string) storage.Change {
	t.Helper()
	c, err := storeMainHistory(t, cn).Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// x4Fault: the double's answer to op on arg, in place of the store's: an
// error fails it, nil lets the store answer (the fault may act first, as
// a writer landing meanwhile). op: "Files.Stat", "Files.Open" (arg: the
// rel), "Files.List" (arg: the folder), "Files.Entries" (arg: each of
// the scope's prefixes, the walk failing; then each entry's rel, a failed
// one skipped as an entry the store can't read, storage.Skipped.Files),
// "Unversioned" (arg: the ask's Rel), "At" (TextAt, OpenAt, CopyAt,
// SizeAt, SameAt; arg: "version:rel"), "Log" (arg: the ask's Rel),
// "Change" (arg: the version), "Changes", "Head", "Diff" (arg: the ask's
// FromRel), "Land" (arg: the landing's message).
type x4Fault func(op, arg string) error

// x4Store: a store whose answers *fault may fail.
type x4Store struct {
	storage.Store
	fault *x4Fault
}

func (s x4Store) Files() storage.Files { return x4Files{Files: s.Store.Files(), fault: s.fault} }

func (s x4Store) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if err := x4Ask(s.fault, "Unversioned", ask.Rel); err != nil {
		return nil, err
	}
	return s.Store.Unversioned(ctx, ask)
}

func (s x4Store) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return "", err
	}
	return s.Store.TextAt(ctx, v, rel)
}

func (s x4Store) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return nil, err
	}
	return s.Store.OpenAt(ctx, v, rel)
}

func (s x4Store) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return err
	}
	return s.Store.CopyAt(ctx, v, rel, w)
}

func (s x4Store) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return 0, err
	}
	return s.Store.SizeAt(ctx, v, rel)
}

func (s x4Store) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return false, err
	}
	return s.Store.SameAt(ctx, v, rel)
}

func (s x4Store) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Log", ask.Rel); err != nil {
		return err
	}
	return s.Store.Log(ctx, ask, see)
}

func (s x4Store) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	if err := x4Ask(s.fault, "Change", string(v)); err != nil {
		return storage.Change{}, err
	}
	return s.Store.Change(ctx, v)
}

func (s x4Store) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Changes", ""); err != nil {
		return err
	}
	return s.Store.Changes(ctx, ids, ask, see)
}

func (s x4Store) Head(ctx context.Context) (storage.Version, error) {
	if err := x4Ask(s.fault, "Head", ""); err != nil {
		return "", err
	}
	return s.Store.Head(ctx)
}

func (s x4Store) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	if err := x4Ask(s.fault, "Diff", ask.FromRel); err != nil {
		return "", err
	}
	return s.Store.Diff(ctx, ask)
}

func (s x4Store) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	if err := x4Ask(s.fault, "Land", l.Message); err != nil {
		return storage.Landed{}, err
	}
	return s.Store.Land(ctx, l)
}

// x4WrapStores: the SQLite store's opener (writersSQLiteOpen, set under
// the tag sqlitestore) in store.OpenerInUse() for the rest of the test,
// each store it opens handed out as wrap makes it (a test's double around
// it), closed by the wiki or, when the test ends, by the opener; skipped
// with skip where writersSQLiteOpen is nil (a build without the tag). Not
// parallel: store.OpenerInUse() is the process's, put back after. The one
// swap of the store's opener for a double in tasks' tests (x4OnSQLite,
// writersOnSQLiteAs). inner: the store under the double opened last and
// still open.
func x4WrapStores(t *testing.T, skip string, wrap func(storage.Store) storage.Store) (inner func() storage.Store) {
	t.Helper()
	if writersSQLiteOpen == nil {
		t.Skip(skip)
	}
	before, sqliteOpen := store.OpenerInUse(), writersSQLiteOpen(t)
	var mu sync.Mutex
	var open []storage.Store
	closed := func(s storage.Store) {
		mu.Lock()
		defer mu.Unlock()
		open = slices.DeleteFunc(open, func(o storage.Store) bool { return o == s })
	}
	o := store.Opener{Caps: storage.Caps{History: true}}
	o.Open = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := sqliteOpen(db, rules, sync)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		open = append(open, s)
		return x4Closing{Store: wrap(s), close: func() error {
			closed(s)
			return s.(interface{ Close() error }).Close()
		}}, nil
	}
	store.UseStore(&o)
	t.Cleanup(func() { store.UseStore(before) })
	return func() storage.Store {
		mu.Lock()
		defer mu.Unlock()
		if len(open) == 0 {
			t.Fatal("no store open")
		}
		return open[len(open)-1]
	}
}

// x5Back: the id of the version back versions before the wiki's last,
// following first parents (storeBack; git: rev-parse HEAD~back).
func x5Back(t testing.TB, cn *Tasks, back int) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return strings.TrimSpace(storeGitMain(t, cn, "rev-parse", fmt.Sprintf("HEAD~%d", back)).Stdout)
	}
	return storeBack(t, cn, back)
}

// x5Unversioned: what the wiki holds that its newest version doesn't
// (git: status --porcelain), one a line; "" where nothing is.
func x5Unversioned(t testing.TB, cn *Tasks) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		r := storeGitMain(t, cn, "status", "--porcelain")
		if r.Code != 0 {
			t.Fatalf("git status: %s", r.Stderr)
		}
		return strings.TrimSpace(r.Stdout)
	}
	got, err := storeMainHistory(t, cn).Unversioned(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, u := range got {
		out = append(out, fmt.Sprintf("%c %s", u.How, u.Rel))
	}
	return strings.Join(out, "\n")
}

// errX3Failing: what x3Failing fails with.
var errX3Failing = errors.New("the store can't be read (x3)")

// storeBack: the version back versions before the wiki's last, following
// first parents (back < 0: the first version); the test fails where the
// history holds fewer.
func storeBack(t testing.TB, cn *Tasks, back int) string {
	t.Helper()
	v := storage.Version(storeHead(t, cn))
	for n := 0; n != back; n++ {
		c, err := storeMainHistory(t, cn).Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Parents) == 0 {
			if back < 0 {
				break
			}
			t.Fatalf("no version %d back from the last: %s has no parent", back, v)
		}
		v = c.Parents[0]
	}
	return string(v)
}

// storeLandByHandAs: storeLandByHand with the author's address email, as
// a hand committing as "user <email>" gives it.
func storeLandByHandAs(t testing.TB, cn *Tasks, user, email, message string, writes []storage.Write) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := store.OpenerInUse().Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if len(writes) == 0 {
		return ""
	}
	if message == "" {
		message = "By hand"
	}
	l, err := s.Land(context.Background(), storage.Landing{User: user, Email: email, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return string(l.Version)
}

// x3FailingFiles: x3Failing's files.
type x3FailingFiles struct {
	storage.Files
	fail *string
}

func (f x3FailingFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if *f.fail == "Open "+rel {
		return nil, errX3Failing
	}
	return f.Files.Open(ctx, rel)
}

// x4Ask: the fault's answer to op on arg; nil without a fault.
func x4Ask(fault *x4Fault, op, arg string) error {
	if f := *fault; f != nil {
		return f(op, arg)
	}
	return nil
}

// x4At: arg of an "At" op.
func x4At(v storage.Version, rel string) string { return string(v) + ":" + rel }

// x4Closing: a wrapped store whose Close closes the store under it, once
// noted as closed (x4WrapStores).
type x4Closing struct {
	storage.Store
	close func() error
}

func (c x4Closing) Close() error { return c.close() }

// x4Files: a store's files whose answers *fault may fail.
type x4Files struct {
	storage.Files
	fault *x4Fault
}

func (f x4Files) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.Stat", rel); err != nil {
		return storage.FileInfo{}, err
	}
	return f.Files.Stat(ctx, rel)
}

func (f x4Files) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.List", folder); err != nil {
		return nil, err
	}
	return f.Files.List(ctx, folder)
}

func (f x4Files) Open(ctx context.Context, rel string) (storage.File, error) {
	if err := x4Ask(f.fault, "Files.Open", rel); err != nil {
		return nil, err
	}
	return f.Files.Open(ctx, rel)
}

// Entries: the store's; its error where the fault fails one of the
// scope's prefixes (the walk itself failing), an entry the fault fails
// skipped as the SQLite store skips a row it can't read (Skipped.Files,
// by its rel).
func (f x4Files) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	for _, pre := range in.Prefixes() {
		if err := x4Ask(f.fault, "Files.Entries", pre); err != nil {
			return err
		}
	}
	var skipped storage.Skipped
	err := f.Files.Entries(ctx, in, func(e storage.Entry) bool {
		if err := x4Ask(f.fault, "Files.Entries", e.Rel); err != nil {
			skipped.Entries = append(skipped.Entries, fmt.Sprintf("%s: %v", e.Rel, err))
			skipped.Files = append(skipped.Files, e.Rel)
			return true
		}
		return see(e)
	})
	if err == nil && skipped.Entries != nil {
		return &skipped
	}
	return err
}
