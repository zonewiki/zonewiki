package access

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// An id whose task is in a file that can't be read may be a task's: a
// dialog's upload claims no folder under it (ClaimUnsaved), as it claims
// one under an id no task has.
func TestAClaimIsRefusedWhileATaskFileCantBeRead(t *testing.T) {
	accessOnDiskOnly(t, "a task file that can't be read (chmod) only a disk has")
	t.Parallel()
	ac := opsAccess(t)
	alice := AsUser("alice")
	const held, free = "0a1b2c3d-0000-4000-8000-00000000aaaa", "0a1b2c3d-0000-4000-8000-00000000bbbb"
	path := ac.TaskFiles.OpenPath(taskmodel.SpaceOwner("garden"))
	putTestFile(t, ac, strictFindRel(t, ac, path), `[{"id":"`+held+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`)
	modetest.Unreadable(t, path)
	if ac.ClaimUnsaved(alice, held) {
		t.Error("an id claimed while the file of its task can't be read")
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if !ac.ClaimUnsaved(alice, free) {
		t.Error("a free id isn't claimed once the file is read")
	}
	if ac.ClaimUnsaved(alice, held) {
		t.Error("a task's id claimed")
	}
}

// While a task file can't be read, whose an id's files are can't be told
// (the task may be in it, someone else's): no one sees them (SeesTaskCopy),
// not even the dialog's uploader who claimed the id before. A claimed id's
// files are the uploader's in their own space alone, not in one they are in.
func TestATasksFilesAreNoOnesWhileATaskFileCantBeRead(t *testing.T) {
	accessOnDiskOnly(t, "a task file that can't be read (chmod) only a disk has")
	t.Parallel()
	ac := opsAccess(t)
	alice := AsUser("alice")
	const id = "0a1b2c3d-0000-4000-8000-00000000cccc"
	if !ac.ClaimUnsaved(alice, id) {
		t.Fatal("a free id isn't claimed")
	}
	own := taskmodel.UserOwner("alice")
	for _, o := range ac.TaskFiles.EveryOwner() {
		if got := ac.SeesTaskCopy(alice, id, o); got != (o == own) {
			t.Fatalf("alice sees the claimed id's files in %+v: %v", o, got)
		}
	}
	path := ac.TaskFiles.OpenPath(taskmodel.SpaceOwner("garden"))
	putTestFile(t, ac, strictFindRel(t, ac, path), oneTaskJSON)
	modetest.Unreadable(t, path)
	if ac.SeesTaskFiles(alice, id) || ac.SeesTaskCopy(alice, id, own) {
		t.Error("seen by the uploader while a task file can't be read")
	}
	// The uploader is told so of the file that waits, no one of another.
	for who, c := range map[string]struct {
		rel  string
		told bool
	}{
		"alice":              {layouttest.TaskUpload(layouttest.Own("alice"), id, "a.png"), true},
		"alice, not waiting": {layouttest.TaskUpload(layouttest.Own("alice"), "0a1b2c3d-0000-4000-8000-00000000dddd", "a.png"), false},
		"alice, in main":     {layouttest.TaskUpload("main", id, "a.png"), false},
		"bob":                {layouttest.TaskUpload(layouttest.Own("alice"), id, "a.png"), false},
	} {
		name, _, _ := strings.Cut(who, ",")
		if err := ac.TaskFileTold(AsUser(name), c.rel); (err != nil) != c.told {
			t.Errorf("%s: told %v; want an error: %v", who, err, c.told)
		}
	}
}

// A space whose task files can't be read keeps no other space's task from
// its readers: its files are seen by who sees it, also where the space that
// can't be read has a task of the same id, whose files stay no one's: neither
// its members nor the found task's readers reach its folder. An id only the
// unread one has is no one's.
func TestATasksFilesStayItsReadersPastAnUnreadSpace(t *testing.T) {
	ac := opsAccess(t)
	const main, twin, hidden = "0a1b2c3d-0000-4000-8000-0000000000a1", "0a1b2c3d-0000-4000-8000-0000000000a2", "0a1b2c3d-0000-4000-8000-0000000000a3"
	file := func(ids ...string) string {
		var tasks []string
		for _, id := range ids {
			tasks = append(tasks, `{"id":"`+id+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}`)
		}
		return "[" + strings.Join(tasks, ",") + "]"
	}
	garden := ac.TaskFiles.OpenPath(taskmodel.SpaceOwner("garden"))
	putTestFile(t, ac, strictFindRel(t, ac, ac.TaskFiles.OpenPath(taskmodel.SharedOwner())), file(main, twin))
	putTestFile(t, ac, strictFindRel(t, ac, garden), file(twin, hidden))
	frank, bob := AsUser("frank"), AsUser("bob") // bob is in garden
	// who: whose task's files each sees, by the spaces' names.
	check := func(when, id string, who map[string]string) {
		t.Helper()
		for name, want := range who {
			var got []string
			for space, o := range map[string]Owner{"main": taskmodel.SharedOwner(), "garden": taskmodel.SpaceOwner("garden")} {
				if ac.SeesTaskCopy(AsUser(name), id, o) {
					got = append(got, space)
				}
			}
			slices.Sort(got)
			if strings.Join(got, " ") != want || ac.SeesTaskFiles(AsUser(name), id) != (want != "") {
				t.Errorf("%s: %s sees the files of %s of %q, want %q", when, name, id, got, want)
			}
		}
	}
	at := func(space, id string) string { return space + "/_tasks/files/" + id + "/_assets" }
	check("all read", twin, map[string]string{"frank": "main", "bob": "garden main"})
	check("all read", hidden, map[string]string{"frank": "", "bob": "garden"})
	if err := ac.TaskFileTold(frank, at("garden", hidden)+"/a.png"); err != nil {
		t.Errorf("all read, frank, who doesn't see garden: %v", err)
	}
	if err := ac.TaskFileTold(bob, at("garden", hidden)+"/a.png"); err == nil { // seen now: whoever asks was refused it a moment ago
		t.Error("a file bob sees is said to be none of his")
	}
	if !storetest.KeptWhole() {
		modetest.Unreadable(t, garden)
	} else {
		seenStoresDamage(t, ac, strictFindRel(t, ac, garden))
	}
	ac.TaskFiles.ForgetParsed()
	check("garden unread", main, map[string]string{"frank": "main", "bob": "main", "dana": "main"})
	check("garden unread", twin, map[string]string{"frank": "main", "bob": "main"})
	check("garden unread", hidden, map[string]string{"frank": "", "bob": "", "dana": ""})
	for _, u := range []Asker{frank, bob} {
		if ac.CanSeePath(u, at("garden", twin)+"/a.png") {
			t.Errorf("%s sees garden's file of a task that can't be read", u.Name)
		}
		// Only who sees garden's tasks is told that they can't be read.
		if err := ac.TaskFileTold(u, at("garden", hidden)+"/a.png"); (err != nil) != (u.Name == "bob") {
			t.Errorf("%s, of a file of garden's: %v", u.Name, err)
		}
		if err := ac.TaskFileTold(u, at("main", hidden)+"/a.png"); err != nil {
			t.Errorf("%s, of a file left in main: %v", u.Name, err)
		}
	}
	// Nor whose a waiting file is where the uploads' records can't be read.
	putTestFile(t, ac, ".zone/unsaved-files.json", "no records")
	unsavedRestart(ac)
	if err := ac.TaskFileTold(frank, at("main", hidden)+"/a.png"); err == nil {
		t.Error("the uploads' records can't be read, and frank isn't told of a file in main")
	}
}

// Two spaces may each have a task of one id: the files in each space's folder
// are seen by who sees the tasks there, asked now, by the task's place and by
// the path alike, whatever the other has; a space someone isn't in, one that
// has ended, one whose tasks can't be read and one there is none of give
// nobody anything. TaskCopies tells of the seen ones alone, and of what
// can't be read only where it is a space its asker sees.
func TestEachSpacesTaskOfOneIdHasFilesOfItsOwn(t *testing.T) {
	ac := opsAccess(t)
	const id = "0a1b2c3d-0000-4000-8000-0000000000b1"
	owners := map[string]Owner{"dev": taskmodel.SpaceOwner("dev"), "ops": taskmodel.SpaceOwner("ops"), "main": taskmodel.SharedOwner(),
		"~/alice/home": taskmodel.UserOwner("alice"), "nowhere": taskmodel.SpaceOwner("nowhere")}
	space := func(name, text string) {
		t.Helper()
		writeSpaceFile(t, ac, name, text)
		storetest.StartStores(t, ac.Store, ac.Settings())
		ac.TakeSpacesNow()
	}
	const both, bobs = "title = T\nmembers = alice:writes, bob:reads\n", "title = T\nmembers = bob:reads\n"
	space("dev", both)
	space("ops", "title = T\nmembers = alice:writes, frank:writes\n")
	const tasks = `[{"id":"` + id + `","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`
	for _, name := range []string{"dev", "ops"} {
		putTestFile(t, ac, strictFindRel(t, ac, ac.TaskFiles.OpenPath(owners[name])), tasks)
	}
	alice, bob, frank, dana := AsUser("alice"), AsUser("bob"), AsUser("frank"), AsUser("dana")
	type sees struct {
		user Asker
		want string // the spaces whose task's files they see
	}
	// unread: who sees a space whose tasks can't be read.
	check := func(when, unread string, who []sees) {
		t.Helper()
		for _, w := range who {
			user, want := w.user, w.want
			var seen []string
			for _, name := range []string{"dev", "main", "nowhere", "ops", "~/alice/home"} {
				o := owners[name]
				at := ac.SeesTaskCopy(user, id, o)
				if at {
					seen = append(seen, name)
				}
				if got := ac.Sees(place.PlaceOfTask(id, o), user); got != at {
					t.Errorf("%s: %s sees the place in %s: %v, the task's files: %v", when, user.Name, name, got, at)
				}
				if got := ac.CanSeePath(user, name+"/_tasks/files/"+id+"/_assets/a.png"); got != at {
					t.Errorf("%s: %s sees the path in %s: %v, the task's files: %v", when, user.Name, name, got, at)
				}
			}
			if got := strings.Join(seen, " "); got != want {
				t.Errorf("%s: %s sees the files in %q, want %q", when, user.Name, got, want)
			}
			copies, missed := ac.TaskCopies(user, id)
			var names []string
			for _, o := range copies {
				names = append(names, place.OwnerFolder(o))
			}
			if got := strings.Join(names, " "); got != want || missed != (strings.Contains(unread, user.Name)) {
				t.Errorf("%s: %s's tasks of the id are in %q, some unread %v; want %q", when, user.Name, got, missed, want)
			}
		}
	}
	check("both there", "", []sees{{alice, "dev ops"}, {bob, "dev"}, {frank, "ops"}, {dana, ""}, {AsUser("ghost"), ""}, {AsUser(store.Visitor), ""}, {alice.WithSpaces([]string{"ops"}), "ops"}, {alice.WithSpaces(nil), ""}})
	space("dev", bobs)
	check("alice out of dev", "", []sees{{alice, "ops"}, {bob, "dev"}})
	space("dev", both+"ended = true\n")
	check("dev ended", "", []sees{{alice, "ops"}, {bob, ""}})
	space("dev", both)
	putTestFile(t, ac, strictFindRel(t, ac, ac.TaskFiles.OpenPath(owners["dev"])), "{")
	ac.TaskFiles.ForgetParsed()
	check("dev unread", "alice bob", []sees{{alice, "ops"}, {bob, ""}, {frank, "ops"}, {dana, ""}})
	putTestFile(t, ac, strictFindRel(t, ac, ac.TaskFiles.OpenPath(owners["dev"])), "[]")
	check("dev's gone", "", []sees{{alice, "ops"}, {bob, ""}})
}

// strictFindRel: path relative to ac's data folder.
func strictFindRel(t *testing.T, ac *Access, path string) string {
	t.Helper()
	rel, err := filepath.Rel(ac.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

// Whether some space's folder holds files of a task id is read through
// the store: files in the main space's, a made space's or a user's folder
// are there; so is what can't be told, a folder reached through a link
// (the store reads through none) or one it can't look into; nothing is
// there only where nothing is.
func TestATaskFolderAnywhereIsReadThroughTheStore(t *testing.T) {
	t.Parallel()
	const id = "0a1b2c3d-0000-4000-8000-00000000dddd"
	for _, c := range []struct {
		name string
		put  func(t *testing.T, ac *Access)
		want bool
	}{
		{"none", func(*testing.T, *Access) {}, false},
		{"a made space's", func(t *testing.T, ac *Access) {
			putTestFile(t, ac, "garden/_tasks/files/"+id+"/_assets/a.png", "png")
		}, true},
		{"a user's", func(t *testing.T, ac *Access) {
			putTestFile(t, ac, "~/alice/home/_tasks/files/"+id+"/_assets/a.png", "png")
			storetest.StartStores(t, ac.Store, ac.Settings()) // alice's store, its folder made by hand
		}, true},
		{"through a link", func(t *testing.T, ac *Access) {
			accessOnDiskOnly(t, "a task's folder behind a link only a disk has")
			away := t.TempDir()
			mustDo(t, os.MkdirAll(filepath.Join(away, "_assets"), 0o755))
			mustDo(t, os.WriteFile(filepath.Join(away, "_assets", "a.png"), nil, 0o644))
			mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "main/_tasks/files"), 0o755))
			mustDo(t, os.Symlink(away, filepath.Join(ac.Cfg.Data, "main/_tasks/files", id)))
		}, true},
		{"a folder it can't look into", func(t *testing.T, ac *Access) {
			accessOnDiskOnly(t, "a folder that can't be looked into (chmod) only a disk has")
			putTestFile(t, ac, "garden/_tasks/files/other/_assets/a.png", "png")
			modetest.Unreadable(t, filepath.Join(ac.Cfg.Data, "garden/_tasks/files"))
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ac := opsAccess(t)
			c.put(t, ac)
			if got := ac.TaskFolderAnywhere(id); got != c.want {
				t.Errorf("TaskFolderAnywhere = %v", got)
			}
		})
	}
}

// Anything at all under a space's folder of the task id's counts as its
// files, not only what the store serves of _assets: a file beside
// _assets, one in a folder in it, a dot file (an upload's leftover), one
// in a made space's folder, and an inner repository's .git or a .zone,
// which the store never names but says it didn't see; and with it there no one claims the id,
// whose folder the next start would move into the claimer's own.
func TestATaskFolderAnywhereCountsAnythingUnderTheId(t *testing.T) {
	t.Parallel()
	const id = "0a1b2c3d-0000-4000-8000-00000000eeee"
	for _, rel := range []string{
		"main/_tasks/files/" + id + "/notes.txt",
		"main/_tasks/files/" + id + "/_assets/sub/x.png",
		"main/_tasks/files/" + id + "/_assets/.up.png.tmp-1",
		"garden/_tasks/files/" + id + "/notes.txt",
		"main/_tasks/files/" + id + "/inner/.git/HEAD",
		"main/_tasks/files/" + id + "/.zone/x",
	} {
		t.Run(rel, func(t *testing.T) {
			if strings.Contains(rel, "/.git/") || strings.Contains(rel, "/.zone/") {
				accessOnDiskOnly(t, "a file by a name the store's rules refuse only a disk has")
			}
			ac := opsAccess(t)
			putTestFile(t, ac, rel, "kept")
			if !ac.TaskFolderAnywhere(id) {
				t.Errorf("TaskFolderAnywhere = false")
			}
			if ac.ClaimUnsaved(AsUser("alice"), id) {
				t.Errorf("ClaimUnsaved = true")
			}
		})
	}
}

// strictFindLeaving: files whose first walk begins once before is done
// and ends before after is.
type strictFindLeaving struct {
	storage.Files
	before, after func()
	walked        bool
}

func (f *strictFindLeaving) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	if f.walked {
		return f.Files.Entries(ctx, in, see)
	}
	f.walked = true
	f.before()
	defer f.after()
	return f.Files.Entries(ctx, in, see)
}

// A space whose store leaves the wiki while its folder is asked for a
// task id's files counts as holding them, also where it is back at the
// end: never "nothing there", by which the id could be claimed.
func TestATaskFolderIsAnywhereWhereItsStoreLeaves(t *testing.T) {
	accessOnDiskOnly(t, "a store of its own for each space")
	t.Parallel()
	const id = "0a1b2c3d-0000-4000-8000-00000000ffff"
	for _, back := range []bool{false, true} {
		ac := opsAccess(t)
		putTestFile(t, ac, "garden/_tasks/files/"+id+"/_assets/a.png", "png")
		scan := func(listed bool) {
			t.Helper()
			storetest.StartStores(t, ac.Store, ac.Settings())
			if got := slices.Contains(ac.HistoryKeys(), "garden"); got != listed {
				t.Fatalf("garden among the stores: %v, want %v", got, listed)
			}
		}
		files := &strictFindLeaving{Files: ac.FileStore(), before: func() {
			mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "garden")))
			ac.TakeSpacesNow()
			scan(false)
		}, after: func() {
			if back {
				writeSpaceFile(t, ac, "garden", "title = The garden\nmembers = alice:owns\n")
				scan(true)
			}
		}}
		if held, err := ac.taskFolderHolds(files, id); !held && err == nil || !files.walked {
			t.Errorf("the store gone while asked, back again %v: the id's folder is nowhere (walked %v)", back, files.walked)
		}
	}
}

// unsavedOf: UnsavedBy, whose records can be read.
func unsavedOf(ac *Access, id string) string {
	by, _ := ac.UnsavedBy(id)
	return by
}

// unsavedRestart: the claims forgotten but for their file, as a start finds
// them.
func unsavedRestart(ac *Access) {
	ac.UnsavedFiles.Lock()
	defer ac.UnsavedFiles.Unlock()
	ac.UnsavedFiles.by, ac.UnsavedFiles.free = nil, nil
}

// The claims an earlier run left: one whose id a task has ends at the start
// (Zonewiki stopped between the task's landing and the claim's end), also
// while another space can't be read; one of an id no task has is known to
// be free once every task was read. While one can't be, it is still its
// uploader's folder, and no proof that the id is free.
func TestTheStartEndsTheClaimsOfIdsTasksHave(t *testing.T) {
	ac := opsAccess(t)
	alice := AsUser("alice")
	const had, free, hidden = "0a1b2c3d-0000-4000-8000-0000000000b1", "0a1b2c3d-0000-4000-8000-0000000000b2", "0a1b2c3d-0000-4000-8000-0000000000b3"
	task := func(id string) string {
		return `[{"id":"` + id + `","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`
	}
	for _, id := range []string{had, free, hidden} {
		if !ac.ClaimUnsaved(alice, id) || !ac.OwnUnsaved(alice, id) || ac.OwnUnsaved(AsUser("bob"), id) {
			t.Fatalf("%s isn't alice's claim", id)
		}
	}
	start := func() {
		unsavedRestart(ac)
		ac.TaskFiles.ForgetParsed()
		if ac.OwnUnsaved(alice, free) {
			t.Error("a claim read from the file alone proves its id free")
		}
		ac.TaskFiles.Lock()
		ac.KeepUnsaved()
		ac.TaskFiles.Unlock()
	}
	garden := strictFindRel(t, ac, ac.TaskFiles.OpenPath(taskmodel.SpaceOwner("garden")))
	start()
	if !ac.OwnUnsaved(alice, free) {
		t.Error("a claim no task has the id of isn't kept by a start that read every task")
	}
	putTestFile(t, ac, strictFindRel(t, ac, ac.TaskFiles.OpenPath(taskmodel.SharedOwner())), task(had))
	putTestFile(t, ac, garden, task(hidden))
	if !storetest.KeptWhole() {
		modetest.Unreadable(t, filepath.Join(ac.Cfg.Data, garden))
	} else {
		seenStoresDamage(t, ac, garden)
	}
	start()
	for id, by := range map[string]string{had: "", free: "alice", hidden: "alice"} {
		if got, _ := ac.UnsavedBy(id); got != by || ac.OwnUnsaved(alice, id) {
			t.Errorf("%s, garden unread: claimed by %q, want %q; proof %v", id, got, by, ac.OwnUnsaved(alice, id))
		}
	}
}

// A claim whose end can't be written has ended all the same: nobody's
// while Zonewiki runs, and no proof after a start.
func TestAClaimEndsThoughItsFileCantBeWritten(t *testing.T) {
	ac := opsAccess(t)
	alice := AsUser("alice")
	const id = "0a1b2c3d-0000-4000-8000-0000000000c1"
	if !ac.ClaimUnsaved(alice, id) {
		t.Fatal("no claim")
	}
	path := ac.StatePath("unsaved-files.json")
	kept, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mustDo(t, os.Remove(path))
	mustDo(t, os.MkdirAll(filepath.Join(path, "x"), 0o755)) // no rename goes over it
	ac.DropUnsaved(map[string]bool{id: true})
	if unsavedOf(ac, id) != "" || ac.OwnUnsaved(alice, id) {
		t.Error("the claim still stands")
	}
	mustDo(t, os.RemoveAll(path))
	mustDo(t, os.WriteFile(path, kept, 0o600))
	unsavedRestart(ac)
	if unsavedOf(ac, id) != "alice" || ac.OwnUnsaved(alice, id) {
		t.Errorf("after a start, the file as it was: by %q, proof %v", unsavedOf(ac, id), ac.OwnUnsaved(alice, id))
	}
}

// A task of the id landed while its claim is made ends it: the tasks are
// asked again once the claim is kept.
func TestAClaimMadeWhileItsTaskLandsIsNone(t *testing.T) {
	ac := opsAccess(t)
	const id = "0a1b2c3d-0000-4000-8000-0000000000c2"
	users, landed := ac.TaskFiles.Users, false
	ac.TaskFiles.Users = func() []string {
		if raw, _ := os.ReadFile(ac.StatePath("unsaved-files.json")); !landed && strings.Contains(string(raw), id) {
			landed = true
			putTestFile(t, ac, strictFindRel(t, ac, ac.TaskFiles.OpenPath(taskmodel.SharedOwner())), `[{"id":"`+id+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`)
		}
		return users()
	}
	if ac.ClaimUnsaved(AsUser("alice"), id) || !landed || unsavedOf(ac, id) != "" {
		t.Errorf("claimed by %q, landed %v", unsavedOf(ac, id), landed)
	}
}

// Why a space's task folders can't be listed is logged once, not at every
// opening of a task's file, and again after they could be.
func TestAnUnlistedTaskFolderIsLoggedOnce(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed and then can (chmod) only a disk has")
	ac := opsAccess(t)
	lists := filepath.Join(ac.Cfg.Data, "garden", "_tasks", "lists")
	mustDo(t, os.MkdirAll(lists, 0o755))
	ask := func() int {
		return strings.Count(plaintest.StderrOf(t, func() {
			for range 3 {
				ac.SeesTaskFiles(AsUser("frank"), "0a1b2c3d-0000-4000-8000-0000000000c3")
			}
		}), "task files:")
	}
	modetest.Unreadable(t, lists)
	first, second := ask(), ask()
	mustDo(t, os.Chmod(lists, 0o755))
	whole := ask()
	mustDo(t, os.Chmod(lists, 0))
	if again := ask(); first != 1 || second != 0 || whole != 0 || again != 1 {
		t.Errorf("logged %d, then %d, listed %d, unlisted again %d; want 1, 0, 0, 1", first, second, whole, again)
	}
}

// The claims' file broken: whose an id's folder is can't be told, so no one
// is let in, not as the main space's either, no claim is made and nothing
// is written over it; the log has it once. Mended, the claims hold again.
func TestBrokenClaimsFreeNothingOnSQLiteToo(t *testing.T) {
	ac := opsAccess(t)
	alice := AsUser("alice")
	const id, other = "0a1b2c3d-0000-4000-8000-0000000000f1", "0a1b2c3d-0000-4000-8000-0000000000f2"
	if !ac.ClaimUnsaved(alice, id) {
		t.Fatal("no claim")
	}
	path := ac.StatePath("unsaved-files.json")
	kept, err := os.ReadFile(path)
	mustDo(t, err)
	const broken = "{\"0a1b"
	mustDo(t, os.WriteFile(path, []byte(broken), 0o600))
	unsavedRestart(ac)
	said := plaintest.StderrOf(t, func() {
		for range 2 {
			if _, err := ac.UnsavedBy(id); err == nil {
				t.Error("no claims, not that they can't be read")
			}
			if ac.SeesTaskFiles(alice, id) || ac.SeesTaskCopy(alice, id, taskmodel.UserOwner("alice")) || ac.OwnUnsaved(alice, id) || ac.ClaimUnsaved(AsUser("bob"), id) || ac.ClaimUnsaved(alice, other) {
				t.Error("an id let in or claimed past claims that can't be read")
			}
			ac.DropUnsaved(map[string]bool{other: true})
		}
	})
	if n := strings.Count(said, "unsaved-files.json"); n != 1 {
		t.Errorf("logged %d times: %s", n, said)
	}
	if now, _ := os.ReadFile(path); string(now) != broken {
		t.Errorf("written over: %s", now)
	}
	mustDo(t, os.WriteFile(path, kept, 0o600))
	if unsavedOf(ac, id) != "alice" || !ac.SeesTaskFiles(alice, id) || !ac.ClaimUnsaved(alice, other) {
		t.Error("the claims don't hold again once mended")
	}
}
