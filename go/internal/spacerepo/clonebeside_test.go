package spacerepo

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"zonewiki/internal/history"
)

// A clone beside the store's writes and upkeep (design-9 section 6,
// "Locks: none"): it takes no lock, and what runs beside it never makes
// it send a broken pack.

// cloneBesideGit: git run in dir, as cloneGit, for a goroutine of the
// test's own: its error is returned, not a fatal.
func cloneBesideGit(dir, in string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, cloneClientEnv(), strings.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// cloneBesideCommit: a commit on the branch of the repository in dir of a
// new file i, as the wiki commits (under its lock, commits), and every
// tenth a blob no commit takes, to give the prune something to take.
func cloneBesideCommit(dir string, commits *sync.Mutex, i int) error {
	commits.Lock()
	defer commits.Unlock()
	name := "beside" + strconv.Itoa(i) + ".md"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat(name+"\n", 50)), 0o666); err != nil {
		return err
	}
	for _, args := range [][]string{{"add", name}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", name}} {
		if _, err := cloneBesideGit(dir, "", args...); err != nil {
			return err
		}
	}
	if i%10 != 9 { // more than a tenth unreachable, and PruneUnreachable refuses
		return nil
	}
	_, err := cloneBesideGit(dir, "lost "+name, "hash-object", "-w", "--stdin")
	return err
}

// cloneBesideJoin: the packs of r made one, in the steps of the store's
// JoinPacks but for its sync; "" or what failed.
func cloneBesideJoin(r cloneSpace, commits *sync.Mutex) string {
	joined, res := r.Join(context.Background(), history.JoinTimeout, commits)
	if res.Code != 0 {
		return "Join: " + res.Stderr
	}
	if len(joined.Old) == 0 {
		return ""
	}
	commits.Lock()
	defer commits.Unlock()
	if res := r.Drop(joined); res.Code != 0 {
		return "Drop: " + res.Stderr
	}
	if res := r.Prune(context.Background(), history.GitTimeout); res.Code != 0 {
		return "Prune: " + res.Stderr
	}
	return ""
}

// cloneBesideUpkeep: one round of what the store runs in a repository:
// Pack and Prune (packNow's, Prune under the commit lock), Join and Drop
// (JoinPacks), and PruneUnreachable with every unreachable object due.
func cloneBesideUpkeep(repo cloneSpace, commits *sync.Mutex) string {
	if res := repo.Pack(context.Background(), history.PackTimeout); res.Code != 0 {
		return "Pack: " + res.Stderr
	}
	commits.Lock()
	res := repo.Prune(context.Background(), history.GitTimeout)
	commits.Unlock()
	if res.Code != 0 {
		return "Prune: " + res.Stderr
	}
	if msg := cloneBesideJoin(repo, commits); msg != "" {
		return msg
	}
	commits.Lock() // as prune holds it
	defer commits.Unlock()
	if p, res := repo.PruneUnreachable(context.Background(), history.PruneTimeout, time.Now().Add(30*24*time.Hour)); res.Code != 0 || p.Graph.Code != 0 {
		return "PruneUnreachable: " + res.Stderr + p.Graph.Stderr
	}
	return ""
}

// cloneBesideOnce: a clone as the client makes it, the advertisement
// then the pack of its tip; "" where it was whole (its pack holds the
// tip's history, git finds every object of it); what went wrong
// otherwise, a refusal too: a tip advertised and then not served is
// one upkeep lost.
func cloneBesideOnce(t *testing.T, main cloneSpace, tmp string) string {
	var adv bytes.Buffer
	if _, err := main.refs(t, &adv); err != nil {
		return "CloneRefs: " + err.Error()
	}
	_, rest, _ := strings.Cut(adv.String(), "0000")
	tip := rest[4 : 4+40]
	var out bytes.Buffer
	if _, err := main.pack(t, cloneHostileWant(tip, "ofs-delta"), &out); err != nil {
		return "ClonePack: " + err.Error() // the branch only moves on: its old tip is served (TestCloneRefusedWantsAlike)
	}
	pack, ok := strings.CutPrefix(out.String(), "0008NAK\n")
	if !ok {
		return "no pack: " + out.String()[:min(out.Len(), 100)]
	}
	to, err := os.MkdirTemp(tmp, "clone")
	if err != nil {
		return err.Error()
	}
	defer func() { _ = os.RemoveAll(to) }()
	for _, step := range []struct{ in, args string }{{"", "init -q"}, {pack, "index-pack --stdin --strict"}, {"", "fsck --connectivity-only " + tip}} {
		if _, err := cloneBesideGit(to, step.in, strings.Fields(step.args)...); err != nil {
			return "a broken pack: " + err.Error()
		}
	}
	return ""
}

// Clones in a loop beside commits and every kind of upkeep: each is
// whole, never refused (the branch only moves on) nor a broken pack.
func TestCloneBesideUpkeep(t *testing.T) {
	t.Parallel()
	main, _, _ := cloneRepoOf(t)
	var commits sync.Mutex
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Go(func() {
		for i := range 30 {
			if err := cloneBesideCommit(main.Dir, &commits, i); err != nil {
				t.Error(err)
				break
			}
		}
	})
	wg.Go(func() {
		for range 4 {
			if msg := cloneBesideUpkeep(main, &commits); msg != "" {
				t.Error(msg)
				break
			}
		}
	})
	go func() { wg.Wait(); close(done) }()
	defer wg.Wait() // a clone that fails ends the test here, and they report to it
	tmp := t.TempDir()
	clones := 0
	for running := true; running || clones < 10; clones++ {
		select {
		case <-done:
			running = false
		default:
		}
		if msg := cloneBesideOnce(t, main, tmp); msg != "" {
			t.Fatalf("clone %d: %s", clones, msg)
		}
	}
}

// cloneBesideFiles: every file of the git folder gd with its size and
// time, to show a clone changed nothing there.
func cloneBesideFiles(t *testing.T, gd string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(gd, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := e.Info()
		if err != nil {
			return err
		}
		files[p] = fi.Mode().String() + " " + strconv.FormatInt(fi.Size(), 10) + " " + fi.ModTime().String()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A commit landing between the advertisement and the pack (F11): the
// want of the tip advertised, an ancestor now, is served whole with
// that tip's history. A branch set where the old tip isn't reached (a
// hand reset) fails cleanly: git's refusal alone, an error, and the
// repository as it was.
func TestCloneCommitRaceFailsClean(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	old := cloneGit(t, d, "rev-parse", branch)
	cloneGit(t, d, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "landed")
	out, err := cloneHostilePack(t, main, cloneHostileWant(old, "ofs-delta"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cloneHostileObjects(t, out, old), cloneObjects(t, d, old); !slices.Equal(got, want) {
		t.Errorf("after a commit: %v, want the old tip's history %v", got, want)
	}
	advertised := cloneGit(t, d, "rev-parse", branch)
	cloneGit(t, d, "update-ref", branch, cloneHostileCommit(t, d, "rewritten", old))
	gd := filepath.Join(d, ".git")
	before := cloneBesideFiles(t, gd)
	out, err = cloneHostilePack(t, main, cloneHostileWant(advertised, "ofs-delta"))
	cloneHostileRefused(t, out, err, advertised)
	after := cloneBesideFiles(t, gd)
	if len(after) != len(before) {
		t.Errorf("the git folder had %d files, has %d", len(before), len(after))
	}
	for p, was := range before {
		if after[p] != was {
			t.Errorf("%s was %q, is %q", p, was, after[p])
		}
	}
}
