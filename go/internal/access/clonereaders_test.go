package access

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// cloneReadersKeys: the stores of cloneReadersAccess, each a repository
// of its own with history.
var cloneReadersKeys = []storage.StoreKey{"main", "dev", "garden", "broken", "ops", "~/alice/home", "~/bob/home", "~/alice/journal"}

// cloneReadersAccess: spacesWiki on SpaceStores with history and clone =
// yes, its spaces as cloneJudgeAccess has them (dev made, garden ended,
// broken unreadable, alice's private journal), and the group ops's space,
// which has no file; each store's history two
// commits: a page, a task list and a task's file, then a page removed and
// another added, so a path lies only in the past.
func cloneReadersAccess(t *testing.T) *Access {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	ac := spacesWiki(t)
	ac.Settings().Clone = true
	writeSpace(t, ac, "dev", "members = alice:owns, bob:writes, frank:reads, vera:writes, carol:writes\n")
	writeSpace(t, ac, "garden", "members = alice:owns, bob:writes\nended = yes\n")
	writeSpace(t, ac, "broken", "title = \"broken\n[\n")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	ac.SplitStores(place.SpaceStores, cloneReadersKeys)
	for _, key := range cloneReadersKeys {
		cloneReadersFiles(t, ac, key, "old.md", "_tasks/open.md", "_tasks/files/t1/scan.png")
	}
	storetest.GitOn(t, ac.Store, cloneReadersKeys...)
	for _, key := range cloneReadersKeys {
		dir := cloneReadersFiles(t, ac, key, "new.md")
		mustDo(t, os.Remove(filepath.Join(dir, "old.md")))
		cloneReadersGit(t, dir, "", "add", "-A")
		cloneReadersGit(t, dir, "", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "Edit")
	}
	return ac
}

// cloneReadersFiles: the files rels (inside the store key's folder)
// written there; the folder.
func cloneReadersFiles(t *testing.T, ac *Access, key storage.StoreKey, rels ...string) string {
	t.Helper()
	dir := filepath.Join(ac.Cfg.Data, filepath.FromSlash(place.StoreFolder(string(key))))
	for _, rel := range rels {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		mustDo(t, os.MkdirAll(filepath.Dir(p), 0o777))
		mustDo(t, os.WriteFile(p, []byte("# "+rel+"\n"), 0o666))
	}
	return dir
}

// cloneReadersGit: git's output in dir, in on its stdin, without the
// user's config; the test fails where git does.
func cloneReadersGit(t *testing.T, dir, in string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(in)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, errOut.String())
	}
	return strings.TrimSpace(string(out))
}

// cloneReadersTip: the commit the store key's advertisement (CloneRefs)
// names as HEAD; the test fails on anything else.
func cloneReadersTip(t *testing.T, ac *Access, key storage.StoreKey) string {
	t.Helper()
	var adv bytes.Buffer
	if _, err := ac.CloneRefs(t.Context(), key, &adv); err != nil {
		t.Fatalf("CloneRefs %q: %v", key, err)
	}
	rest := adv.String()
	for rest != "" {
		n, err := strconv.ParseUint(rest[:min(4, len(rest))], 16, 16)
		if err != nil || int(n) > len(rest) {
			break
		}
		line := rest[4:max(4, int(n))]
		rest = rest[max(4, int(n)):]
		if sha, ref, ok := strings.Cut(line, " "); ok && strings.HasPrefix(ref, "HEAD") && cloneReadersSha.MatchString(sha) {
			return sha
		}
	}
	t.Fatalf("CloneRefs %q names no HEAD: %q", key, adv.String())
	return ""
}

var cloneReadersSha = regexp.MustCompile(`^[0-9a-f]{40}$`)

// cloneReadersPacked: what a real clone of the store key gives (its
// advertisement's HEAD wanted of ClonePack, the pack indexed by git in a
// repository of its own): each commit the tip reaches, with every path
// of its tree. None (or a commit with no path) fails the test.
func cloneReadersPacked(t *testing.T, ac *Access, key storage.StoreKey) map[string][]string {
	t.Helper()
	tip := cloneReadersTip(t, ac, key)
	var out bytes.Buffer
	body := cloneReadersPkt("want "+tip+" ofs-delta\n") + "0000" + cloneReadersPkt("done\n")
	if _, err := ac.ClonePack(t.Context(), key, body, &out); err != nil {
		t.Fatalf("ClonePack %q: %v", key, err)
	}
	pack, ok := strings.CutPrefix(out.String(), "0008NAK\n")
	if !ok {
		t.Fatalf("ClonePack %q answered %q", key, out.String()[:min(out.Len(), 200)])
	}
	to := t.TempDir()
	cloneReadersGit(t, to, "", "init", "-q")
	cloneReadersGit(t, to, pack, "index-pack", "--stdin")
	return cloneReadersCommits(t, to, tip)
}

// cloneReadersCommits: each commit tip reaches in the repository dir,
// with every path of its tree; none, or a commit with none, fails.
func cloneReadersCommits(t *testing.T, dir, tip string) map[string][]string {
	t.Helper()
	commits := map[string][]string{}
	for _, sha := range strings.Fields(cloneReadersGit(t, dir, "", "rev-list", tip)) {
		paths := strings.Split(strings.Trim(cloneReadersGit(t, dir, "", "ls-tree", "-r", "-z", "--name-only", sha), "\x00"), "\x00")
		if len(paths) == 0 || paths[0] == "" {
			t.Fatalf("commit %s in %s has no path", sha, dir)
		}
		commits[sha] = paths
	}
	if len(commits) < 2 {
		t.Fatalf("%s from %s: %d commits, want both", dir, tip, len(commits))
	}
	return commits
}

func cloneReadersPkt(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

// cloneReadersRefused: of the commits (as the store key keeps them), the
// first path user can't see in the history (CanSeeInHistoryAt, by its
// wiki rel), its commit and why; "" where they see every path but those
// in a hidden folder or file, which no one sees in Zonewiki (the store's
// own ignore file).
func cloneReadersRefused(ac *Access, user Asker, key storage.StoreKey, commits map[string][]string) string {
	for sha, paths := range commits {
		for _, p := range paths {
			if strings.HasPrefix(p, ".") || strings.Contains(p, "/.") {
				continue
			}
			if rel := place.StoreFolder(string(key)) + "/" + p; !ac.CanSeeInHistoryAt(user, rel, sha) {
				return rel + " at " + sha[:8]
			}
		}
	}
	return ""
}

// cloneReadersAskers: every kind of asker, by a name for the report.
func cloneReadersAskers() map[string]Asker {
	alice := AsUser("alice")
	return map[string]Asker{
		"alice": alice, "bob": AsUser("bob"), "frank, a reader": AsUser("frank"), "vera, a viewer": AsUser("vera"),
		"dana, an admin": AsUser("dana"), "a visitor": AsUser(store.Visitor), "carol, disabled": AsUser("carol"),
		"erin, pending": AsUser("erin"), "no user": AsUser("stranger"),
		"a read token":                 {Name: "alice", ReadOnly: true},
		"a connection with dev":        alice.WithSpaces([]string{"main", "dev"}),
		"a connection with main":       alice.WithSpaces([]string{"main"}),
		"a connection without private": {Name: "alice", NoPrivate: true},
		"Zonewiki itself":              {},
	}
}

// Whoever the judge lets clone a store (clonesStore) may see in the
// history (CanSeeInHistoryAt) every path of every commit a real clone
// gives them, and whoever can't see one of them doesn't clone; the other
// way round too, but for what is listed: paths in a hidden folder or
// file (no one sees them in Zonewiki, every clone has the store's ignore
// file), and a private space whose file is gone (F12: the history still
// gives it to its user, and to their connections that have their private
// place, the judge, following PlaceOf, to no one). A shared space whose
// file is gone, and a group's space with none (ops), are read by the
// same rule both ways; a key that is no store, as spelled, no one clones.
func TestClonesStoreMatchesHistoryReaders(t *testing.T) {
	ac := cloneReadersAccess(t)
	cloneReadersCheck(t, ac, cloneReadersKeys, nil)
	for _, key := range []storage.StoreKey{"Dev", "~/Alice/home", "spaces/dev", "dev.git", "dev/", "ops/x"} {
		for who, user := range cloneReadersAskers() {
			if got := ac.clonesStore(user, key); got.Verdict == Clones {
				t.Errorf("%s clones %q, no store", who, key)
			}
		}
	}
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "~alice/journal")))
	mustDo(t, os.Remove(ac.StatePath(people.SpaceFilesDir, "dev")))
	ac.TakeSpacesNow()
	cloneReadersCheck(t, ac, []storage.StoreKey{"dev", "~/alice/journal"}, map[string]bool{
		"alice ~/alice/journal": true, "a read token ~/alice/journal": true,
		"a connection with dev ~/alice/journal": true, "a connection with main ~/alice/journal": true,
	})
}

// cloneReadersCheck: for each asker at each of keys, the judge's answer
// against the history's readers; known ("asker key") a pair the history
// gives and the judge, by design, doesn't.
func cloneReadersCheck(t *testing.T, ac *Access, keys []storage.StoreKey, known map[string]bool) {
	t.Helper()
	for _, key := range keys {
		kept := cloneReadersCommits(t, filepath.Join(ac.Cfg.Data, filepath.FromSlash(place.StoreFolder(string(key)))), "HEAD")
		var packed map[string][]string
		for who, user := range cloneReadersAskers() {
			clones := ac.clonesStore(user, key).Verdict == Clones
			commits := kept
			if clones {
				if packed == nil {
					packed = cloneReadersPacked(t, ac, key)
				}
				commits = packed
			}
			refused := cloneReadersRefused(ac, user, key, commits)
			switch {
			case clones && refused != "":
				t.Errorf("%s clones %q but can't see %s in its history", who, key, refused)
			case !clones && refused == "" && !known[who+" "+string(key)]:
				t.Errorf("%s sees all of %q's history but doesn't clone it", who, key)
			case known[who+" "+string(key)] && (clones || refused != ""):
				t.Errorf("%s at %q, listed as known: clones %v, can't see %q", who, key, clones, refused)
			}
		}
	}
}

// Main's task lists and task files, now and in the past, are read only by
// a name with an account that isn't disabled: not by a visitor, a name
// with none, or Zonewiki's own "" (a door never asks for those; one that
// did would be told nothing), though the pages beside them are main's to
// every reader. alice, with her account, reads them all. carol's is
// disabled (Member refuses her everywhere, main too, before hasAccount
// is asked: its Disabled half can't be pinned from here).
func TestHistoryTasksNeedAnAccount(t *testing.T) {
	ac := cloneReadersAccess(t)
	if u := ac.Settings().Users["carol"]; u == nil || !u.Disabled {
		t.Fatalf("carol isn't disabled: %+v", u)
	}
	sha := cloneReadersGit(t, filepath.Join(ac.Cfg.Data, "main"), "", "rev-parse", "HEAD")
	for _, user := range []Asker{AsUser(store.Visitor), AsUser("stranger"), {}, AsUser("carol")} {
		for _, rel := range []string{"main/_tasks/open.md", "main/_tasks/files/t1/scan.png"} {
			if ac.CanSeeInHistoryAt(user, rel, sha) || ac.CanSeeInHistory(user, rel) || ac.CanSeePath(user, rel) || ac.PastSeer(user).At(rel, sha) {
				t.Errorf("%q sees %s", user.Name, rel)
			}
		}
	}
	for _, rel := range []string{"main/_tasks/open.md", "main/_tasks/files/t1/scan.png", "main/new.md"} {
		if !ac.CanSeeInHistoryAt(AsUser("alice"), rel, sha) || !ac.PastSeer(AsUser("alice")).At(rel, sha) {
			t.Errorf("alice doesn't see %s", rel)
		}
	}
}
