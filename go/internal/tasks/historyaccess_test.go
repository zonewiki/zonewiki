package tasks

// Who reads a list's name in the history, as the store's History
// (storage.History) answers it (B6.4c1): a registry a commit has that
// can't be read is no "no lists there" (H5), and a merge's files say no
// list came to where its reader sees.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// historyAccessSays: msg of the commit sha, hidden the files of dev's
// registry, as each of the users reads it, against what each is to read.
func historyAccessSays(t *testing.T, cn *Tasks, sha, msg string, want map[string]string) {
	t.Helper()
	dev, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	for user, w := range want {
		if got := cn.HideCommitNames(access.AsUser(user), storage.VersionAt{ID: storage.Version(sha)}, msg, []string{dev}); got != w {
			t.Errorf("%q (commit %.8s) to %s: %q, want %q", msg, sha, user, got, w)
		}
	}
}

// A registry the commit itself has whose text can't be read (its blob
// damaged) may hold a list the message names: bob, who isn't in dev,
// reads only that a list changed, never the message as naming no list of
// dev's.
func TestHistoryHidesAListNameWhereTheCommitsRegistryCantBeRead(t *testing.T) {
	if store.OpenerInUse() != nil {
		x3HistoryHidesAListNameWhereTheStoreCantReadTheRegistry(t)
		return
	}
	t.Parallel()
	cn := importOpContent(t)
	hidden := access.MsgListChangedHidden.With().String()
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	made := headSHA(t, cn)
	other := "Rename list #nothere to #elsewhere"
	historyAccessSays(t, cn, made, other, map[string]string{"bob": other})
	dev, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	id := pastContentGitIn(t, cn, "rev-parse", made+":"+dev)
	obj := filepath.Join(cn.Cfg.Data, ".git", "objects", id[:2], id[2:])
	_ = os.Chmod(obj, 0o644)
	if err := os.WriteFile(obj, []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	historyAccessSays(t, cn, made, other, map[string]string{"bob": hidden, "alice": other})
}

// A merge whose message is the one Zonewiki writes for a list moved into
// the main space, and whose second parent wrote the main space's registry
// with that list: a merge says nothing of what came to where bob sees (as
// git's log without -m listed none of its files), so the list's name
// stays hidden from him; alice, in dev, reads it.
func TestHistoryHidesAListNameAMergeSaysCameToTheMainSpace(t *testing.T) {
	storeOnDiskOnly(t, "a merge, made with git; the SQLite store's versions have one parent")
	t.Parallel()
	cn := importOpContent(t)
	dev, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	main, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SharedOwner()))
	hidden := access.MsgListChangedHidden.With().String()
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	branch := pastContentGitIn(t, cn, "rev-parse", "--abbrev-ref", "HEAD")
	reg, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(dev)))
	if err != nil {
		t.Fatal(err)
	}
	pastContentGitIn(t, cn, "checkout", "-q", "-b", "side")
	mainPath := filepath.Join(cn.Cfg.Data, filepath.FromSlash(main))
	_ = os.MkdirAll(filepath.Dir(mainPath), 0o777)
	if err := os.WriteFile(mainPath, reg, 0o666); err != nil {
		t.Fatal(err)
	}
	pastContentGitIn(t, cn, "add", "-f", main)
	pastContentGitIn(t, cn, "commit", "-q", "-m", "side")
	pastContentGitIn(t, cn, "checkout", "-q", branch)
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "index.md"), []byte("# Home\n\nAgain.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	pastContentGitIn(t, cn, "commit", "-q", "-am", "ours")
	msg := commitwords.ListMovedTo.Say("secretplan", tasksyntax.PlaceWords(taskmodel.SharedOwner()).String())
	pastContentGitIn(t, cn, "merge", "-q", "--no-ff", "-m", msg, "side")
	merge := headSHA(t, cn)
	if ps := pastContentGitIn(t, cn, "rev-list", "--parents", "-n", "1", merge); len(ps) < 3*40 {
		t.Fatalf("not a merge: %s", ps)
	}
	historyAccessSays(t, cn, merge, msg, map[string]string{"bob": hidden, "alice": msg})
}

// x3HistoryHidesAListNameWhereTheStoreCantReadTheRegistry: the SQLite
// store's half of TestHistoryHidesAListNameWhereTheCommitsRegistryCantBeRead:
// where the store fails to read dev's registry at the version, bob, who
// isn't in dev, reads only that a list changed; alice reads the message.
func x3HistoryHidesAListNameWhereTheStoreCantReadTheRegistry(t *testing.T) {
	cn, fail := x3FailingWiki(t, entriesUser("alice", "")+entriesUser("bob", ""), map[string]string{"dev": "members = alice:owns\n"})
	hidden := access.MsgListChangedHidden.With().String()
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	made := storeHead(t, cn)
	dev, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	if !slices.Contains(x3Files(t, cn, made), dev) {
		t.Fatalf("the list's version holds no %s: %v", dev, x3Files(t, cn, made))
	}
	other := "Rename list #nothere to #elsewhere"
	historyAccessSays(t, cn, made, other, map[string]string{"bob": other})
	*fail = "TextAt " + dev
	defer func() { *fail = "" }()
	historyAccessSays(t, cn, made, other, map[string]string{"bob": hidden, "alice": other})
}
