package access

// Whether the history has a past for a name (HistoryHas, FolderHasHistory),
// as the store's History answers it (B6.4c1, from the store's HasCommit
// tests): a version found, or a history that couldn't say, is a past; no
// version at all, or no repository where none was set up, is none.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// historyHasAccess: an Access whose stores GitOn made repositories
// (each its own: main's, dev's where the test made the space).
func historyHasAccess(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	storetest.GitOn(t, ac.Store)
	return ac
}

// historyHasDev: an Access with the space dev (alice owns it), a store
// of its own (its folder made), no git set up yet.
func historyHasDev(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "dev"), 0o777))
	storetest.StartStores(t, ac.Store, ac.Settings())
	return ac
}

// historyHasGit runs git in the repository of the store key (main, dev)
// as x <x@zone>, failing the test where it fails.
func historyHasGit(t *testing.T, ac *Access, key string, args ...string) string {
	t.Helper()
	r := storetest.GitIn(t, ac.Store, key, append([]string{"-c", "user.name=x", "-c", "user.email=x@zone"}, args...)...)
	if r.Code != 0 {
		t.Fatalf("git %v in %s: %s", args, key, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// historyHasAuthor: a version by user is there.
func historyHasAuthor(ac *Access, user string) bool {
	return ac.HistoryHas(storage.LogAsk{In: storage.Whole(), Author: user})
}

// A version by its author, or one in a folder in any case (the folder's
// name literal: "*" is no pattern); a user who committed only as Zonewiki
// wrote it from 2026-10-27 to 10-31 (name@leaf) has one too, one by hand
// elsewhere doesn't. main's and dev's repositories made by hand (git init,
// put on the list of the repositories Zonewiki made) with no commit have
// no past.
func TestHistoryHasAVersionByAuthorOrFolder(t *testing.T) {
	accessOnDiskOnly(t, "a repository made by git init and commits by hand with authors only git has")
	t.Parallel()
	ac := historyHasDev(t)
	ac.Cfg.Caps.History = true
	for _, key := range []string{"main", "dev"} {
		if out, err := exec.Command("git", "-C", filepath.Join(ac.Cfg.Data, key), "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init in %s: %v %s", key, err, out)
		}
		mustDo(t, store.ListRepos(ac.Cfg.Data, false, store.RepoMade{Key: key, How: store.RepoByFormat}))
	}
	dev := filepath.Join(ac.Cfg.Data, "dev")
	storetest.StartStores(t, ac.Store, ac.Settings())
	mustDo(t, ac.GitSetup())
	if ac.FolderHasHistory("Dev") || historyHasAuthor(ac, "") {
		t.Error("no commit yet: a past")
	}
	p := filepath.Join(dev, "x.md")
	mustDo(t, os.WriteFile(p, []byte("# X\n"), 0o666))
	storetest.Commit(t, ac.Store, "alice", "Save x", p)
	if historyHasGit(t, ac, "dev", "log", "--format=%an", "--", "x.md") != "alice" {
		t.Fatal("alice's commit isn't dev's")
	}
	for user, want := range map[string]bool{"alice": true, "bob": false} {
		if got := historyHasAuthor(ac, user); got != want {
			t.Errorf("by %s: %v", user, got)
		}
	}
	for _, c := range []struct {
		folders []string
		want    bool
	}{{[]string{"DEV"}, true}, {[]string{"dev/*"}, false}, {[]string{"ops", "dev"}, true}, {[]string{"de"}, false}, {[]string{"main"}, false}} {
		if got := ac.FolderHasHistory(c.folders...); got != c.want {
			t.Errorf("FolderHasHistory(%q) = %v", c.folders, got)
		}
	}
	for _, author := range []string{"x <carol@leaf>", "x <fay@zone>", "dave <dave@example.org>"} {
		historyHasGit(t, ac, "dev", "commit", "-q", "--allow-empty", "-m", "Save y", "--author="+author)
	}
	for user, want := range map[string]bool{"carol": true, "fay": true, "dave": false} { // by the address alone
		if got := historyHasAuthor(ac, user); got != want {
			t.Errorf("by %s's address: %v", user, got)
		}
	}
}

// A version landed by its author through the wiki's store, whichever
// keeps it, is found by author and by folder in any case, the folder's
// name literal (TestHistoryHasAVersionByAuthorOrFolder, on git's commits
// by hand); so is one its co-writer's trailer names, however spaced and in any case, but
// not a name a message only quotes, signs off with or tells of.
func TestHistoryHasAVersionLandedByAuthorOrFolder(t *testing.T) {
	t.Parallel()
	ac := historyHasAccess(t)
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	storetest.StartStores(t, ac.Store, ac.Settings())
	accessLandTexts(t, ac, "alice", "Save x", map[string]*string{"dev/x.md": ptr("# X\n")})
	for i, message := range []string{ // the older of carol's names her, the newer only quotes her
		"Save y\n\nco-authored-by:   carol <carol@zone>",
		"Save y\n\nCo-authored-by : dan\nCo-authored-by:\n erin <erin@zone>",
		"Save y\n\nCo-authored-by: Gina <Gina@zone>",
		"Import bob <bob@zone>.zip",
		"Save y\n\nCo-authored-by: bob <bob@zone>\n\nMore of the text of carol <carol@zone>.",
		"Save y\n\n> Co-authored-by: bob <bob@zone>",
		"Save y\n\nSigned-off-by: bob <bob@zone>",
	} {
		accessLandTexts(t, ac, "alice", message, map[string]*string{"dev/y.md": ptr(fmt.Sprintf("# Y%d\n", i))})
	}
	for user, want := range map[string]bool{"alice": true, "carol": true, "erin": true, "gina": true, "bob": false, "dan": false} {
		if got := historyHasAuthor(ac, user); got != want {
			t.Errorf("by %s: %v", user, got)
		}
	}
	for _, c := range []struct {
		folders []string
		want    bool
	}{{[]string{"DEV"}, true}, {[]string{"d*"}, false}, {[]string{"ops", "dev"}, true}, {[]string{"de"}, false}} {
		if got := ac.FolderHasHistory(c.folders...); got != c.want {
			t.Errorf("FolderHasHistory(%q) = %v", c.folders, got)
		}
	}
}

// A user's commit that changed no file (an empty one, by hand or from a
// remote) counts where no folder is asked, and with folders a file at a
// folder's own name in a space's store, in any case; never "no past" for
// either.
func TestHistoryHasAnEmptyCommitAndAFileAtAFoldersName(t *testing.T) {
	accessOnDiskOnly(t, "an empty commit and a file at a folder's name, by git commands, only git has")
	t.Parallel()
	ac := historyHasDev(t)
	storetest.GitOn(t, ac.Store)
	historyHasGit(t, ac, "main", "commit", "-q", "--allow-empty", "--author=mallory <mallory@zone>", "-m", "empty")
	if !historyHasAuthor(ac, "mallory") {
		t.Error("mallory's empty commit in main: none")
	}
	mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, "dev", "Users"), []byte("x\n"), 0o644))
	historyHasGit(t, ac, "dev", "add", "Users")
	historyHasGit(t, ac, "dev", "commit", "-q", "--author=eve <eve@zone>", "-m", "a file")
	for folder, want := range map[string]bool{"dev/users": true, "dev/users/eve": false, "dev/user": false, "main/users": false} {
		if got := ac.FolderHasHistory(folder); got != want {
			t.Errorf("FolderHasHistory(%s) = %v, want %v", folder, got, want)
		}
	}
}

// A space's folder with no repository, where none was set up (a command
// before the first start), has no past; without git none either. Once
// GitSetup found dev's repository, its .git gone (moved away, a link to
// itself or to nothing: a volume gone) is no proof of none: a past (H2),
// for dev's folder and for the whole wiki's authors, while main's
// repository is still there. A .git that can't be looked at is one where
// none was set up too.
func TestHistoryHasAPastWhereTheRepositoryWentAway(t *testing.T) {
	accessOnDiskOnly(t, ".git gone, linked or unreadable only git has")
	t.Parallel()
	ac := historyHasDev(t)
	ac.Cfg.Caps.History = true
	if ac.FolderHasHistory("dev/notes") || historyHasAuthor(ac, "alice") {
		t.Error("no repository, none set up: a past")
	}
	dotGit := filepath.Join(ac.Cfg.Data, "dev", ".git")
	mustDo(t, os.Symlink(".git", dotGit))
	if !ac.FolderHasHistory("dev/notes") {
		t.Error("a .git that can't be looked at, none set up: no past")
	}
	mustDo(t, os.Remove(dotGit))
	storetest.GitOn(t, ac.Store)
	if ac.FolderHasHistory("dev/notes") || historyHasAuthor(ac, "alice") {
		t.Fatal("a history that names neither: a past")
	}
	mustDo(t, os.Rename(dotGit, dotGit+"-away"))
	for name, link := range map[string]string{"moved away": "", "a link to itself": ".git", "a link to nothing": "gone"} {
		if link != "" {
			mustDo(t, os.Symlink(link, dotGit))
		}
		if !ac.FolderHasHistory("dev/notes") || !historyHasAuthor(ac, "alice") {
			t.Errorf("dev/.git %s: no past", name)
		}
		if ac.FolderHasHistory("main/notes") {
			t.Errorf("dev/.git %s: a past in main, whose repository is there", name)
		}
		if link != "" {
			mustDo(t, os.Remove(dotGit))
		}
	}
	ac.Cfg.Caps.History = false
	if ac.FolderHasHistory("dev/notes") {
		t.Error("without git: a past")
	}
}

// A log the history can't give (here HEAD's object damaged in main's
// repository, then in dev's) is no proof of no past (H6), for that
// store's folder and the whole wiki's authors.
func TestHistoryHasAPastWhereTheLogFails(t *testing.T) {
	accessOnDiskOnly(t, "a damaged git object only git has")
	t.Parallel()
	for _, key := range []string{"main", "dev"} {
		t.Run(key, func(t *testing.T) {
			ac := historyHasDev(t)
			storetest.GitOn(t, ac.Store)
			if ac.FolderHasHistory(key+"/notes") || historyHasAuthor(ac, "alice") {
				t.Fatal("a history that names neither: a past")
			}
			head := storetest.HeadSHA(t, ac.Store, key)
			obj := filepath.Join(ac.Cfg.Data, key, ".git", "objects", head[:2], head[2:])
			_ = os.Chmod(obj, 0o644)
			mustDo(t, os.WriteFile(obj, []byte("junk"), 0o644))
			if !ac.FolderHasHistory(key+"/notes") || !historyHasAuthor(ac, "alice") {
				t.Error("a log the history couldn't give: no past")
			}
		})
	}
}

// A store set up with git whose pages couldn't be opened (here dev's
// folder gone after GitOn) has no History to ask: no proof of no past,
// so a past.
func TestHistoryHasAPastWhereTheStoreCouldntBeOpened(t *testing.T) {
	accessOnDiskOnly(t, "a space's folder gone from the disk")
	t.Parallel()
	ac := historyHasDev(t)
	storetest.GitOn(t, ac.Store)
	if ac.FolderHasHistory("dev/notes") || historyHasAuthor(ac, "alice") {
		t.Fatal("a history that names neither: a past")
	}
	dev := filepath.Join(ac.Cfg.Data, "dev")
	mustDo(t, os.Rename(dev, dev+"-away"))
	if !ac.FolderHasHistory("dev/notes") || !historyHasAuthor(ac, "alice") {
		t.Error("a store that couldn't be opened: no past")
	}
}

// An ask with nothing to read (the zero In and no Rel) can't say: a past,
// never "no past" for a caller who forgot the scope.
func TestHistoryHasAPastForAnAskWithNoScope(t *testing.T) {
	t.Parallel()
	ac := historyHasAccess(t)
	for _, ask := range []storage.LogAsk{{Author: "alice"}, {}, {Fold: true}} {
		if !ac.HistoryHas(ask) {
			t.Errorf("HistoryHas(%+v) with no scope: no past", ask)
		}
	}
}
