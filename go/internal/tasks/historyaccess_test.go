package tasks

// Who reads a list's name in the history, as the store's History
// (storage.History) answers it (B6.4c1): a registry a commit has that
// can't be read is no "no lists there" (H5), and a merge's files say no
// list came to where its reader sees.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// historyAccessSays: msg of the commit sha of the store key, hidden the
// files of dev's registry, as each of the users reads it, against what
// each is to read.
func historyAccessSays(t *testing.T, cn *Tasks, key storage.StoreKey, sha, msg string, want map[string]string) {
	t.Helper()
	dev, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	for user, w := range want {
		if got := cn.HideCommitNames(access.AsUser(user), storage.VersionAt{Store: key, ID: storage.Version(sha)}, msg, []string{dev}); got != w {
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
	made := storetest.HeadSHA(t, cn.Store, "dev") // the list's registry is dev's, in dev's store
	other := "Rename list #nothere to #elsewhere"
	historyAccessSays(t, cn, "dev", made, other, map[string]string{"bob": other})
	dev, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	id := strings.TrimSpace(storetest.GitIn(t, cn.Store, "dev", "rev-parse", made+":"+strings.TrimPrefix(dev, "dev/")).Stdout)
	obj := filepath.Join(cn.Cfg.Data, "dev", ".git", "objects", id[:2], id[2:])
	_ = os.Chmod(obj, 0o644)
	if err := os.WriteFile(obj, []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	historyAccessSays(t, cn, "dev", made, other, map[string]string{"bob": hidden, "alice": other})
}

// A merge in the main space's store whose message is the one Zonewiki
// writes for a list of dev's moved into the main space, while dev still
// has the list: the list's name, dev's alone, stays hidden from bob;
// alice, in dev, reads it. What hides it is today's registries
// (NamesListUnseen): main's store holds no registry of dev's, so the
// merge check of listCameToSeen, a backstop where one store keeps every space's registry, decides
// nothing here: no space's store holds a registry its reader sees beside
// one he doesn't. This test stays green without that check.
func TestHistoryHidesAListNameAMergeSaysCameToTheMainSpace(t *testing.T) {
	storeOnDiskOnly(t, "a merge, made with git; the SQLite store's versions have one parent")
	t.Parallel()
	cn := importOpContent(t)
	hidden := access.MsgListChangedHidden.With().String()
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "secretplan", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	// git in main's repository: a side branch merged back.
	branch := pastContentGitIn(t, cn, "rev-parse", "--abbrev-ref", "HEAD")
	pastContentGitIn(t, cn, "checkout", "-q", "-b", "side")
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "side.md"), []byte("# Side\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	pastContentGitIn(t, cn, "add", "side.md")
	pastContentGitIn(t, cn, "commit", "-q", "-m", "side")
	pastContentGitIn(t, cn, "checkout", "-q", branch)
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "index.md"), []byte("# Home\n\nAgain.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	pastContentGitIn(t, cn, "commit", "-q", "-am", "ours")
	msg := commitwords.ListMovedTo.Say("secretplan", tasksyntax.PlaceWords(taskmodel.SharedOwner()).String())
	pastContentGitIn(t, cn, "merge", "-q", "--no-ff", "-m", msg, "side")
	merge := headSHA(t, cn, "main")
	if ps := pastContentGitIn(t, cn, "rev-list", "--parents", "-n", "1", merge); len(ps) < 3*40 {
		t.Fatalf("not a merge: %s", ps)
	}
	historyAccessSays(t, cn, "main", merge, msg, map[string]string{"bob": hidden, "alice": msg})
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
	h, err := cn.HistoryIn("dev") // the list's registry is dev's, in dev's store
	if err != nil {
		t.Fatal(err)
	}
	head, err := h.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	made := string(head)
	dev, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
	if _, files := x5CommitIn(t, cn, "dev", 0); !slices.Contains(files, dev) {
		t.Fatalf("the list's version holds no %s: %v", dev, files)
	}
	other := "Rename list #nothere to #elsewhere"
	historyAccessSays(t, cn, "dev", made, other, map[string]string{"bob": other})
	*fail = "TextAt " + dev
	defer func() { *fail = "" }()
	historyAccessSays(t, cn, "dev", made, other, map[string]string{"bob": hidden, "alice": other})
}
