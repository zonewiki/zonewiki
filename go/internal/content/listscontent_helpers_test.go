package content

// The helpers of the wiki's test files the tests of task lists moved from
// there call, copied with a *Content and the prefix listsContent.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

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
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	accesstest.Land(t, cn.Access, "", "Pages", map[string]string{layouttest.Space("garden", "beds.md"): "# P\n"})
	return cn
}

// listsContentWriteTasks writes owner's open tasks as a file edited by hand has them.
func listsContentWriteTasks(t *testing.T, cn *Content, owner access.Owner, tasks ...*access.Task) {
	t.Helper()
	if err := taskfiles.Write(cn.TaskFiles.OpenPath(owner), tasks, false); err != nil {
		t.Fatal(err)
	}
	accesstest.Mirror(t, cn.Access, accesstest.Rel(cn.Access, cn.TaskFiles.OpenPath(owner)))
}

func listsContentRefsOf(lists []tasksyntax.ListInfo) []string {
	out := []string{}
	for _, l := range lists {
		out = append(out, l.Ref)
	}
	return out
}

// listsContentUnlistedListsWiki: alice's wiki, the shared list work holding Report
// (#urgent, linking [[main/notes/a]]) and her own task Own (#urgent too), the
// shared lists folder then set to mode; listable again when the test ends
// (relist).
func listsContentUnlistedListsWiki(t *testing.T, mode os.FileMode) (cn *Content, relist func()) {
	t.Helper()
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	cn = testContent(t, map[string]string{"main/notes/a": "# A\n"})
	accesstest.Users(t, cn.Access, "alice")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		mustList(t, ph, cn, "alice", "work", false)
		newTestTask(t, ph, cn, "alice", "Report", false, "list", "work", "tags", "urgent", "description", "See [[main/notes/a]]")
		newTestTask(t, ph, cn, "alice", "Own", true, "tags", "urgent")
	})
	return cn, listsContentUnlisted(t, cn, taskmodel.SharedOwner(), mode)
}

// listsContentUnlisted: the lists folder of owner's tasks set to mode;
// listable again after relist, and when the test ends.
func listsContentUnlisted(t *testing.T, cn *Content, owner access.Owner, mode os.FileMode) (relist func()) {
	t.Helper()
	lists := filepath.Join(cn.TaskFiles.Dir(owner), taskfiles.ListsDirName)
	if err := os.Chmod(lists, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lists, 0o755) })
	return func() {
		t.Helper()
		if err := os.Chmod(lists, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// listsContentUnlistedListsModes: a lists folder that can't be listed,
// whether it can be entered or not (as
// TestAWriteStopsWhereAListsFolderCantBeListed).
var listsContentUnlistedListsModes = []os.FileMode{0o000, 0o111, 0o311}

var listsContentJournalOwner = taskmodel.PrivateSpaceOwner("alice", "journal")

// listsContentJournalList: alice's private space journal with the list
// name of its own (written past Zonewiki: no door makes one yet), a task
// in it.
func listsContentJournalList(t *testing.T, cn *Content, name string) {
	t.Helper()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: name, Owner: listsContentJournalOwner}}}
	if _, err := storetest.PendingListsLanded(cn.TaskFiles, listsContentJournalOwner, reg); err != nil {
		t.Fatal(err)
	}
	listsContentWriteTasks(t, cn, listsContentJournalOwner, &access.Task{ID: "j-" + name, Title: "day", List: name, Owner: listsContentJournalOwner})
}

// listsContentStoreHead: the id of the last version of the store key; on
// another store, whose one history holds every space, the last that
// changed a file of key's.
func listsContentStoreHead(t *testing.T, cn *Content, key string) string {
	t.Helper()
	if !storetest.KeptWhole() {
		return storetest.HeadSHA(t, cn.Store, key)
	}
	for _, c := range accesstest.VersionsSaying(t, cn.Access, "") {
		for _, f := range c.Files {
			if k, _, ok := place.StoreOf(f.Rel); ok && k == key {
				return string(c.ID)
			}
		}
	}
	t.Fatalf("no version changed a file of %s", key)
	return ""
}

// listsContentStoreLog: the last n versions of the store key ("main",
// "dev", "~/alice/home"), each its subject, a blank line and the names
// it changed inside the store, one per line, as git log --name-only
// --format=%s gives them in the store's repository; on another store the
// wiki's versions whose files are that store's.
func listsContentStoreLog(t *testing.T, cn *Content, key string, n int) string {
	t.Helper()
	if !storetest.KeptWhole() {
		return storetest.GitIn(t, cn.Store, key, "log", "-"+strconv.Itoa(n), "--name-only", "--format=%s").Stdout
	}
	var b strings.Builder
	for _, c := range accesstest.VersionsSaying(t, cn.Access, "") {
		var files []string
		for _, f := range c.Files {
			if k, inner, ok := place.StoreOf(f.Rel); ok && k == key {
				files = append(files, inner)
			}
		}
		if len(files) == 0 {
			continue
		}
		if n--; n < 0 {
			break
		}
		slices.Sort(files)
		subject, _, _ := strings.Cut(c.Message, "\n")
		b.WriteString(subject + "\n\n" + strings.Join(files, "\n") + "\n")
	}
	return b.String()
}
