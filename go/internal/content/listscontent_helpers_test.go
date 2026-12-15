package content

// The helpers of the wiki's test files the tests of task lists moved from
// there call, copied with a *Content and the prefix listsContent.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	taskspkg "zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// listsContentChangesSay: the messages of user's Changes, one per line.
func listsContentChangesSay(cn *Content, user string) string {
	var out []string
	for _, e := range must(cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 100)) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

func listsContentRefusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

func listsContentDataFile(t *testing.T, cn *Content, rel string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return string(b), err == nil
}

// listsContentHeadCommit: the newest commit's subject and the files it changed.
func listsContentHeadCommit(t *testing.T, cn *Content) (string, []string) {
	t.Helper()
	r := cn.RunGit("show", "--name-only", "--format=%s", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	var files []string
	for _, l := range lines[1:] {
		if l != "" {
			files = append(files, l)
		}
	}
	slices.Sort(files)
	return lines[0], files
}

func listsContentPlainNameUnderABrokenFile(t *testing.T, how string) {
	{
		cn := testContent(t, map[string]string{"spaces/~/alice/journal/day": "# Day\n\n[[tasks: list=todo]]\n"})
		withUsers(t, cn, "alice", "bob")
		mustList(t, cn, "alice", "todo", true)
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
		alice, day := access.AsUser("alice"), "spaces/~/alice/journal/day"
		if l, ok := cn.ListOnPage("todo", day, cn.TaskLists(alice)); ok {
			t.Errorf("%s: the plain name is %+v", how, l)
		}
		if refs := cn.ListRefsOn(day, cn.TaskLists(alice)); slices.Contains(refs, "todo") {
			t.Errorf("%s: the editor offers %v", how, refs)
		}
		if _, _, _, ok := cn.NewListAt(alice, "errands", day); ok {
			t.Errorf("%s: a plain name makes a list", how)
		}
		if _, err := cn.CreateListOp(alice, "errands", true, false, "journal", ""); err == nil {
			t.Errorf("%s: a list is made in the space", how)
		}
		if _, err := os.Stat(filepath.Join(cn.Cfg.Data, "spaces/~/alice/journal/_tasks")); err == nil {
			t.Errorf("%s: written into the space's folder", how)
		}
		if l, ok := cn.ListOnPage("todo", "spaces/~/alice/note", cn.TaskLists(alice)); !ok || l.Owner != taskmodel.UserOwner("alice") {
			t.Errorf("%s: her own page's plain name: %+v %v", how, l, ok)
		}
	}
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

// listsContentQuestion: the listsContentQuestion err asks, "" for none.
func listsContentQuestion(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Text()
	}
	return ""
}

// listsContentOpsWiki: membersWiki (alice in dev and ops, bob in design, carol in dev
// and disabled, dana an admin in no group, vera a viewer in ops) with
// frank, an editor in no group, and the space garden that alice owns and
// bob writes in, with a page.
func listsContentOpsWiki(t *testing.T) *Content {
	t.Helper()
	cn := membersWiki(t)
	cn.Settings().Users["frank"] = &people.User{Name: "frank"}
	writeSpace(t, cn, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	writeTestPage(t, cn, "spaces/garden/beds.md")
	return cn
}

// listsContentMakeGeneral: the list general of the place owner, as Zonewiki makes it
// for a task that loses its list (no one makes one by hand).
func listsContentMakeGeneral(t *testing.T, cn *Content, owner access.Owner) {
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

// listsContentGeneralNameRefusal: err is generalNameRefused's refusal of the name
// given to a list of owner's place.
func listsContentGeneralNameRefusal(err error, name string, owner access.Owner) bool {
	return listsContentRefusedWith(err, refusal.RefusedInvalid) && err.Error() == taskspkg.MsgListGeneralNotOwner.With(name, tasksyntax.PlaceWords(owner)).String()
}

// listsContentGeneralMoveRefusal: err is generalNameRefused's refusal of a list
// called name brought into owner's place (Who sees…, Make shared…).
func listsContentGeneralMoveRefusal(err error, name string, owner access.Owner) bool {
	return listsContentRefusedWith(err, refusal.RefusedInvalid) && err.Error() == taskspkg.MsgListGeneralMoveNotOwner.With(name, tasksyntax.PlaceWords(owner)).String()
}

// listsContentWriteTasks writes owner's open tasks as a file edited by hand has them.
func listsContentWriteTasks(t *testing.T, cn *Content, owner access.Owner, tasks ...*access.Task) {
	t.Helper()
	if err := taskfiles.Write(cn.TaskFiles.OpenPath(owner), tasks, false); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, storeRel(cn, cn.TaskFiles.OpenPath(owner)))
}

func listsContentOldTask(id, title string, tags ...string) *access.Task {
	return &access.Task{ID: id, Title: title, Tags: tags, CreatedAt: "2026-01-01T10:00:00"}
}

func listsContentRefsOf(lists []tasksyntax.ListInfo) []string {
	out := []string{}
	for _, l := range lists {
		out = append(out, l.Ref)
	}
	return out
}

// listsContentOnDisk: what is in the wiki's folder, but git's and Zonewiki's own
// folders, by path.
func listsContentOnDisk(t *testing.T, cn *Content) map[string]string {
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
func listsContentTaskFilesText(t *testing.T, cn *Content) string {
	t.Helper()
	out := ""
	for _, o := range cn.TaskFiles.EveryOwner() {
		out += fileText(t, cn.TaskFiles.OpenPath(o)) + fileText(t, cn.TaskFiles.ClosedPath(o)) + fileText(t, cn.TaskFiles.ListsPath(o))
	}
	return out
}

// listsContentStartAgain: a second start changes nothing.
func listsContentStartAgain(t *testing.T, cn *Content) {
	t.Helper()
	before := listsContentTaskFilesText(t, cn)
	if err := cn.FileInGeneral(); err != nil {
		t.Fatal(err)
	}
	if after := listsContentTaskFilesText(t, cn); after != before {
		t.Errorf("a second start changed the files:\n%s", after)
	}
}

func listsContentInList(list string, tasks ...*access.Task) []*access.Task {
	for _, t := range tasks {
		t.List = list
	}
	return tasks
}

func listsContentTitles(tasks []*access.Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	sort.Strings(out)
	return out
}

// listsContentUnlistedListsWiki: alice's wiki, the shared list work holding Report
// (#urgent, linking [[notes/a]]) and her own task Own (#urgent too), the
// shared lists folder then set to mode; listable again when the test ends
// (relist).
func listsContentUnlistedListsWiki(t *testing.T, mode os.FileMode) (cn *Content, relist func()) {
	t.Helper()
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	cn = testContent(t, map[string]string{"notes/a": "# A\n"})
	withUsers(t, cn, "alice")
	mustList(t, cn, "alice", "work", false)
	newTestTask(t, cn, "alice", "Report", false, "list", "work", "tags", "urgent", "description", "See [[notes/a]]")
	newTestTask(t, cn, "alice", "Own", true, "tags", "urgent")
	lists := filepath.Join(cn.TaskFiles.Dir(""), taskfiles.ListsDirName)
	if err := os.Chmod(lists, mode); err != nil {
		t.Fatal(err)
	}
	relist = func() {
		if err := os.Chmod(lists, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
	return cn, relist
}

// listsContentTaskFilesOf: TaskFiles.Files of owners, every folder listed.
func listsContentTaskFilesOf(t *testing.T, cn *Content, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := cn.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// listsContentWriteWikiFiles writes each path's text (path, text, path, text …) into
// the wiki, and commits them when message is given.
func listsContentWriteWikiFiles(t *testing.T, cn *Content, message string, files ...string) {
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
			if store.OpenStore != nil { // in the store now: none left on disk, which it takes for a hand's files
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// listsContentGeneralLookalike: a list name that looks like general
// (listNameKey), a full-width one: names are kept in lower case, so
// General is general.
const listsContentGeneralLookalike = "ｇｅｎｅｒａｌ"

// listsContentUnlistedListsModes: a lists folder that can't be listed,
// whether it can be entered or not (as
// TestAWriteStopsWhereAListsFolderCantBeListed).
var listsContentUnlistedListsModes = []os.FileMode{0o000, 0o111, 0o311}

var listsContentJournalOwner = taskmodel.PrivateSpaceOwner("alice", "journal")

func listsContentPtr[T any](v T) *T { return &v }

// listsContentJournalList: alice's private space journal with the list
// name of its own (written past Zonewiki: no door makes one yet), a task
// in it.
func listsContentJournalList(t *testing.T, cn *Content, name string) {
	t.Helper()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: name, Owner: listsContentJournalOwner}}}
	if _, err := pendingListsLanded(cn.TaskFiles, listsContentJournalOwner, reg); err != nil {
		t.Fatal(err)
	}
	listsContentWriteTasks(t, cn, listsContentJournalOwner, &access.Task{ID: "j-" + name, Title: "day", List: name, Owner: listsContentJournalOwner})
}
