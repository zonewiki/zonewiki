package content

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
)

// deletedB6Gone: a page rel (alice's commit, its text text) committed and
// then deleted; the deleting commit.
func deletedB6Gone(t *testing.T, cn *Content, rel, text string) string {
	t.Helper()
	if store.OpenStore != nil { // the SQLite store: landed through it, an upload by hand (no Write takes one)
		if strings.Contains("/"+rel, "/_assets/") {
			storeByHand(t, cn, rel, &text)
			storeByHand(t, cn, rel, nil)
			return storeHead(t, cn)
		}
		storeLand(t, cn, "alice", "Create "+rel, map[string]string{rel: text})
		return storeLand(t, cn, "alice", "Delete "+rel, map[string]*string{rel: nil})
	}
	path := commitPage(t, cn, rel, "alice", "Create "+rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { // not there where commitPage landed in the store alone
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := storeCommit(t, cn, "alice", "Save "+rel, path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := storeCommit(t, cn, "alice", "Delete "+rel, path); err != nil {
		t.Fatal(err)
	}
	return storeHead(t, cn)
}

// deletedB6Slugs: the slugs Deleted Pages lists.
func deletedB6Slugs(cn *Content) []string {
	out := []string{}
	for _, p := range cn.ListDeletedPages() {
		out = append(out, p.Slug)
	}
	return out
}

// A failed read of the history lists no deleted page, and keeps nothing:
// the next look reads what was new since the last good one, a deletion
// made while git failed too.
func TestDeletedPagesListNoneWhileTheHistoryFails(t *testing.T) {
	storeOnDiskOnly(t, "git failing")
	cn := lastCommitsWiki(t)
	deletedB6Gone(t, cn, "one.md", "# One\n")
	if got := deletedB6Slugs(cn); !reflect.DeepEqual(got, []string{"one"}) {
		t.Fatalf("first look: %q", got)
	}
	deletedB6Gone(t, cn, "two.md", "# Two\n")
	for _, fails := range []string{"--diff-filter=DR", "HEAD^{commit}"} {
		t.Run(fails, func(t *testing.T) {
			failingGit(t, fails)
			if got := deletedB6Slugs(cn); len(got) != 0 {
				t.Errorf("listed while git fails: %q", got)
			}
		})
	}
	if got := deletedB6Slugs(cn); !reflect.DeepEqual(got, []string{"two", "one"}) {
		t.Errorf("once git answers again: %q", got)
	}
}

// A deleted page's last version is refused where the history can't say
// whether the deleting commit took it away (a failed ls-tree is no
// "absent"), what that commit is, or which version was the page's last.
func TestADeletedVersionTheHistoryCantReadIsRefused(t *testing.T) {
	storeOnDiskOnly(t, "git log failing")
	cn := lastCommitsWiki(t)
	alice := access.AsUser("alice")
	gone := deletedB6Gone(t, cn, "p.md", "# P\n\nlast\n")
	if _, text, ok := cn.DeletedVersion(alice, "p", gone); !ok || text != "# P\n\nlast\n" {
		t.Fatalf("before: %q %v", text, ok)
	}
	for _, fails := range []string{"ls-tree", "--no-walk", "--date-order"} {
		t.Run(fails, func(t *testing.T) {
			failingGit(t, fails)
			if version, text, ok := cn.DeletedVersion(alice, "p", gone); ok {
				t.Errorf("given %s: %q", version, text)
			}
			if _, err := cn.RestoreDeletedOp(alice, "p", gone, ""); err == nil {
				t.Error("restored")
			}
		})
	}
	if _, _, _, ok := cn.LastDeletion(alice, "p"); !ok {
		t.Fatal("no last deletion")
	}
	t.Run("deleted walk", func(t *testing.T) {
		failingGit(t, "--diff-filter=DR")
		if sha, _, _, ok := cn.LastDeletion(alice, "p"); ok {
			t.Errorf("last deletion %s", sha)
		}
	})
}

// The task files are taken as checked only where the history says that
// none differs from what is committed and no commit since the mark's
// changed one: a failed status or log says neither.
func TestTasksAreNotCheckedWhereTheHistoryFails(t *testing.T) {
	storeOnDiskOnly(t, "git failing")
	cn := lastCommitsWiki(t)
	tasks.TaskMarkDelay = 10 * time.Millisecond
	t.Cleanup(func() { tasks.TaskMarkDelay = 3 * time.Second })
	mustList(t, cn, "alice", "shop", false)
	newTestTask(t, cn, "alice", "Milk", false, "list", "shop")
	cn.SetUpTasks()
	if !cn.TasksChecked() {
		t.Fatal("not checked after a start")
	}
	for _, fails := range []string{"status", "--date-order"} {
		t.Run(fails, func(t *testing.T) {
			failingGit(t, fails)
			if cn.TasksChecked() {
				t.Error("checked")
			}
		})
	}
}

// The deleted pages' last texts are read in the walk of the folders they
// lay directly in, the top one "" (owed 3: the store's RemovedTexts cut a
// folder's trailing "."; no page's folder has one); an upload's text is
// never read, and a failed read of the texts leaves each unread, never
// "none".
func TestDeletedPagesTextsAreThePagesAlone(t *testing.T) {
	var cn *Content
	fail := new(string)
	if store.OpenStore != nil {
		cn, fail = x3FailingWiki(t, "", nil) // its texts' reads fail by the switch, as git's --batch below
	} else {
		cn = lastCommitsWiki(t)
	}
	deletedB6Gone(t, cn, "v1/p.md", "# Dotted\n")
	deletedB6Gone(t, cn, "top.md", "# Top\n")
	deletedB6Gone(t, cn, "v1/_assets/a.bin", "binary")
	h, _ := deletedB6History(cn)
	read := func() map[string]string {
		_, rs, err := pages.DeletedRemovals(context.Background(), h, "")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, rm := range rs {
			if got[rm.Rel] = rm.Text; rm.TextErr != nil {
				got[rm.Rel] = "unread: " + rm.TextErr.Error()
			}
		}
		return got
	}
	unread := "unread: " + pages.ErrDeletedTextUnread.Error()
	want := map[string]string{"v1/p.md": "# Dotted\n", "top.md": "# Top\n", "v1/_assets/a.bin": unread}
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Errorf("texts: %q", got)
	}
	t.Run("texts fail", func(t *testing.T) {
		if *fail = "Deleted texts"; store.OpenStore == nil {
			failingGit(t, "--batch")
		}
		defer func() { *fail = "" }()
		want := map[string]string{"v1/p.md": unread, "top.md": unread, "v1/_assets/a.bin": unread}
		if got := read(); !reflect.DeepEqual(got, want) {
			t.Errorf("texts: %q", got)
		}
	})
}

// deletedB6History: the wiki's history, as Deleted Pages reads it.
func deletedB6History(cn *Content) (storage.History, bool) { return cn.DeletedHistory() }

// A deleted page whose versions the history gives no one (ſpaces/, a
// spelling of spaces/ no name check finds): carol, in dev, finds it in no
// Deleted Pages and no last deletion of it, though she writes the name
// (web's TestADeletedPageTheHistoryGivesNoOneShowsNoTitle, at the door).
func TestADeletedPageTheHistoryGivesNoOneIsListedToNoOne(t *testing.T) {
	cn := moveHistoryContent(t)
	carol := access.AsUser("carol")
	gone := deletedB6Gone(t, cn, "ſpaces/dev/p.md", "# Hushed\n")
	if len(cn.ListDeletedPages()) != 1 {
		t.Fatalf("not listed at all: %+v", cn.ListDeletedPages())
	}
	if got := cn.DeletedPagesFor(&shared.Req{User: carol}); len(got) != 0 {
		t.Errorf("carol is listed %+v", got)
	}
	if sha, _, _, ok := cn.LastDeletion(carol, "ſpaces/dev/p"); ok {
		t.Errorf("carol is given its deletion %s", sha)
	}
	if _, text, ok := cn.DeletedVersion(carol, "ſpaces/dev/p", gone); ok {
		t.Errorf("carol reads %q", text)
	}
}
