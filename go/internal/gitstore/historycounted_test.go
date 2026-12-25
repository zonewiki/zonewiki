package gitstore

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A page's history with its lines counted (Log with Lines): what its two
// gits, the walk that counts and the log of the walk's ids, hand out.

// historyCountedRepo: a repository of the hash format (sha1, sha256): p.md
// written, changed on a side line and on main, the two merged with a text
// of its own and other.md beside it, then changed again; its folder, its
// store and p.md's versions, newest first (the side's before main's).
func historyCountedRepo(t *testing.T, format string) (string, *Store, []storage.Version) {
	t.Helper()
	dir := t.TempDir()
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	git := func(args ...string) string { return historyGitRun(t, dir, "alice", at, args...) }
	var vs []storage.Version
	commit := func(text string) {
		at = at.Add(time.Hour)
		historyGitWrite(t, dir, "main/p.md", text)
		git("add", "-A")
		git("commit", "-q", "-m", "p")
		vs = append([]storage.Version{storage.Version(git("rev-parse", "HEAD"))}, vs...)
	}
	git("init", "-q", "-b", "main", "--object-format="+format)
	git("config", "gc.auto", "0")
	historyGitWrite(t, dir, ".gitattributes", "*.md -diff\n")
	commit("one\n")
	git("checkout", "-q", "-b", "side")
	git("checkout", "-q", "main")
	commit("one\nmain\n")
	git("checkout", "-q", "side")
	commit("one\nside\n")
	git("checkout", "-q", "main")
	git("merge", "-q", "-s", "ours", "--no-commit", "side")
	historyGitWrite(t, dir, "main/other.md", "o\n")
	commit("one\nmain\nside\n")
	commit("one\nmain\nside\nlast\n")
	st, err := Open(dir, storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return dir, st, vs
}

// historyCountedIDs: the versions Log hands out for ask, and its error.
func historyCountedIDs(t *testing.T, h storage.History, ask storage.LogAsk) (ids []storage.Version, err error) {
	t.Helper()
	err = h.Log(t.Context(), ask, func(c storage.Change) bool { ids = append(ids, c.ID); return true })
	return ids, err
}

// historyCountedGit: a git first on PATH that where one of its arguments
// is arg runs the shell's words instead, GIT in them the real git.
func historyCountedGit(t *testing.T, arg, words string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in " + arg + ") " + strings.ReplaceAll(words, "GIT", real) + "; exit $?;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// historyCountedAsk: a page's history, as its page asks it.
var historyCountedAsk = storage.LogAsk{Rel: "main/p.md", Files: true, Moves: true, Lines: true}

// A page's history costs two gits whatever its length, with a merge in it
// too, in a repository of either hash: the lines counted of its own text,
// a merge's files those Change says, none of its lines counted.
func TestGitstorePageHistoryRunsTwoGits(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			_, st, vs := historyCountedRepo(t, format)
			runs := historyGitCounting(t, "")
			var got []storage.Change
			if err := st.Log(t.Context(), historyCountedAsk, func(c storage.Change) bool { got = append(got, c); return true }); err != nil {
				t.Fatal(err)
			}
			if r := runs(); len(r) != 2 {
				t.Errorf("ran %d gits, want 2: %q", len(r), r)
			}
			if len(got) != len(vs) {
				t.Fatalf("%d versions, want %d", len(got), len(vs))
			}
			for i, added := range []int{1, 0, 1, 1, 1} {
				want, err := st.Change(t.Context(), vs[i])
				if err != nil {
					t.Fatal(err)
				}
				for j := range want.Files {
					if want.Files[j].Rel == "main/p.md" {
						want.Files[j].Added = added
					}
				}
				if !reflect.DeepEqual(got[i], want) {
					t.Errorf("version %d: %+v, want %+v", i, got[i], want)
				}
			}
		})
	}
}

// The empty tree's id a count's git is given without asking for it is
// git's own, in a repository of either hash, and asked of git where HEAD's
// files don't tell the hash (no commit yet).
func TestGitstoreCountsWithTheEmptyTreeOfItsHash(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		_, st, _ := historyCountedRepo(t, format)
		want, err := st.ownTextEnv(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got, err := st.countEnv(t.Context()); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q %v, want %q", format, got, err, want)
		}
		historyGitRun(t, st.root, "x", time.Now(), "symbolic-ref", "HEAD", "refs/heads/none")
		if got, err := st.countEnv(t.Context()); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s, no commit: %q %v, want %q", format, got, err, want)
		}
	}
}

// Where either git of a page's history fails or answers short, the history
// is an error, never a shorter one: the walk that dies on its way, the
// log of its ids that skips one, gives another, or gives none.
func TestGitstorePageHistoryCutShortFails(t *testing.T) {
	for name, c := range map[string]struct{ arg, words string }{
		"the walk dies":    {"--numstat", `GIT "$@" | head -c 42; exit 128`}, // its first id whole, no more
		"it is killed":     {"--numstat", `GIT "$@" | head -c 42; kill -9 $$`},
		"skips one":        {"--no-walk=unsorted", `sed 1d | GIT "$@"`},
		"skips the last":   {"--no-walk=unsorted", `sed '$d' | GIT "$@"`},
		"gives another":    {"--no-walk=unsorted", `{ sed 1d; echo OTHER; } | GIT "$@"`},
		"gives none":       {"--no-walk=unsorted", `cat >/dev/null`},
		"fails at its end": {"--no-walk=unsorted", `GIT "$@"; exit 128`},
	} {
		t.Run(name, func(t *testing.T) {
			dir, st, _ := historyCountedRepo(t, "sha1")
			historyGitWrite(t, dir, "main/q.md", "q\n")
			historyGitRun(t, dir, "x", time.Now(), "add", "-A")
			historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "another's")
			other := historyGitRun(t, dir, "x", time.Now(), "rev-parse", "HEAD")
			historyCountedGit(t, c.arg, strings.ReplaceAll(c.words, "OTHER", other))
			if ids, err := historyCountedIDs(t, st, historyCountedAsk); err == nil || errors.Is(err, storage.ErrNoVersion) {
				t.Errorf("%d versions, %v; want git's failure", len(ids), err)
			}
		})
	}
}

// HEAD moved between the two gits (a commit, a reset) changes nothing of
// the history the first began: its versions, all of them.
func TestGitstorePageHistoryWhereHEADMovesMeanwhile(t *testing.T) {
	_, st, vs := historyCountedRepo(t, "sha1")
	historyCountedGit(t, "--no-walk=unsorted", "GIT update-ref HEAD "+string(vs[len(vs)-1])+` && GIT "$@"`)
	if ids, err := historyCountedIDs(t, st, historyCountedAsk); err != nil || !slices.Equal(ids, vs) {
		t.Errorf("%q %v, want %q", ids, err, vs)
	}
	if head, err := st.Head(t.Context()); err != nil || head != vs[len(vs)-1] {
		t.Errorf("HEAD %q %v: not moved", head, err)
	}
}

// A page's history with nothing to list is empty, no error: a repository
// without a commit, a page never there (never every version of the wiki);
// up to a version that is none it is ErrNoVersion, and where HEAD names a
// branch not made beside others git's failure, never empty.
func TestGitstorePageHistoryOfNothing(t *testing.T) {
	t.Parallel()
	h, _ := historyGitMake(t, storagetest.Rules(), nil, map[string]string{"main/p.md": "p\n"})
	if ids, err := historyCountedIDs(t, h, historyCountedAsk); err != nil || len(ids) != 0 {
		t.Errorf("no commit yet: %q %v, want none", ids, err)
	}
	dir, st, vs := historyCountedRepo(t, "sha1")
	never := historyCountedAsk
	never.Rel = "main/never.md"
	if ids, err := historyCountedIDs(t, st, never); err != nil || len(ids) != 0 {
		t.Errorf("a page never there: %q %v, want none", ids, err)
	}
	tree := historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(vs[0])+"^{tree}")
	for _, upto := range []string{tree, strings.Repeat("1", 40), "1111111"} {
		ask := historyCountedAsk
		ask.Upto = storage.Version(upto)
		if ids, err := historyCountedIDs(t, st, ask); !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("up to %s: %q %v, want ErrNoVersion", upto, ids, err)
		}
	}
	historyGitRun(t, dir, "x", time.Now(), "symbolic-ref", "HEAD", "refs/heads/none")
	if ids, err := historyCountedIDs(t, st, historyCountedAsk); err == nil || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("HEAD on no branch beside others: %q %v, want git's failure", ids, err)
	}
}
