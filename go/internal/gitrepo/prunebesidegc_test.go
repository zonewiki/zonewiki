package gitrepo

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// pruneBesideRepo: a repository whose one pack, all of it older than
// PruneAfter, holds beside the history a blob and a commit that nothing
// reaches, as a Join leaves them: larger than the pack a prune makes of the
// rest, so a gc that keeps the largest pack keeps this one. Two commits are
// loose. It returns the pack, the blob's text and the commit's id.
func pruneBesideRepo(t *testing.T) (r Repo, old, text, commit string) {
	t.Helper()
	r = pruneRepo(t)
	for i := range 300 { // hardly compressed, so this pack is the largest
		text += fmt.Sprintf("%x\n", sha256.Sum256([]byte{byte(i), byte(i >> 8)}))
	}
	blob := pruneLoose(t, r, text)
	commit = strings.TrimSpace(must(t, r, Call{}, "-c", "user.name=a", "-c", "user.email=a@example.org", "commit-tree", "-m", "nothing reaches this", "HEAD^{tree}"))
	ids := must(t, r, Call{}, "rev-list", "--objects", "--all", "--no-object-names") + blob + "\n" + commit + "\n"
	must(t, r, Call{Input: ids}, "pack-objects", "-q", filepath.Join(r.packDir(), "pack"))
	must(t, r, Call{}, "prune-packed")
	commitFiles(t, r, Call{}, 100, 2)
	pruneAgeAll(t, r) // after git add, which touches a pack that has its blob
	packs := packsOf(t, r)
	if len(packs) != 1 {
		t.Fatalf("packs %q, want one", packs)
	}
	return r, packs[0], text, commit
}

// pruneBesideRefused: a prune of r is refused with an error that says want,
// the old pack is still there and the history whole.
func pruneBesideRefused(t *testing.T, r Repo, old, want string) {
	t.Helper()
	_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if res.Code == 0 || !strings.Contains(res.Stderr, want) || !slices.Contains(packsOf(t, r), old) {
		t.Errorf("prune %+v, want one refused over %q; packs %q, before %q", res, want, packsOf(t, r), old)
	}
	besideGCWhole(t, r)
}

// A gc that keeps the largest old pack, begun while the prune still reads
// with its new packs in place, takes those new ones: the prune looks for a
// gc after its last reading, or the old pack goes as well and with it the
// history. The gc runs whole here after that reading, the second --cruft.
func TestAPruneKeepsTheHistoryBesideAGCBegunWhileItReads(t *testing.T) {
	for _, sync := range []bool{false, true} {
		r, _, _, _ := pruneBesideRepo(t)
		r.Sync = sync
		pruneSyncSeen(t, r, func() error { return nil })
		ran := filepath.Join(t.TempDir(), "ran")
		wrapped, _ := pruneWrapped(t, r, `last=no
case "$*" in pack-objects*--cruft*) echo >> "`+ran+`-readings"; last=$(wc -l < "`+ran+`-readings") ;; esac
if [ "$last" = 2 ]; then
	real=$(sed -n 's/^GIT_EXEC_PATH=.* exec "\([^"]*\)".*/\1/p' "$0")
	unset GIT_EXEC_PATH
	"$real" "$@"; code=$?
	"$real" gc -q --keep-largest-pack >&2 && : > "`+ran+`"
	exit $code
fi`)
		_, res := wrapped.PruneUnreachable(context.Background(), time.Minute, time.Now())
		if _, err := os.Stat(ran); err != nil {
			t.Errorf("sync %v: no gc ran, the test shows nothing (%v); prune %+v", sync, err, res)
		}
		besideGCWhole(t, r)
	}
}

// A gc that came while the first repack read is seen before anything is
// removed, where nothing is synced too.
func TestAPruneSeesAGCBegunDuringItsRepack(t *testing.T) {
	for _, sync := range []bool{false, true} {
		r, old, _, _ := pruneBesideRepo(t)
		r.Sync = sync
		pruneSyncSeen(t, r, func() error { return nil })
		wrapped, _ := pruneWrapped(t, r, `[ "$1" = pack-objects ] && echo "1 elsewhere" > "$p/../../gc.pid"`)
		pruneBesideRefused(t, wrapped, old, "gc.pid")
	}
	// One that came while what is reached was packed is seen before the repack
	// begins.
	r, old, _, _ := pruneBesideRepo(t)
	joinAgainAfter(t, "pack-objects", `echo "1 elsewhere" > "`+filepath.Join(r.Dir, ".git", "gc.pid")+`"`)
	pruneBesideRefused(t, r, old, "gc.pid")
}

// What another git does while the new packs are synced (the second sync, the
// first is of what is reached alone), and is through before the prune looks: a gc that kept the old pack and took the new one;
// a blob or a commit out of the old pack that is wanted again, which the new
// packs left out as too old. The old pack stays each time.
func TestAPruneKeepsAnOldPackThatIsNeededAgain(t *testing.T) {
	for _, c := range []struct {
		name, want string
		do         func(t *testing.T, r Repo, text, commit string)
	}{
		{"a gc took the new pack", "pack", func(t *testing.T, r Repo, _, _ string) {
			must(t, r, Call{}, "gc", "-q", "--keep-largest-pack")
		}},
		{"a blob written again", "came or changed meanwhile", func(t *testing.T, r Repo, text, _ string) {
			must(t, r, Call{Input: text}, "hash-object", "-w", "--stdin")
		}},
		{"a branch at the old commit", "came or changed meanwhile", func(t *testing.T, r Repo, _, commit string) {
			must(t, r, Call{}, "branch", "again", commit)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, old, text, commit := pruneBesideRepo(t)
			r.Sync = true
			syncs := 0
			pruneSyncSeen(t, r, func() error {
				if syncs++; syncs == 2 {
					c.do(t, r, text, commit)
				}
				return nil
			})
			pruneBesideRefused(t, r, old, c.want)
		})
	}
}

// A repository left to its owner has nothing packed away, joined, pruned or
// removed, a stopped git's old files neither, and commits still go there: one
// whose .git is a file or a link, one whose .git is a folder but whose objects
// are another's, and one whose owner forbids git to remove
// objects (others may borrow them), of which git repack without -d and
// Zonewiki's own removals know nothing, also where a file git doesn't ask for it
// says otherwise. Nor one where that can't be told.
func TestARepositoryLeftAlone(t *testing.T) {
	const cantTell = "can't be told"
	for name, c := range map[string]struct {
		precious []string // extensions.preciousObjects, "": without a value
		config   string   // more of .git/config; .git/no and .git/config.worktree say it is false
		git      func(t *testing.T, r Repo) string
		want     string
	}{
		".git a file": {nil, "", pruneGitFile, ErrLeftAlone.Error()},
		".git a link": {nil, "", pruneGitLink, ErrLeftAlone.Error()},
		"commondir": {nil, "", pruneShared(func(git, of string) error {
			return errors.Join(os.RemoveAll(filepath.Join(git, "objects")), os.RemoveAll(filepath.Join(git, "refs")),
				os.WriteFile(filepath.Join(git, "commondir"), []byte(of+"\n"), 0o600))
		}), ErrLeftAlone.Error()},
		"objects a link":              {nil, "", pruneShared(pruneLinked("objects")), ErrLeftAlone.Error()},
		"the packs' folder a link":    {nil, "", pruneShared(pruneLinked("objects/pack")), ErrLeftAlone.Error()},
		"a loose folder a link":       {nil, "", pruneShared(pruneLinked("objects/??")), ErrLeftAlone.Error()},
		"precious objects":            {[]string{"true"}, "", nil, ErrLeftAlone.Error()},
		"precious, no value":          {[]string{""}, "", nil, ErrLeftAlone.Error()},
		"precious, set again":         {[]string{"false", "yes"}, "", nil, ErrLeftAlone.Error()},
		"precious, not by an include": {[]string{"true"}, "[include]\n\tpath = no\n", nil, ErrLeftAlone.Error()},
		"precious, not by a worktree": {[]string{"true"}, "[extensions]\n\tworktreeConfig\n", nil, ErrLeftAlone.Error()},
		"precious, HEAD emptied": {[]string{"true"}, "", func(t *testing.T, r Repo) string {
			mendIndexWrite(t, filepath.Join(r.Dir, ".git", "HEAD"), nil)
			return r.Dir
		}, cantTell},
		"config emptied": {nil, "", func(t *testing.T, r Repo) string {
			mendIndexWrite(t, filepath.Join(r.Dir, ".git", "config"), nil)
			return r.Dir
		}, cantTell},
		"objects unreadable": {nil, "", func(t *testing.T, r Repo) string {
			objects := filepath.Join(r.Dir, ".git", "objects")
			if err := os.Chmod(objects, 0o300); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(objects, 0o700) })
			if _, err := os.ReadDir(objects); err == nil {
				t.Skip("this user reads any folder")
			}
			return r.Dir
		}, cantTell},
		"precious, included": {nil, "[include]\n\tpath = yes\n", func(t *testing.T, r Repo) string {
			mendIndexWrite(t, filepath.Join(r.Dir, ".git", "yes"), []byte("[extensions]\n\tpreciousObjects = true\n"))
			return r.Dir
		}, ErrLeftAlone.Error()},
		"precious or not":      {[]string{"maybe"}, "", nil, cantTell},
		"an unknown extension": {[]string{"true"}, "[core]\n\trepositoryFormatVersion = 1\n[extensions]\n\tstrange\n", nil, cantTell},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, _, _ := pruneBesideRepo(t)
			must(t, r, Call{}, "repack", "-q")
			pruneAgeAll(t, r)
			joined, res := r.Join(context.Background(), time.Minute, &sync.Mutex{})
			if res.Code != 0 || len(joined.Old) != 2 {
				t.Fatalf("the join: %+v, to drop %q", res, joined.Old)
			}
			temp, old := filepath.Join(r.packDir(), "tmp_pack_old"), time.Now().Add(-2*tempsStale)
			if err := errors.Join(os.WriteFile(temp, nil, 0o600), os.Chtimes(temp, old, old)); err != nil {
				t.Fatal(err)
			}
			left := Repo{Dir: r.Dir, Env: r.Env, Sync: true}
			pruneBesidePrecious(t, r, c.precious, c.config)
			if c.git != nil {
				left.Dir = c.git(t, r)
			}
			names, loose := pruneNames(r), pruneLooseFiles(r)
			for step, run := range map[string]func() Result{
				"the start's prune": func() Result {
					_, res := left.PruneUnreachable(context.Background(), time.Minute, time.Now())
					return res
				},
				"a join": func() Result {
					_, res := left.Join(context.Background(), time.Minute, &sync.Mutex{})
					return res
				},
				"a drop":                   func() Result { return left.Drop(joined) },
				"the packed loose objects": func() Result { return left.Prune(context.Background(), time.Minute) },
			} {
				if res := run(); res.Code == 0 || !strings.Contains(res.Stderr, c.want) {
					t.Errorf("%s: %+v, want it refused with %q", step, res, c.want)
				}
				if after := pruneNames(r); !slices.Equal(after, names) || pruneLooseFiles(r) != loose {
					t.Errorf("%s: the packs' folder %q, before %q; %d loose objects, before %d", step, after, names, pruneLooseFiles(r), loose)
				}
			}
			if c.want == cantTell { // git itself fails there
				return
			}
			commitFiles(t, left, Call{}, 200, 1)
			must(t, r, Call{}, "fsck", "--full")
		})
	}
	r, old, _, _ := pruneBesideRepo(t)
	pruneBesidePrecious(t, r, []string{"false"}, "")
	if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code != 0 || slices.Contains(packsOf(t, r), old) {
		t.Errorf("not precious: prune %+v, packs %q", res, packsOf(t, r))
	}
}

// pruneBesidePrecious: extensions.preciousObjects written into r's config, a
// line for each of values, then more; "false" in .git/no and
// .git/config.worktree, which git reads only where more names them.
func pruneBesidePrecious(t *testing.T, r Repo, values []string, more string) {
	t.Helper()
	config := filepath.Join(r.Dir, ".git", "config")
	text, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"no", "config.worktree"} {
		if err := os.WriteFile(filepath.Join(r.Dir, ".git", name), []byte("[extensions]\n\tpreciousObjects = false\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range values {
		text = append(text, "[extensions]\n\tpreciousObjects"...)
		if v != "" {
			text = append(text, " = "+v...)
		}
		text = append(text, '\n')
	}
	if err := os.WriteFile(config, append(text, more...), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Regression: the prune's repack had its first pack under a temporary name
// until its end. Another git removed the loose copies over it, repack's second
// pack-objects then died for want of them (here it is held while the other git
// runs, and dies after), repack took its first pack away, and what was loose
// before, here the whole history, was gone. It is in a pack with a finished
// name by then, and not in repack's own once more; the next prune goes through and leaves one pack.
func TestAPruneThatFailsBesideAnotherGitsRepackKeepsTheHistory(t *testing.T) {
	for _, other := range []string{"prune-packed -q", "repack -d -q"} {
		t.Run(other, func(t *testing.T) {
			whole := pruneRepo(t)
			old := pruneLoose(t, whole, "old loose\n")
			pruneAgeAll(t, whole)
			ran := filepath.Join(t.TempDir(), "ran")
			r, _ := pruneWrapped(t, whole, `case "$*" in pack-objects*--cruft*)
	real=$(sed -n 's/^GIT_EXEC_PATH=.* exec "\([^"]*\)".*/\1/p' "$0")
	(unset GIT_EXEC_PATH; "$real" `+other+` >&2 && { ls "$p"/.tmp-*.pack 2>/dev/null; :; } > "`+ran+`")
	echo "fatal: unable to add cruft objects" >&2; exit 128 ;;
esac`)
			_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
			temps, err := os.ReadFile(ran)
			if err != nil || res.Code == 0 || !strings.Contains(res.Stderr, "cruft objects") {
				t.Errorf("the other git didn't run or the prune didn't fail, the test shows nothing (%v); prune %+v", err, res)
			}
			if len(temps) != 0 {
				t.Errorf("repack packed the history again: %s", temps)
			}
			must(t, whole, Call{}, "fsck", "--full")
			r.Env = whole.Env
			if _, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now()); res.Code != 0 || pruneHas(whole, old) || len(packsOf(t, whole)) != 1 {
				t.Errorf("the next prune %+v; the old blob there: %v, packs %q, want one", res, pruneHas(whole, old), packsOf(t, whole))
			}
			must(t, whole, Call{}, "fsck", "--full")
		})
	}
}

// pruneGitLink: a folder whose .git is a link to r's.
func pruneGitLink(t *testing.T, r Repo) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(r.Dir, ".git"), filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// pruneShared: a new repository, its git folder bent by share to have the
// objects of r's git folder, of.
func pruneShared(share func(git, of string) error) func(t *testing.T, r Repo) string {
	return func(t *testing.T, r Repo) string {
		t.Helper()
		space := repo(t)
		if err := share(filepath.Join(space.Dir, ".git"), filepath.Join(r.Dir, ".git")); err != nil {
			t.Fatal(err)
		}
		return space.Dir
	}
}

// pruneLinked: pruneShared's share by a link in place of each folder of of
// that pattern names.
func pruneLinked(pattern string) func(git, of string) error {
	return func(git, of string) error {
		dirs, err := filepath.Glob(filepath.Join(of, pattern))
		if len(dirs) == 0 {
			return errors.Join(err, fmt.Errorf("no %s in %s", pattern, of))
		}
		for _, dir := range dirs {
			at := filepath.Join(git, strings.TrimPrefix(dir, of))
			if err := errors.Join(os.RemoveAll(at), os.Symlink(dir, at)); err != nil {
				return err
			}
		}
		return nil
	}
}

// pruneGitFile: a folder whose .git is a file that names r's repository.
func pruneGitFile(t *testing.T, r Repo) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+filepath.Join(r.Dir, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}
