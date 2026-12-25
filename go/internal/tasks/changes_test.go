package tasks

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// A name two places' lists have, each place's own general: a commit that
// names it is read whole by who sees either of them, as it may be about
// theirs.
func TestHideNamesAListNameOfTwoPlaces(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, ph, cn, "alice", "In the space", false, "list", "dev/devboard")
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "dev/devboard", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, ph, cn, "bob", "board", false)
	newTestTask(t, ph, cn, "bob", "In the main space", false, "list", "board")
	if _, err := cn.DeleteListOp(ph, access.AsUser("bob"), "board", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
		if cn.TaskFiles.ReadLists(owner).Find(tasksyntax.GeneralListName) == nil {
			t.Fatalf("no general of %q", owner)
		}
	}
	made := storage.VersionAt{Store: "dev", ID: storage.Version(storetest.HeadSHA(t, cn.Store, "dev"))}
	msg := "Create task in #general"
	for _, who := range []string{"alice", "bob"} {
		if got := cn.HideCommitNames(access.AsUser(who), made, msg, nil); got != msg {
			t.Errorf("%s reads %q", who, got)
		}
	}
}

// A list's name stays hidden when git can't show the registries it would
// be read from: a failing git is never read as "no lists there". The
// commit read is the delete's in dev's store, the list's own and the one
// part of the delete that names it (main's names no list). Not
// parallel: plaintest.FailingGit changes PATH.
func TestAListNameStaysHiddenWhenGitCantShowItsRegistry(t *testing.T) {
	storetest.OnDiskOnly(t, "git show failing")
	cn, sha, files, msg := registryFailopenContent(t)
	hidden := access.MsgListChangedHidden.With().String()
	if got := cn.HideCommitNames(access.AsUser("bob"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, files); got != hidden {
		t.Errorf("bob, git working: %q, want %q", got, hidden)
	}
	if got := cn.HideCommitNames(access.AsUser("alice"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, files); got != msg {
		t.Errorf("alice (in dev), git working: %q, want %q", got, msg)
	}
	plaintest.FailingGit(t, "show")
	if got := cn.HideCommitNames(access.AsUser("bob"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, files); got != hidden {
		t.Errorf("bob, git show failing: %q, want %q", got, hidden)
	}
	if got := cn.HideCommitNames(access.AsUser("alice"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, files); got != msg {
		t.Errorf("alice, git show failing: %q, want %q (she sees dev)", got, msg)
	}
	plaintest.FailingGit(t, "")
	if got := cn.HideCommitNames(access.AsUser("bob"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, files); got != hidden {
		t.Errorf("bob, every git failing: %q, want %q", got, hidden)
	}
}

// A registry whose object is gone from the repository (its blob, the tree
// of its folder, or the commit before) hides the list's name too: git
// answers each differently, none as "the commit has no registry".
func TestAListNameStaysHiddenWhenItsRegistryIsDamaged(t *testing.T) {
	storetest.OnDiskOnly(t, "a registry damaged in git's objects")
	for name, object := range map[string]func(sha, rel string) string{
		"blob":   func(sha, rel string) string { return sha + "^:" + rel },
		"tree":   func(sha, rel string) string { return sha + "^:" + path.Dir(rel) },
		"commit": func(sha, rel string) string { return sha + "^" },
	} {
		t.Run(name, func(t *testing.T) {
			cn, sha, files, msg := registryFailopenContent(t)
			rel, _ := cn.WikiRel(cn.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
			id := strings.TrimSpace(storetest.GitIn(t, cn.Store, "dev", "rev-parse", object(sha, strings.TrimPrefix(rel, "dev/"))).Stdout)
			obj := filepath.Join(cn.Cfg.Data, "dev", ".git", "objects", id[:2], id[2:])
			if err := os.Remove(obj); err != nil {
				t.Fatalf("the registry's %s isn't a loose object: %v", name, err)
			}
			if got, hidden := cn.HideCommitNames(access.AsUser("bob"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, files), access.MsgListChangedHidden.With().String(); got != hidden {
				t.Errorf("bob, registry before damaged: %q, want %q", got, hidden)
			}
			if got := cn.HideCommitNames(access.AsUser("alice"), storage.VersionAt{Store: "dev", ID: storage.Version(sha)}, msg, files); got != msg {
				t.Errorf("alice (in dev): %q, want %q", got, msg)
			}
		})
	}
}
