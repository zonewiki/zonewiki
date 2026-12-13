package gitrepo

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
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
