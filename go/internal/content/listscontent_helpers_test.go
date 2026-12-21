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
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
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
	// Landed, not put on disk: garden's first write makes its store.
	storeLand(t, cn, "", "Pages", map[string]string{layouttest.Space("garden", "beds.md"): "# P\n"})
	return cn
}

// listsContentWriteTasks writes owner's open tasks as a file edited by hand has them.
func listsContentWriteTasks(t *testing.T, cn *Content, owner access.Owner, tasks ...*access.Task) {
	t.Helper()
	if err := taskfiles.Write(cn.TaskFiles.OpenPath(owner), tasks, false); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, storeRel(cn, cn.TaskFiles.OpenPath(owner)))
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
	withUsers(t, cn, "alice")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		mustList(t, ph, cn, "alice", "work", false)
		newTestTask(t, ph, cn, "alice", "Report", false, "list", "work", "tags", "urgent", "description", "See [[main/notes/a]]")
		newTestTask(t, ph, cn, "alice", "Own", true, "tags", "urgent")
	})
	lists := filepath.Join(cn.TaskFiles.Dir(taskmodel.SharedOwner()), taskfiles.ListsDirName)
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
			if store.OpenerInUse() != nil { // in the store now: none left on disk, which it takes for a hand's files
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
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
	if _, err := pendingListsLanded(cn.TaskFiles, listsContentJournalOwner, reg); err != nil {
		t.Fatal(err)
	}
	listsContentWriteTasks(t, cn, listsContentJournalOwner, &access.Task{ID: "j-" + name, Title: "day", List: name, Owner: listsContentJournalOwner})
}

// listsContentStoreHead: the id of the last version of the store key; on
// another store, whose one history holds every space, the last that
// changed a file of key's.
func listsContentStoreHead(t *testing.T, cn *Content, key string) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return storetest.HeadSHA(t, cn.Store, key)
	}
	for _, c := range x1Versions(t, cn, "") {
		for _, f := range c.Files {
			if k, _, ok := place.StoreOf(cn.Layout(), f.Rel); ok && k == key {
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
	if store.OpenerInUse() == nil {
		return storetest.GitIn(t, cn.Store, key, "log", "-"+strconv.Itoa(n), "--name-only", "--format=%s").Stdout
	}
	var b strings.Builder
	for _, c := range x1Versions(t, cn, "") {
		var files []string
		for _, f := range c.Files {
			if k, inner, ok := place.StoreOf(cn.Layout(), f.Rel); ok && k == key {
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
