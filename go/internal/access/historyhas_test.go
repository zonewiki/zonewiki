package access

// Whether the history has a past for a name (HistoryHas, FolderHasHistory),
// as the store's History answers it (B6.4c1, from the store's HasCommit
// tests): a version found, or a history that couldn't say, is a past; no
// version at all, or no repository where none was set up, is none.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// historyHasAccess: an Access whose wiki GitSetup made a repository in.
func historyHasAccess(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	ac.Cfg.Caps.History = true
	if err := ac.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return ac
}

// historyHasGit runs git in ac's wiki as x <x@zone>, failing the test
// where it fails.
func historyHasGit(t *testing.T, ac *Access, args ...string) string {
	t.Helper()
	r := ac.RunGitEnv(time.Minute, "", nil, append([]string{"-c", "user.name=x", "-c", "user.email=x@zone"}, args...)...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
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
// elsewhere doesn't. A repository made by hand with no commit has no past.
func TestHistoryHasAVersionByAuthorOrFolder(t *testing.T) {
	accessOnDiskOnly(t, "a repository made by git init and commits by hand with authors only git has")
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Cfg.Caps.History = true
	historyHasGit(t, ac, "init", "-q")
	ac.SetCommitter()
	if ac.FolderHasHistory("Dev") || historyHasAuthor(ac, "") {
		t.Error("no commit yet: a past")
	}
	p := filepath.Join(ac.Cfg.Data, "spaces", "dev", "x.md")
	mustDo(t, os.MkdirAll(filepath.Dir(p), 0o777))
	mustDo(t, os.WriteFile(p, []byte("# X\n"), 0o666))
	mustDo(t, ac.GitCommit("alice", "Save x", p))
	for user, want := range map[string]bool{"alice": true, "bob": false} {
		if got := historyHasAuthor(ac, user); got != want {
			t.Errorf("by %s: %v", user, got)
		}
	}
	for _, c := range []struct {
		folders []string
		want    bool
	}{{[]string{"Spaces/DEV"}, true}, {[]string{"spaces/*"}, false}, {[]string{"spaces/ops", "spaces/dev"}, true}, {[]string{"spaces/de"}, false}} {
		if got := ac.FolderHasHistory(c.folders...); got != c.want {
			t.Errorf("FolderHasHistory(%q) = %v", c.folders, got)
		}
	}
	for _, author := range []string{"carol <carol@leaf>", "dave <dave@example.org>"} {
		historyHasGit(t, ac, "commit", "-q", "--allow-empty", "-m", "Save y", "--author="+author)
	}
	if !historyHasAuthor(ac, "carol") {
		t.Error("carol@leaf's commit: none")
	}
	if historyHasAuthor(ac, "dave") {
		t.Error("dave's commit by hand: one")
	}
}

// A version landed by its author through the wiki's store, whichever
// keeps it, is found by author and by folder in any case, the folder's
// name literal (TestHistoryHasAVersionByAuthorOrFolder, on git's commits
// by hand).
func TestHistoryHasAVersionLandedByAuthorOrFolder(t *testing.T) {
	t.Parallel()
	ac := historyHasAccess(t)
	accessLandTexts(t, ac, "alice", "Save x", map[string]*string{"spaces/dev/x.md": ptr("# X\n")})
	for user, want := range map[string]bool{"alice": true, "bob": false} {
		if got := historyHasAuthor(ac, user); got != want {
			t.Errorf("by %s: %v", user, got)
		}
	}
	for _, c := range []struct {
		folders []string
		want    bool
	}{{[]string{"Spaces/DEV"}, true}, {[]string{"spaces/*"}, false}, {[]string{"spaces/ops", "spaces/dev"}, true}, {[]string{"spaces/de"}, false}} {
		if got := ac.FolderHasHistory(c.folders...); got != c.want {
			t.Errorf("FolderHasHistory(%q) = %v", c.folders, got)
		}
	}
}

// A user's commit that changed no file (an empty one, by hand or from a
// remote) counts where no folder is asked, and with folders a file at a
// folder's own name, in any case; never "no past" for either.
func TestHistoryHasAnEmptyCommitAndAFileAtAFoldersName(t *testing.T) {
	accessOnDiskOnly(t, "an empty commit and a file at a folder's name, by git commands, only git has")
	t.Parallel()
	ac := historyHasAccess(t)
	historyHasGit(t, ac, "commit", "-q", "--allow-empty", "--author=mallory <mallory@zone>", "-m", "empty")
	if !historyHasAuthor(ac, "mallory") {
		t.Error("mallory's empty commit: none")
	}
	mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, "Users"), []byte("x\n"), 0o644))
	historyHasGit(t, ac, "add", "Users")
	historyHasGit(t, ac, "commit", "-q", "--author=eve <eve@zone>", "-m", "a file")
	for folder, want := range map[string]bool{"users": true, "users/eve": false, "user": false} {
		if got := ac.FolderHasHistory(folder); got != want {
			t.Errorf("FolderHasHistory(%s) = %v, want %v", folder, got, want)
		}
	}
}

// A folder with no repository, where none was set up (a command before
// the first start), has no past; without git none either. Once GitSetup
// found the repository, a .git gone (moved away, a link to itself or to
// nothing: a volume gone) is no proof of none: a past (H2). A .git that
// can't be looked at is one where none was set up too.
func TestHistoryHasAPastWhereTheRepositoryWentAway(t *testing.T) {
	accessOnDiskOnly(t, ".git gone, linked or unreadable only git has")
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Cfg.Caps.History = true
	if ac.FolderHasHistory("spaces/dev") || historyHasAuthor(ac, "alice") {
		t.Error("no repository, none set up: a past")
	}
	dotGit := filepath.Join(ac.Cfg.Data, ".git")
	mustDo(t, os.Symlink(".git", dotGit))
	if !ac.FolderHasHistory("spaces/dev") {
		t.Error("a .git that can't be looked at, none set up: no past")
	}
	mustDo(t, os.Remove(dotGit))
	mustDo(t, ac.GitSetup())
	if ac.FolderHasHistory("spaces/dev") || historyHasAuthor(ac, "alice") {
		t.Fatal("a history that names neither: a past")
	}
	mustDo(t, os.Rename(dotGit, dotGit+"-away"))
	for name, link := range map[string]string{"moved away": "", "a link to itself": ".git", "a link to nothing": "gone"} {
		if link != "" {
			mustDo(t, os.Symlink(link, dotGit))
		}
		if !ac.FolderHasHistory("spaces/dev") || !historyHasAuthor(ac, "alice") {
			t.Errorf(".git %s: no past", name)
		}
		if link != "" {
			mustDo(t, os.Remove(dotGit))
		}
	}
	ac.Cfg.Caps.History = false
	if ac.FolderHasHistory("spaces/dev") {
		t.Error("without git: a past")
	}
}

// A log the history can't give (here HEAD's object damaged) is no proof of
// no past (H6).
func TestHistoryHasAPastWhereTheLogFails(t *testing.T) {
	accessOnDiskOnly(t, "a damaged git object only git has")
	t.Parallel()
	ac := historyHasAccess(t)
	head := historyHasGit(t, ac, "rev-parse", "HEAD")
	obj := filepath.Join(ac.Cfg.Data, ".git", "objects", head[:2], head[2:])
	_ = os.Chmod(obj, 0o644)
	mustDo(t, os.WriteFile(obj, []byte("junk"), 0o644))
	if !ac.FolderHasHistory("spaces/dev") || !historyHasAuthor(ac, "alice") {
		t.Error("a log the history couldn't give: no past")
	}
}

// A store set up with git whose pages couldn't be opened (here the wiki's
// folder gone after GitSetup, before its pages were first opened) has no
// History to ask: no proof of no past, so a past.
func TestHistoryHasAPastWhereTheStoreCouldntBeOpened(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Cfg.Caps.History = true
	ac.Cfg.Data = filepath.Join(t.TempDir(), "wiki")
	mustDo(t, os.Mkdir(ac.Cfg.Data, 0o777))
	mustDo(t, ac.GitSetup())
	mustDo(t, os.Rename(ac.Cfg.Data, ac.Cfg.Data+"-away"))
	if !ac.FolderHasHistory("spaces/dev") || !historyHasAuthor(ac, "alice") {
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
