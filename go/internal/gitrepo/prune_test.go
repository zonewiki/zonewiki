package gitrepo

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// pruneOld: older than PruneAfter, by a week.
const pruneOld = PruneAfter + 7*24*time.Hour

// pruneRepo: a repository of one commit of 40 files (42 objects), so a
// few objects that reach nothing stay under a tenth of them.
func pruneRepo(t *testing.T) Repo {
	t.Helper()
	r := repo(t)
	commitFiles(t, r, Call{}, 0, 40)
	return r
}

// pruneLoose: a loose blob of text that nothing reaches, its id.
func pruneLoose(t *testing.T, r Repo, text string) string {
	t.Helper()
	return strings.TrimSpace(must(t, r, Call{Input: text}, "hash-object", "-w", "--stdin"))
}

// prunePacked: a blob of text that nothing reaches, in a pack of its own
// and not loose, its id.
func prunePacked(t *testing.T, r Repo, text string) string {
	t.Helper()
	blob := pruneLoose(t, r, text)
	must(t, r, Call{Input: blob + "\n"}, "pack-objects", "-q", filepath.Join(r.packDir(), "pack"))
	must(t, r, Call{}, "prune-packed")
	return blob
}

// pruneAgeAll: every loose object and pack of r made older than PruneAfter
// (their files' times, which git reads for an object's age).
func pruneAgeAll(t *testing.T, r Repo) {
	t.Helper()
	then := time.Now().Add(-pruneOld)
	objects := filepath.Join(r.Dir, ".git", "objects")
	err := filepath.WalkDir(objects, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Chtimes(path, then, then)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// pruneHas: r holds the object id.
func pruneHas(r Repo, id string) bool {
	return r.Run(context.Background(), Call{Timeout: time.Minute}, "cat-file", "-e", id).Code == 0
}

// An object nothing reaches is taken away once it is older than
// PruneAfter, loose (prune's --expire) and packed (repack's
// --cruft-expiration) alike, by the one cutoff; a younger one stays, its
// age kept in the cruft pack, and goes at a prune past its time. What the
// index or a reflog names stays, however old, and so does HEAD's history.
func TestPruneUnreachableTakesTheOldAndKeepsWhatIsNamed(t *testing.T) {
	r := pruneRepo(t)
	oldLoose, oldPacked := pruneLoose(t, r, "old loose\n"), prunePacked(t, r, "old packed\n")
	commitFiles(t, r, Call{}, 100, 1)
	reflogged := strings.TrimSpace(must(t, r, Call{}, "rev-parse", "HEAD"))
	must(t, r, Call{}, "reset", "-q", "--hard", "HEAD~1")
	if err := os.WriteFile(filepath.Join(r.Dir, "staged.txt"), []byte("only staged\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	must(t, r, Call{}, "add", "staged.txt")
	staged := strings.TrimSpace(must(t, r, Call{}, "rev-parse", ":staged.txt"))
	pruneAgeAll(t, r)
	freshLoose, freshPacked := pruneLoose(t, r, "fresh loose\n"), prunePacked(t, r, "fresh packed\n")
	head := strings.TrimSpace(must(t, r, Call{}, "rev-parse", "HEAD"))

	p, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if res.Code != 0 || p.Graph.Code != 0 {
		t.Fatalf("prune: %+v", res)
	}
	for id, want := range map[string]bool{oldLoose: false, oldPacked: false, freshLoose: true, freshPacked: true, reflogged: true, staged: true, head: true} {
		if pruneHas(r, id) != want {
			t.Errorf("%s kept: %v, want %v", id, !want, want)
		}
	}
	if p.Objects-p.Left != 2 || p.Objects-p.Reachable != 4 {
		t.Errorf("counted %+v: 2 of 4 unreachable objects to go", p)
	}
	p, res = r.PruneUnreachable(context.Background(), time.Minute, time.Now().Add(PruneAfter+time.Hour))
	if res.Code != 0 || pruneHas(r, freshLoose) || pruneHas(r, freshPacked) || !pruneHas(r, reflogged) || !pruneHas(r, staged) {
		t.Errorf("a prune past their time: %+v, fresh ones kept %v %v", res, pruneHas(r, freshLoose), pruneHas(r, freshPacked))
	}
	must(t, r, Call{}, "fsck", "--no-progress", "--no-dangling")
}

// Where a check fails, or a step, nothing is taken away: a ref naming an
// object that isn't there, a HEAD on no branch or on a branch with no
// commit yet, more than a tenth of the objects reaching nothing, a repack
// that can't write, the time run out.
func TestPruneUnreachableTakesNothingWhereAStepFails(t *testing.T) {
	cases := map[string]struct {
		setUp   func(t *testing.T, r Repo)
		timeout time.Duration
		says    string
	}{
		"a broken ref": {setUp: func(t *testing.T, r Repo) {
			path := filepath.Join(r.Dir, ".git", "refs", "heads", "broken")
			if err := os.WriteFile(path, []byte(strings.Repeat("1", 40)+"\n"), 0o666); err != nil {
				t.Fatal(err)
			}
		}},
		"a detached HEAD": {setUp: func(t *testing.T, r Repo) { must(t, r, Call{}, "checkout", "-q", "--detach") },
			says: "HEAD names no branch"},
		"an unborn branch": {setUp: func(t *testing.T, r Repo) { must(t, r, Call{}, "checkout", "-q", "--orphan", "new") },
			says: "HEAD names no branch"},
		"much reaching nothing": {setUp: func(t *testing.T, r Repo) {
			for i := range 5 {
				pruneLoose(t, r, strings.Repeat("x", i+1))
			}
		}, says: "6 of 48 objects reach nothing"},
		"out of time": {timeout: time.Nanosecond},
		"a repack that can't write": {setUp: func(t *testing.T, r Repo) {
			if err := os.Chmod(r.packDir(), 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(r.packDir(), 0o755) })
			if f, err := os.Create(filepath.Join(r.packDir(), "probe")); err == nil {
				f.Close()
				t.Skip("the pack folder is writable all the same (root)")
			}
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := pruneRepo(t)
			old := pruneLoose(t, r, "old loose\n")
			pruneAgeAll(t, r)
			if c.setUp != nil {
				c.setUp(t, r)
			}
			timeout := c.timeout
			if timeout == 0 {
				timeout = time.Minute
			}
			_, res := r.PruneUnreachable(context.Background(), timeout, time.Now())
			if res.Code == 0 || !pruneHas(r, old) || !strings.Contains(res.Stderr, c.says) {
				t.Errorf("prune: %+v, the old blob kept %v, want it kept and the prune failed (%q)", res, pruneHas(r, old), c.says)
			}
		})
	}
}

// pruneWrapped: r with a git of its own for the commands git starts itself
// (GIT_EXEC_PATH), which runs shell before the real git for a pack-objects
// (shell's $1 is the command, $p the pack folder), and the folder it is in.
func pruneWrapped(t *testing.T, r Repo, shell string) (Repo, string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	realExec := strings.TrimSpace(must(t, r, Call{}, "--exec-path"))
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\np=%q\n%s\nGIT_EXEC_PATH=%q exec %q \"$@\"\n", r.packDir(), shell, realExec, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Env = append(slices.Clone(r.Env), "GIT_EXEC_PATH="+dir)
	return r, dir
}

// pruneNames: the names in r's pack folder.
func pruneNames(r Repo) []string {
	entries, _ := os.ReadDir(r.packDir())
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// A prune out of time stops git's own children too (repack's
// pack-objects): left running, one finished a .tmp- pack git reads as a
// pack, a later prune-packed took the loose copies, and removeStaleTemps
// took that pack a day later, the objects with it. Nothing new comes into the
// pack folder once the prune has said it ran out of time, and what is there is
// the pack of what is reached at most, whole before the repack began.
func TestPruneUnreachableOutOfTimeStopsGitsChildren(t *testing.T) {
	r := pruneRepo(t)
	pruneLoose(t, r, "nothing reaches this\n")
	pruneAgeAll(t, r)
	pruneLoose(t, r, "young, so the held child has a cruft pack to write\n")
	wrapped, _ := pruneWrapped(t, r, `case "$*" in pack-objects*--cruft*) sleep 2 ;; esac`)
	_, res := wrapped.PruneUnreachable(context.Background(), time.Second, time.Now())
	ended := pruneNames(r)
	time.Sleep(3 * time.Second)
	if res.Code != TimedOut || !slices.Equal(pruneNames(r), ended) || len(packsOf(t, r)) > 1 || slices.ContainsFunc(ended, func(n string) bool { return !packNamed(n) }) {
		t.Errorf("prune %+v; pack folder %v, as it ended %v", res, pruneNames(r), ended)
	}
}

// A repack that fails takes its temp files along (as large as the
// repository), not a day later; one from before it began stays for
// removeStaleTemps, and a temp pack with its index (one git reads) is
// never taken: its objects may be in no other place.
func TestPruneUnreachableTakesItsOwnTempsAfterAFailedRepack(t *testing.T) {
	r := pruneRepo(t)
	earlier := filepath.Join(r.packDir(), "tmp_pack_earlier")
	if err := os.WriteFile(earlier, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	blob := pruneLoose(t, r, "in a temp pack\n")
	readable := filepath.Join(r.packDir(), ".tmp-1-pack-"+strings.TrimSpace(must(t, r, Call{Input: blob + "\n"}, "pack-objects", "-q", filepath.Join(r.packDir(), ".tmp-1-pack"))))
	hour := time.Now().Add(-time.Hour)
	for _, f := range []string{earlier, readable + ".pack", readable + ".idx"} {
		_ = os.Chtimes(f, hour, hour)
	}
	old := pruneLoose(t, r, "old enough to go\n") // so the repack runs
	then := time.Now().Add(-pruneOld)
	_ = os.Chtimes(filepath.Join(r.Dir, ".git", "objects", old[:2], old[2:]), then, then)
	wrapped, _ := pruneWrapped(t, r, `[ "$1" = pack-objects ] && { : > "$p/tmp_pack_cut"; exit 1; }`)
	_, res := wrapped.PruneUnreachable(context.Background(), time.Minute, time.Now())
	names := pruneNames(r)
	if res.Code == 0 || slices.Contains(names, "tmp_pack_cut") || !slices.Contains(names, "tmp_pack_earlier") ||
		!slices.Contains(names, filepath.Base(readable)+".pack") {
		t.Errorf("prune %+v; pack folder %v", res, names)
	}
	day := time.Now().Add(-2 * tempsStale)
	for _, f := range []string{earlier, readable + ".pack", readable + ".idx"} {
		_ = os.Chtimes(f, day, day)
	}
	r.removeStaleTemps()
	if names := pruneNames(r); slices.Contains(names, "tmp_pack_earlier") || !slices.Contains(names, filepath.Base(readable)+".pack") || !slices.Contains(names, filepath.Base(readable)+".idx") {
		t.Errorf("a day later: %v, want the temp pack with its index kept", names)
	}
}

// A git without cruft packs (older than 2.37: its repack and pack-objects
// refuse --cruft with their usage, 129) is said in words that name the
// version, before a pack is written: each start would write the whole
// history again.
func TestPruneUnreachableNamesTheGitItNeeds(t *testing.T) {
	r := pruneRepo(t)
	pruneLoose(t, r, "nothing reaches this\n")
	pruneAgeAll(t, r)
	joinAgainAfter(t, "pack-objects", "case \"$*\" in *--cruft*) echo \"error: unknown option \\`cruft'\" >&2; code=129 ;; esac")
	_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if packs := packsOf(t, r); res.Code == 0 || !strings.Contains(res.Stderr, "git 2.37") || len(packs) != 0 {
		t.Errorf("prune on an old git: %+v, packs %v", res, packs)
	}
}

// Where nothing unreachable is old enough to go (here one young loose
// blob, as a git writing beside the start leaves before its index names
// it) the prune stops after its checks: the loose objects stay, and so do
// their folders, which that git may have just made to write into.
func TestPruneUnreachableLeavesARepositoryWithNothingUnreachable(t *testing.T) {
	r := pruneRepo(t)
	pruneLoose(t, r, "a git beside it is writing this\n") // young, loose: nothing old enough to go
	before, _ := filepath.Glob(filepath.Join(r.Dir, ".git", "objects", "??"))
	if err := os.Mkdir(filepath.Join(r.Dir, ".git", "objects", "zz"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	after, _ := filepath.Glob(filepath.Join(r.Dir, ".git", "objects", "??"))
	if res.Code != 0 || len(after) != len(before)+1 || p.Left != p.Objects || len(packsOf(t, r)) != 0 {
		t.Errorf("prune %+v %+v; object folders %d, before %d and one empty; packs %v", res, p, len(after), len(before), packsOf(t, r))
	}
}

// pruneLooseFiles: how many loose objects r holds (their files).
func pruneLooseFiles(r Repo) int {
	files, _ := filepath.Glob(filepath.Join(r.Dir, ".git", "objects", "??", "*"))
	return len(files)
}

// The skip counts only the objects git prune -n names: not the young
// temp files a stopped repack left in the pack folder (it lists them
// too), which made an old packed blob look loose and young and kept it,
// nor the loose copies of packed objects (its dry prune-packed's "rm -f"
// lines, at any expiry), which made the prune run where nothing old was.
func TestPruneUnreachableCountsOnlyObjects(t *testing.T) {
	t.Run("young temps beside an old packed blob", func(t *testing.T) {
		r := pruneRepo(t)
		blob := prunePacked(t, r, "old packed\n")
		pruneAgeAll(t, r)
		for _, name := range []string{"tmp_pack_a", "tmp_pack_b"} {
			if err := os.WriteFile(filepath.Join(r.packDir(), name), []byte("x"), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
		if res.Code != 0 || pruneHas(r, blob) {
			t.Errorf("prune %+v; the old packed blob kept: %v", res, pruneHas(r, blob))
		}
	})
	t.Run("loose copies of packed objects", func(t *testing.T) {
		r := pruneRepo(t)
		must(t, r, Call{}, "repack", "-q")
		young := pruneLoose(t, r, "young\n")
		loose := pruneLooseFiles(r)
		_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
		if res.Code != 0 || pruneLooseFiles(r) != loose || len(packsOf(t, r)) != 1 || !pruneHas(r, young) {
			t.Errorf("prune %+v; loose %d of %d, packs %v: want it skipped", res, pruneLooseFiles(r), loose, packsOf(t, r))
		}
	})
}

// pruneCountFailing: a git first on PATH that writes a warning to stderr
// after the real git's answer to a prune -n whose arguments hold match.
func pruneCountFailing(t *testing.T, match string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *%q*) %q \"$@\"; echo 'warning: cut short' >&2; exit 0;; esac\nexec %q \"$@\"\n", match, real, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A count of the skip's that fails (a word on stderr, its lines perhaps
// cut short) is no reason to skip: the prune runs its repack, with its
// own checks, where only a young loose blob reaches nothing.
func TestPruneUnreachableRunsWhereACountFails(t *testing.T) {
	for name, match := range map[string]string{"by the cutoff": "prune -n --expire=2", "of every age": "prune -n --expire=now"} {
		t.Run(name, func(t *testing.T) {
			r := pruneRepo(t)
			pruneLoose(t, r, "young\n")
			pruneCountFailing(t, match)
			_, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
			if res.Code != 0 || len(packsOf(t, r)) == 0 {
				t.Errorf("prune %+v; packs %v: want the repack run", res, packsOf(t, r))
			}
		})
	}
}

// A commit-graph that can't be written anew after the prune is removed,
// the one file and the layers: left, it named a pruned commit (git fsck
// and commit-graph verify failed on it), and a next start that finds
// nothing old enough to go writes no graph over it.
func TestPruneUnreachableRemovesAGraphItCannotWriteAnew(t *testing.T) {
	r := pruneRepo(t)
	side := strings.TrimSpace(must(t, r, Call{}, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit-tree", "-p", "HEAD", "-m", "side", "HEAD^{tree}"))
	must(t, r, Call{}, "update-ref", "refs/heads/side", side)
	must(t, r, Call{}, "commit-graph", "write", "--reachable")
	must(t, r, Call{}, "update-ref", "-d", "refs/heads/side")
	pruneAgeAll(t, r)
	graphs := filepath.Join(r.Dir, ".git", "objects", "info", "commit-graphs")
	if err := os.WriteFile(graphs, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	p, res := r.PruneUnreachable(context.Background(), time.Minute, time.Now())
	if res.Code != 0 || p.Graph.Code == 0 || pruneHas(r, side) {
		t.Fatalf("prune %+v %+v; side kept %v", res, p, pruneHas(r, side))
	}
	if r.HasGraph() {
		t.Error("the graph naming the pruned commit is kept")
	}
	if _, err := os.Lstat(graphs); !os.IsNotExist(err) {
		t.Errorf("commit-graphs: %v", err)
	}
	must(t, r, Call{}, "fsck", "--no-progress", "--no-dangling")
}
