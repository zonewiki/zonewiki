package tasks

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// idsUnreadCases: what of dev's tasks can't be read: a folder of them, or
// one file alone (text by hand; a link or a folder in its place, on a disk
// only). Each answers how it is mended.
var idsUnreadCases = map[string]struct {
	folder, disk bool
	shut         func(t *testing.T, cn *Tasks, file string, fault *storetest.Fault) (mend func())
}{
	"the folder": {folder: true, shut: func(t *testing.T, cn *Tasks, file string, fault *storetest.Fault) func() {
		dir := filepath.Dir(filepath.Dir(filepath.Dir(file)))
		if fault != nil {
			*fault = storetest.FailUnreadable(accesstest.Rel(cn.Access, dir))
			return func() { *fault = nil }
		}
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		mend := func() { _ = os.Chmod(dir, 0o755) }
		t.Cleanup(mend)
		return mend
	}},
	"no tasks in the file": {shut: func(t *testing.T, cn *Tasks, file string, _ *storetest.Fault) func() {
		return idsUnreadPut(t, cn, file, func() { accesstest.PutFile(t, cn.Access, accesstest.Rel(cn.Access, file), []byte("{not tasks")) })
	}},
	"a link": {disk: true, shut: func(t *testing.T, cn *Tasks, file string, _ *storetest.Fault) func() {
		return idsUnreadPut(t, cn, file, func() {
			if err := os.Symlink("elsewhere.json", file); err != nil {
				t.Fatal(err)
			}
		})
	}},
	"a folder": {disk: true, shut: func(t *testing.T, cn *Tasks, file string, _ *storetest.Fault) func() {
		return idsUnreadPut(t, cn, file, func() {
			if err := os.Mkdir(file, 0o777); err != nil {
				t.Fatal(err)
			}
		})
	}},
}

// idsUnreadPut: the task file taken away and put's work in its place; the
// answer puts back what it had. Nothing to take away on SQLite, where
// accesstest.PutFile writes over what is there.
func idsUnreadPut(t *testing.T, cn *Tasks, file string, put func()) (mend func()) {
	t.Helper()
	was := idsUnreadText(t, cn, file)
	if !storetest.KeptWhole() {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	put()
	return func() {
		if !storetest.KeptWhole() {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}
		accesstest.PutFile(t, cn.Access, accesstest.Rel(cn.Access, file), was)
	}
}

// While dev's tasks, or one file of them, can't be read, who doesn't see
// dev gets the healthy wiki's answers: an id no task has is gone, dev's
// task in neither answer, after an open move elsewhere too. For who sees
// dev no id is gone. A folder names dev unread, a file nobody; the key
// changes once each way. After a start nothing is known, so nothing is gone
// to anyone.
func TestAnIdIsGoneToWhoSeesNothingUnreadOnSQLiteToo(t *testing.T) {
	for name, c := range idsUnreadCases {
		for _, archived := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, an archive %v", name, archived), func(t *testing.T) {
				var fault *storetest.Fault
				if writersSQLiteOpen != nil { // the build with that store
					if c.disk {
						t.Skip("only a disk holds it")
					}
					fault, _ = storetest.OnSQLite(t, writersSQLiteOpen, "")
				}
				cn := testTasks(t, nil)
				accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev")
				ph := sharedtest.HoldPages(t, cn)
				mine := newTestTask(t, ph, cn, "alice", "Own", true).ID
				devs := newTestTask(t, ph, cn, "bob", "Dev's", false, "list", "dev/general").ID
				file := cn.TaskFiles.PathIn(taskmodel.SpaceOwner("dev"), "general", "tasks.json")
				if archived {
					devs = "a1"
					file = cn.TaskFiles.PathIn(taskmodel.SpaceOwner("dev"), "general", "closed-2025-01.json")
					storeTasksByHand(t, cn, file, &access.Task{ID: devs, Title: "Archived", List: "dev/general", CreatedAt: "2025-01-01T10:00:00", ClosedAt: "2025-01-10T10:00:00"})
				}
				const none = "0a1b2c3d-0000-4000-8000-0000000000e1"
				ids := map[string]bool{mine: true, devs: true, none: true}
				asked := func(who string) string {
					seen, gone := cn.TasksOfIDs(access.AsUser(who), ids)
					return fmt.Sprint("mine ", seen[mine] != nil, ", dev's ", seen[devs] != nil, " ", gone[devs], ", none gone ", gone[none], ", ", len(gone))
				}
				alices, bobs := asked("alice"), asked("bob")
				if alices != "mine true, dev's false false, none gone true, 1" || bobs != "mine false, dev's true false, none gone true, 1" {
					t.Fatalf("all read: alice %s; bob %s", alices, bobs)
				}
				key, _ := cn.TasksMtimes()
				mend := c.shut(t, cn, file, fault)
				check := func(when string) {
					t.Helper()
					if got := asked("alice"); got != alices {
						t.Errorf("alice, %s: %s; want as before: %s", when, got, alices)
					}
					if got := asked("bob"); got != "mine false, dev's false false, none gone false, 0" {
						t.Errorf("bob, %s: %s; want nothing gone", when, got)
					}
					if a, b := cn.SeesUnreadTasks(access.AsUser("alice")), cn.SeesUnreadTasks(access.AsUser("bob")); a || !b {
						t.Errorf("%s: alice sees unread tasks %v, bob %v; want bob alone", when, a, b)
					}
				}
				check("dev unread")
				a, unread := cn.TasksMtimes()
				b, _ := cn.TasksMtimes()
				if a != b || a == key || (len(unread) == 1 && unread[0] == taskmodel.SpaceOwner("dev")) != c.folder || len(unread) > 1 {
					t.Errorf("one key %v, another than before %v, unread %v", a == b, a != key, unread)
				}
				if _, _, whole := cn.TaskRecords(); whole {
					t.Error("said to be all the tasks")
				}
				cn.TaskRecs.Mu.Lock()
				cn.TaskRecs.moves += "another"
				cn.TaskRecs.Mu.Unlock()
				check("every file's records made anew")
				mend()
				if got := asked("alice") + asked("bob"); got != alices+bobs {
					t.Errorf("mended: %s; want %s", got, alices+bobs)
				}
				if cn.SeesUnreadTasks(access.AsUser("bob")) {
					t.Error("mended: bob still sees unread tasks")
				}
				c.shut(t, cn, file, fault)
				cn.TaskRecs.Mu.Lock()
				cn.TaskRecs.Done, cn.TaskRecs.Files = false, nil
				cn.TaskRecs.Mu.Unlock()
				if name == "a folder" {
					return // in no listing, and nothing kept says it was a file
				}
				for range 2 { // the second time after a write elsewhere, which has every file looked at again
					if got := asked("alice"); got != "mine true, dev's false false, none gone false, 0" {
						t.Errorf("alice, after a start: %s; want nothing gone", got)
					}
					newTestTask(t, ph, cn, "alice", "Elsewhere", false, "list", "general")
				}
			})
		}
	}
}

// A walk made before a list's first task was, taken up after another look met
// its file: the file isn't broken. Its records are kept, so its task isn't
// taken for gone.
func TestAFileMadeSinceTheWalkIsNotBrokenOnSQLiteToo(t *testing.T) {
	if writersSQLiteOpen != nil {
		storetest.OnSQLite(t, writersSQLiteOpen, "")
	}
	cn := testTasks(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev")
	ph := sharedtest.HoldPages(t, cn)
	older := cn.walkTasks()
	made := newTestTask(t, ph, cn, "bob", "New", false, "list", "dev/general").ID
	cn.TaskRecords()
	files, broken := map[string]*taskDocFile{}, map[string]access.Owner{}
	kept := cn.keepUnread(older, files, broken)
	if len(kept) != 1 || kept[0].task.ID != made || len(files) != 1 || len(broken) != 0 {
		t.Errorf("kept %d of %d files, broken %v; want the new task's, none broken", len(kept), len(files), broken)
	}
	cn.TaskRecs.read.kept = kept
	if _, _, whole := cn.TaskRecords(); whole {
		t.Error("said to be all the tasks")
	}
}

// Two broken files of one owner are both logged, each by its path and once,
// and again once one was mended in between.
func TestEachBrokenTaskFileIsLoggedOnceOnSQLiteToo(t *testing.T) {
	if writersSQLiteOpen != nil {
		storetest.OnSQLite(t, writersSQLiteOpen, "")
	}
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	ph := sharedtest.HoldPages(t, cn)
	open := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "general", "tasks.json")
	newTestTask(t, ph, cn, "alice", "Paint", false, "list", "general")
	was := idsUnreadText(t, cn, open)
	archive := filepath.Join(filepath.Dir(open), "closed-2025-01.json")
	broken := []byte("{not tasks")
	accesstest.PutFile(t, cn.Access, accesstest.Rel(cn.Access, archive), broken)
	accesstest.PutFile(t, cn.Access, accesstest.Rel(cn.Access, open), broken)
	look := func() string {
		return plaintest.StderrOf(t, func() {
			for range 3 {
				cn.TaskRecords()
			}
		})
	}
	said := look()
	for _, file := range []string{open, archive} {
		if n := strings.Count(said, file+" can't be read"); n != 1 {
			t.Errorf("%s logged %d times:\n%s", file, n, said)
		}
	}
	accesstest.PutFile(t, cn.Access, accesstest.Rel(cn.Access, open), was)
	if said := look(); strings.Contains(said, "can't be read") {
		t.Errorf("logged again:\n%s", said)
	}
	accesstest.PutFile(t, cn.Access, accesstest.Rel(cn.Access, open), broken)
	if said := look(); strings.Count(said, "can't be read") != 1 {
		t.Errorf("broken again, want it logged once:\n%s", said)
	}
}

// idsUnreadText: the task file as the wiki's store has it.
func idsUnreadText(t *testing.T, cn *Tasks, file string) []byte {
	t.Helper()
	f, err := cn.FileStore().Open(t.Context(), accesstest.Rel(cn.Access, file))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A new task sent with an id that has files, while whose they are can't be
// told (the claims' file is broken), gets the server's id: neither those
// files nor a refusal for good.
func TestANewTaskPastBrokenClaimsOnSQLiteToo(t *testing.T) {
	cn := testTasks(t, nil)
	accesstest.Users(t, cn.Access, "alice", "bob")
	const id = "0a1b2c3d-0000-4000-8000-0000000000e2"
	accesstest.PutFile(t, cn.Access, "main/_tasks/files/"+id+"/a.txt", []byte("x"))
	path := cn.StatePath("unsaved-files.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "Water")
	data.Set("id", id)
	made, err := cn.CreateTask(access.AsUser("alice"), data, commitwords.TaskCreated.Say())
	if err != nil || made.ID == id || made.ID == "" {
		t.Errorf("made %v, %v; want under another id", made, err)
	}
}
