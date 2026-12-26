package gitrepo

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func repo(t *testing.T) Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	r := Repo{Dir: t.TempDir()}
	if res := r.Run(context.Background(), Call{Timeout: time.Minute}, "init", "-q"); res.Code != 0 {
		t.Fatalf("git init: %s", res.Stderr)
	}
	return r
}

// Output and exit code come back; input goes to git's stdin; a path is a
// name, not a pattern, unless the call says otherwise.
func TestRun(t *testing.T) {
	r := repo(t)
	call := Call{Timeout: time.Minute}
	if res := r.Run(context.Background(), call, "rev-parse", "--is-inside-work-tree"); res.Code != 0 || strings.TrimSpace(res.Stdout) != "true" {
		t.Errorf("rev-parse: %+v", res)
	}
	if res := r.Run(context.Background(), call, "no-such-command"); res.Code == 0 || res.Stderr == "" {
		t.Errorf("an unknown command: %+v", res)
	}
	res := r.Run(context.Background(), Call{Timeout: time.Minute, Input: "a\r\nb\n"}, "hash-object", "--stdin")
	if res.Code != 0 || len(strings.TrimSpace(res.Stdout)) < 40 {
		t.Errorf("stdin: %+v", res)
	}
	for _, key := range []string{"maintenance.autoDetach", "gc.autoDetach"} {
		if res := r.Run(context.Background(), call, "config", "--get", key); strings.TrimSpace(res.Stdout) != "false" {
			t.Errorf("%s = %q, want false (no zombies from a detached maintenance)", key, res.Stdout)
		}
	}
	// A commit doesn't pack (Pack does, when its caller says).
	for key, want := range map[string]string{"gc.auto": "0", "maintenance.auto": "false"} {
		if res := r.Run(context.Background(), call, "config", "--get", key); strings.TrimSpace(res.Stdout) != want {
			t.Errorf("%s = %q, want %s (a commit doesn't pack)", key, res.Stdout, want)
		}
	}
	if res := r.Run(context.Background(), call, "ls-files", "--", "*.md"); res.Code != 0 {
		t.Errorf("a literal pathspec: %+v", res)
	}
}

// A Repo that syncs (ZONE_SYNC) has git sync the packs it writes
// (syncPairs), through git's environment: the repository's config
// is left as it was, and git's other settings stay. Without Sync git
// keeps its default.
func TestARepoThatSyncsHasGitSync(t *testing.T) {
	r := repo(t)
	call := Call{Timeout: time.Minute}
	for sync, want := range map[bool]string{true: "pack,derived-metadata,-loose-object,-reference", false: ""} {
		r.Sync = sync
		if res := r.Run(context.Background(), call, "config", "--get", "core.fsync"); strings.TrimSpace(res.Stdout) != want {
			t.Errorf("Sync %v: core.fsync = %q, want %q", sync, res.Stdout, want)
		}
		if res := r.Run(context.Background(), call, "config", "--get", "gc.auto"); strings.TrimSpace(res.Stdout) != "0" {
			t.Errorf("Sync %v: gc.auto = %q, want 0", sync, res.Stdout)
		}
	}
	if b, err := os.ReadFile(filepath.Join(r.Dir, ".git", "config")); err != nil || strings.Contains(string(b), "fsync") {
		t.Errorf(".git/config: %v, %q", err, b)
	}
}

// gitSyncs: how many files the gits of run synced, by git's own trace.
func gitSyncs(t *testing.T, r Repo, run func(r Repo)) int {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	r.Env = []string{"GIT_TRACE2_EVENT=" + trace}
	run(r)
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	synced := 0
	for line := range strings.Lines(string(b)) {
		var e struct {
			Event, Category, Name string
			Count                 int
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Event == "counter" && e.Category == "fsync" && e.Name == "hardware-flush" {
			synced += e.Count
		}
	}
	return synced
}

// A commit of a Repo that syncs syncs nothing of git's, of a few files or of
// many. A repack, a commit-graph and a join sync as much as with every
// object synced (syncRefs, as all did once): what they stand for is removed
// after them.
func TestGitSyncsItsPacksAlone(t *testing.T) {
	call := Call{Timeout: time.Minute}
	r := repo(t)
	r.Sync = true
	for i, n := range []int{2, 40} {
		if got := gitSyncs(t, r, func(r Repo) { commitFiles(t, r, call, i*100, n) }); got != 0 {
			t.Errorf("a commit of %d files: git synced %d times", n, got)
		}
	}
	packs := map[bool][]int{}
	for _, all := range []bool{false, true} {
		r := repo(t)
		r.Sync, r.syncRefs = true, all
		for i := range 2 {
			commitFiles(t, r, call, i*10, 1)
			packs[all] = append(packs[all], gitSyncs(t, r, func(r Repo) {
				if res := r.Pack(context.Background(), time.Minute); res.Code != 0 {
					t.Fatalf("%+v", res)
				}
			}))
		}
		packs[all] = append(packs[all], gitSyncs(t, r, func(r Repo) {
			if res := r.WriteGraph(context.Background(), time.Minute); res.Code != 0 {
				t.Fatalf("%+v", res)
			}
		}), gitSyncs(t, r, func(r Repo) {
			if old, res := r.Join(context.Background(), time.Minute, new(sync.Mutex)); res.Code != 0 || len(old.Old) == 0 {
				t.Fatalf("%q, %+v", old, res)
			}
		}))
	}
	if !slices.Equal(packs[false], packs[true]) || slices.Min(packs[false]) == 0 {
		t.Errorf("two repacks, a commit-graph and a join sync %v times, with all objects synced %v", packs[false], packs[true])
	}
}

// An object a repository lacks is never fetched: in a partial clone git
// would run the program its config names as the remote's upload-pack.
func TestNoLazyFetch(t *testing.T) {
	r := repo(t)
	mark, up := filepath.Join(t.TempDir(), "ran"), filepath.Join(r.Dir, ".git", "up.sh")
	if err := os.WriteFile(up, []byte(fmt.Sprintf("#!/bin/sh\necho ran >> %q\nexit 1\n", mark)), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, kv := range [][2]string{{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"},
		{"remote.origin.promisor", "true"}, {"remote.origin.url", r.Dir}, {"remote.origin.uploadpack", up}} {
		must(t, r, Call{}, "config", kv[0], kv[1])
	}
	if res := r.Run(context.Background(), Call{Timeout: time.Minute}, "rev-parse", "--verify", "--quiet", strings.Repeat("a", 40)+"^{commit}"); res.Code == 0 {
		t.Errorf("a commit that isn't there: %+v", res)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("git ran the remote's upload-pack")
	}
}

// What git takes as naming a repository, its index, objects or config is
// left out of the environment Zonewiki was started with; the rest stays.
func TestWithoutRepoVars(t *testing.T) {
	for _, tc := range []struct {
		in   string
		kept bool
	}{
		{"GIT_DIR=/elsewhere/.git", false},
		{"GIT_WORK_TREE=/elsewhere", false},
		{"GIT_INDEX_FILE=/elsewhere/.git/index", false},
		{"GIT_OBJECT_DIRECTORY=/elsewhere/.git/objects", false},
		{"GIT_ALTERNATE_OBJECT_DIRECTORIES=/elsewhere/.git/objects", false},
		{"GIT_COMMON_DIR=/elsewhere/.git", false},
		{"GIT_GRAFT_FILE=/g", false},
		{"GIT_SHALLOW_FILE=/s", false},
		{"GIT_REPLACE_REF_BASE=refs/x/", false},
		{"GIT_NO_REPLACE_OBJECTS=1", false},
		{"GIT_PREFIX=sub/", false},
		{"GIT_IMPLICIT_WORK_TREE=0", false},
		{"GIT_CONFIG=/elsewhere/config", false},
		{"GIT_CONFIG_PARAMETERS='user.name'='x'", false},
		{"GIT_CONFIG_COUNT=6", false},
		{"GIT_CONFIG_KEY_5=core.hooksPath", false},
		{"GIT_CONFIG_VALUE_5=/elsewhere/hooks", false},
		{"GIT_PROTOCOL=version=2", false}, // a client's, for a git serving it
		{"GIT_DIR", false},                // no "=": still a name
		{"GIT_CONFIG_GLOBAL=/home/u/.gitconfig", true},
		{"GIT_CONFIG_SYSTEM=/etc/gitconfig", true},
		{"GIT_CONFIG_NOSYSTEM=1", true},
		{"GIT_DIRECTORY=x", true},
		{"GIT_TRACE=1", true},
		{"HOME=/home/u", true},
		{"PATH=/usr/bin", true},
	} {
		got := withoutRepoVars([]string{"A=1", tc.in, "B=2"})
		want := []string{"A=1", "B=2"}
		if tc.kept {
			want = []string{"A=1", tc.in, "B=2"}
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: got %q, want %q", tc.in, got, want)
		}
	}
}

// A git status leaves the index as it is, though a file's time on disk no
// longer matches it: written back, the index is locked meanwhile, and a
// commit beside it failed ("index.lock: File exists").
func TestStatusTakesNoLock(t *testing.T) {
	r := repo(t)
	commitFiles(t, r, Call{}, 0, 1)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(r.Dir, "f0.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(r.Dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if out := must(t, r, Call{}, "status", "--porcelain"); out != "" {
		t.Fatalf("status: %q, want nothing changed", out)
	}
	if after, _ := os.ReadFile(index); string(after) != string(before) {
		t.Error("git status wrote the index back")
	}
}

// A git that hangs is stopped at its time limit, or when its context ends.
func TestRunStops(t *testing.T) {
	r := repo(t)
	start := time.Now()
	res := r.Run(context.Background(), Call{Timeout: 50 * time.Millisecond}, "-c", "alias.hang=!sleep 5", "hang")
	if res.Code != TimedOut || !strings.Contains(res.Stderr, "timed out") || time.Since(start) > 3*time.Second {
		t.Errorf("timeout: %+v after %s", res, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start = time.Now()
	res = r.Run(ctx, Call{Timeout: time.Minute}, "-c", "alias.hang=!sleep 5", "hang")
	if res.Code != TimedOut || !strings.Contains(res.Stderr, "stopped") || time.Since(start) > 3*time.Second {
		t.Errorf("cancelled: %+v after %s", res, time.Since(start))
	}
}

// Stream hands git's output over as it comes: read to its end, git's exit
// is Run's; read stopped early, git is stopped, and that is no failure.
func TestStream(t *testing.T) {
	r := repo(t)
	for i := range 3 {
		commitFiles(t, r, Call{}, i, 1)
	}
	call := Call{Timeout: time.Minute}
	var all []byte
	res := r.Stream(context.Background(), call, func(out io.Reader) bool {
		all, _ = io.ReadAll(out)
		return false
	}, "log", "--format=%s")
	if res.Code != 0 || string(all) != "Files from 2\nFiles from 1\nFiles from 0\n" {
		t.Errorf("to its end: %+v %q", res, all)
	}
	var first string
	res = r.Stream(context.Background(), call, func(out io.Reader) bool {
		first, _ = bufio.NewReader(out).ReadString('\n')
		return true
	}, "-c", "alias.slow=!git log --format=%s; sleep 5", "slow")
	if res.Code != 0 || first != "Files from 2\n" {
		t.Errorf("stopped early: %+v %q", res, first)
	}
	res = r.Stream(context.Background(), call, func(out io.Reader) bool { return false }, "no-such-command")
	if res.Code == 0 || res.Stderr == "" {
		t.Errorf("an unknown command: %+v", res)
	}
	res = r.Stream(context.Background(), Call{Timeout: 50 * time.Millisecond}, func(out io.Reader) bool {
		_, _ = io.ReadAll(out)
		return false
	}, "-c", "alias.hang=!sleep 5", "hang")
	if res.Code != TimedOut {
		t.Errorf("timeout: %+v", res)
	}
}

// must runs git and fails the test when git does.
func must(t *testing.T, r Repo, call Call, args ...string) string {
	t.Helper()
	if call.Timeout == 0 {
		call.Timeout = time.Minute
	}
	res := r.Run(context.Background(), call, args...)
	if res.Code != 0 {
		t.Fatalf("git %s: %d %s%s", strings.Join(args, " "), res.Code, res.Stderr, res.Stdout)
	}
	return res.Stdout
}

// packsOf: the repository's packs.
func packsOf(t *testing.T, r Repo) []string {
	t.Helper()
	packs, err := r.packs()
	if err != nil {
		t.Fatal(err)
	}
	return packs
}

// objects: the repository's loose objects and packs (git count-objects -v).
func objects(t *testing.T, r Repo) (loose, packs int) {
	t.Helper()
	for _, line := range strings.Split(must(t, r, Call{}, "count-objects", "-v"), "\n") {
		key, value, _ := strings.Cut(line, ": ")
		n, _ := strconv.Atoi(value)
		switch key {
		case "count":
			loose = n
		case "packs":
			packs = n
		}
	}
	return loose, packs
}

// commitFiles writes n files (their names from first on) and commits them.
func commitFiles(t *testing.T, r Repo, call Call, first, n int) {
	t.Helper()
	for i := first; i < first+n; i++ {
		if err := os.WriteFile(filepath.Join(r.Dir, fmt.Sprintf("f%d.txt", i)), []byte(fmt.Sprintf("file %d\n", i)), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	must(t, r, Call{}, "add", "-A")
	must(t, r, call, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "-m", fmt.Sprintf("Files from %d", first))
}

// A commit doesn't pack, even in a repository set to pack at the first
// loose object (its own config says gc.auto = 1, and maintenance.strategy
// gc: git 2.56's default, geometric, packs by another measure): the
// environment's setting wins. The same commit without that environment
// does pack, so the test would notice.
func TestACommitDoesNotPack(t *testing.T) {
	r := repo(t)
	for _, kv := range [][2]string{{"gc.auto", "1"}, {"maintenance.strategy", "gc"}, {"gc.autoDetach", "false"}, {"maintenance.autoDetach", "false"}} {
		must(t, r, Call{}, "config", kv[0], kv[1])
	}
	// git counts the loose objects by one of their 256 folders: enough of
	// them that it has some.
	commitFiles(t, r, Call{}, 0, 3000)
	loose, packs := objects(t, r)
	if loose < 3000 || packs != 0 {
		t.Fatalf("after a commit: %d loose objects, %d packs: it packed", loose, packs)
	}
	commitFiles(t, r, Call{}, 3000, 1)
	if l, p := objects(t, r); l <= loose || p != 0 {
		t.Errorf("after another: %d loose objects, %d packs", l, p)
	}
	// A git without the environment's settings does what the repository
	// says (a Repo's or a call's Env can't take them away).
	if err := os.WriteFile(filepath.Join(r.Dir, "f3001.txt"), []byte("file 3001\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	must(t, r, Call{}, "add", "-A")
	plain := exec.Command("git", "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "-m", "Files from 3001")
	plain.Dir, plain.Env = r.Dir, withoutRepoVars(os.Environ())
	if out, err := plain.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	if l, p := objects(t, r); l != 0 || p != 1 {
		t.Errorf("the same commit with git's own packing on: %d loose objects, %d packs (this test notices nothing)", l, p)
	}
}

// Pack packs the loose objects into a pack of their own, and leaves the
// packs there are; Prune then removes the objects that are packed, and no
// other; many packs become one. The history is whole at every step.
func TestPack(t *testing.T) {
	r := repo(t)
	ctx := context.Background()
	if res := r.Pack(ctx, time.Minute); res.Code != 0 {
		t.Errorf("an empty repository: %+v", res)
	}
	if res := r.Prune(ctx, time.Minute); res.Code != 0 {
		t.Errorf("an empty repository, pruned: %+v", res)
	}
	for i := range 5 {
		commitFiles(t, r, Call{}, i*10, 10)
	}
	whole := func(what string, commits int) {
		t.Helper()
		if res := r.Run(ctx, Call{Timeout: time.Minute}, "fsck", "--full", "--strict"); res.Code != 0 {
			t.Errorf("%s: fsck: %s%s", what, res.Stderr, res.Stdout)
		}
		if got := strings.Count(must(t, r, Call{}, "log", "--format=%s"), "\n"); got != commits {
			t.Errorf("%s: %d commits, want %d", what, got, commits)
		}
		if got := must(t, r, Call{}, "show", "HEAD:f7.txt"); got != "file 7\n" {
			t.Errorf("%s: a file of the first commit: %q", what, got)
		}
		if got := must(t, r, Call{}, "status", "--porcelain"); got != "" {
			t.Errorf("%s: the working tree: %q", what, got)
		}
	}
	loose, packs := objects(t, r)
	if loose < 60 || packs != 0 {
		t.Fatalf("before: %d loose objects, %d packs", loose, packs)
	}
	// Prune alone removes nothing: nothing is packed.
	if res := r.Prune(ctx, time.Minute); res.Code != 0 {
		t.Fatalf("prune: %+v", res)
	}
	if l, p := objects(t, r); l != loose || p != 0 {
		t.Errorf("pruned before a pack: %d loose objects (were %d), %d packs", l, loose, p)
	}
	if res := r.Pack(ctx, time.Minute); res.Code != 0 {
		t.Fatalf("pack: %+v", res)
	}
	// Packed, and still there loose: Pack removes nothing (a commit may run).
	if l, p := objects(t, r); l != loose || p != 1 {
		t.Errorf("after the pack: %d loose objects (were %d), %d packs", l, loose, p)
	}
	whole("packed", 5)
	// What a commit adds between Pack and Prune stays.
	commitFiles(t, r, Call{}, 500, 1)
	if res := r.Prune(ctx, time.Minute); res.Code != 0 {
		t.Fatalf("prune: %+v", res)
	}
	if l, p := objects(t, r); l != 3 || p != 1 {
		t.Errorf("after the prune: %d loose objects (want the 3 of the commit since), %d packs", l, p)
	}
	whole("pruned", 6)
	if res := r.Pack(ctx, time.Minute); res.Code != 0 {
		t.Fatalf("pack: %+v", res)
	}
	if res := r.Prune(ctx, time.Minute); res.Code != 0 {
		t.Fatalf("prune: %+v", res)
	}
	if l, p := objects(t, r); l != 0 || p != 2 {
		t.Errorf("after a second pack: %d loose objects, %d packs", l, p)
	}
	// Nothing new: nothing happens, the pack stays the file it is.
	pack := func() []string {
		l, _ := filepath.Glob(filepath.Join(r.Dir, ".git", "objects", "pack", "*.pack"))
		return l
	}
	first := pack()
	if res := r.Pack(ctx, time.Minute); res.Code != 0 || len(pack()) != 2 || !slicesContain(pack(), first[0]) || !slicesContain(pack(), first[1]) {
		t.Errorf("a pack of nothing: %+v, packs %v", res, pack())
	}
	// What is new gets a pack of its own, up to packsMany + 1 of them; the
	// next pack makes them one.
	commits := 6
	for len(pack()) <= packsMany {
		before := len(pack())
		commitFiles(t, r, Call{}, 1000+commits, 1)
		commits++
		if res := r.Pack(ctx, time.Minute); res.Code != 0 {
			t.Fatalf("pack: %+v", res)
		}
		if res := r.Prune(ctx, time.Minute); res.Code != 0 {
			t.Fatalf("prune: %+v", res)
		}
		if l, _ := objects(t, r); l != 0 || len(pack()) != before+1 || !slicesContain(pack(), first[0]) {
			t.Fatalf("pack %d: %d loose objects, packs %d, the first one kept: %v", before+1, l, len(pack()), slicesContain(pack(), first[0]))
		}
	}
	commitFiles(t, r, Call{}, 1000+commits, 1)
	commits++
	if res := r.Pack(ctx, time.Minute); res.Code != 0 {
		t.Fatalf("pack of many: %+v", res)
	}
	// Many by now, and as heavy as the first: time to join. Join writes the
	// one pack and removes nothing (a commit may run); what is committed
	// before the old ones are dropped stays.
	if !r.TimeToJoin() {
		t.Fatalf("%d packs of a size are not to be joined", len(pack()))
	}
	many := pack()
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != len(many) {
		t.Fatalf("join: %+v, %d packs to drop of %d", res, len(old.Old), len(many))
	}
	if got := pack(); len(got) != len(many)+1 {
		t.Errorf("after the join, before the drop: %d packs, were %d", len(got), len(many))
	}
	commitFiles(t, r, Call{}, 1000+commits, 1)
	commits++
	whole("joined, not dropped", commits)
	r.Drop(old)
	if res := r.Prune(ctx, time.Minute); res.Code != 0 {
		t.Fatalf("prune: %+v", res)
	}
	if r.TimeToJoin() {
		t.Error("still to be joined after Join")
	}
	if l, p := objects(t, r); l != 3 || p != 1 {
		t.Errorf("after many packs: %d loose objects (want the 3 of the commit beside the join), %d packs", l, p)
	}
	if left, _ := filepath.Glob(filepath.Join(r.Dir, ".git", "objects", "pack", "*")); len(left) > 3 {
		t.Errorf("files of dropped packs are left: %v", left)
	}
	whole("many packs made one", commits)
	// Their time limits hold.
	if res := r.Pack(ctx, time.Nanosecond); res.Code != TimedOut {
		t.Errorf("a pack out of time: %+v", res)
	}
	if res := r.Prune(ctx, time.Nanosecond); res.Code != TimedOut {
		t.Errorf("a prune out of time: %+v", res)
	}
	whole("a pack stopped", commits)
}

func slicesContain(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// The packs are joined by their weight, not by their number alone: beside
// a large pack the small ones wait until they are many (packsMost). A pack
// kept by hand stays, and what git left half written long ago goes.
func TestTimeToJoin(t *testing.T) {
	r := repo(t)
	ctx := context.Background()
	packs := func() []string {
		l, _ := filepath.Glob(filepath.Join(r.Dir, ".git", "objects", "pack", "*.pack"))
		return l
	}
	step := func(i int) {
		t.Helper()
		commitFiles(t, r, Call{}, i, 1)
		if res := r.Pack(ctx, time.Minute); res.Code != 0 {
			t.Fatalf("pack: %+v", res)
		}
		if res := r.Prune(ctx, time.Minute); res.Code != 0 {
			t.Fatalf("prune: %+v", res)
		}
	}
	// A large pack: a file nothing compresses.
	big := make([]byte, 300_000)
	_, _ = rand.Read(big)
	if err := os.WriteFile(filepath.Join(r.Dir, "big.bin"), big, 0o666); err != nil {
		t.Fatal(err)
	}
	step(0)
	kept := packs()
	for i := 1; len(packs()) <= packsMany+2; i++ {
		step(i)
		if r.TimeToJoin() {
			t.Fatalf("%d packs, the small ones a fraction of the large: not to be joined", len(packs()))
		}
	}
	for i := 100; len(packs()) <= packsMost; i++ {
		if r.TimeToJoin() {
			t.Fatalf("%d packs are not yet too many", len(packs()))
		}
		step(i)
	}
	if !r.TimeToJoin() {
		t.Fatalf("%d packs are too many", len(packs()))
	}
	// A pack kept by hand is none of those to drop, and git leaves its
	// objects out of the new one; so one of git's loose-objects task, and one
	// a person named.
	all := []string{kept[0]}
	for _, name := range []string{"loose-", "mine-"} {
		other := slices.DeleteFunc(packs(), func(p string) bool { return slices.Contains(all, p) })[0]
		besideGCRenamed(t, other, strings.Replace(filepath.Base(other), "pack-", name, 1))
		all = append(all, strings.Replace(other, "/pack-", "/"+name, 1))
	}
	kept = all
	keptThere := func(packs []string) (n int) {
		for _, p := range kept {
			if slices.Contains(packs, p) {
				n++
			}
		}
		return n
	}
	for _, p := range kept {
		if err := os.WriteFile(strings.TrimSuffix(p, ".pack")+".keep", nil, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	stale := filepath.Join(r.Dir, ".git", "objects", "pack", "tmp_pack_left")
	fresh := filepath.Join(r.Dir, ".git", "objects", "pack", ".tmp-1-pack-being-written")
	for _, f := range []string{stale, fresh} {
		if err := os.WriteFile(f, []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-2 * tempsStale)
	if err := os.Chtimes(stale, long, long); err != nil {
		t.Fatal(err)
	}
	before := len(packs())
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != before-3 || keptThere(old.Old) != 0 {
		t.Fatalf("join beside three kept packs: %+v, %d to drop of %d, %d kept ones among them", res, len(old.Old), before, keptThere(old.Old))
	}
	r.Drop(old)
	if got := packs(); len(got) != 4 || keptThere(got) != 3 {
		t.Errorf("after the drop: %d packs, %d of the 3 kept ones there", len(got), keptThere(got))
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("a pack left half written long ago is still there")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a pack being written was removed")
	}
	if res := r.Run(ctx, Call{Timeout: time.Minute}, "fsck", "--full", "--strict"); res.Code != 0 {
		t.Errorf("fsck: %s%s", res.Stderr, res.Stdout)
	}
	if got := must(t, r, Call{}, "show", "HEAD:f1.txt"); got != "file 1\n" {
		t.Errorf("a file of an early commit: %q", got)
	}
	// Nothing new: git writes no pack that wasn't there, and nothing is to drop.
	if old, res := r.Join(ctx, time.Minute, &sync.Mutex{}); res.Code != 0 || len(old.Old) != 0 {
		t.Errorf("a join of nothing new: %+v, %d to drop", res, len(old.Old))
	}
	if got := packs(); len(got) != 4 {
		t.Errorf("after a join of nothing new: %d packs", len(got))
	}
	// Its time limit holds, and nothing is dropped then.
	if old, res := r.Join(ctx, time.Nanosecond, &sync.Mutex{}); res.Code != TimedOut || len(old.Old) != 0 {
		t.Errorf("a join out of time: %+v, %d to drop", res, len(old.Old))
	}
}

// pinnedOuter: a repository (named name under a test folder) with a
// commit, and its folder "wiki", a repository with a commit of its own
// whose .git git then doesn't take for one (a garbage HEAD). Returns the
// outer folder and the outer repository's HEAD.
func pinnedOuter(t *testing.T, name string) (outer, head string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	outer = filepath.Join(t.TempDir(), name)
	wiki := filepath.Join(outer, "wiki")
	if err := os.MkdirAll(wiki, 0o777); err != nil {
		t.Fatal(err)
	}
	call := Call{Timeout: time.Minute}
	for _, dir := range []string{outer, wiki} {
		r := Repo{Dir: dir}
		for _, args := range [][]string{{"init", "-q"},
			{"-c", "user.name=o", "-c", "user.email=o@o", "commit", "-q", "--allow-empty", "-m", "in " + filepath.Base(dir)}} {
			if res := r.Run(context.Background(), call, args...); res.Code != 0 {
				t.Fatalf("git %v in %s: %s", args, dir, res.Stderr)
			}
		}
	}
	head = strings.TrimSpace(Repo{Dir: outer}.Run(context.Background(), call, "rev-parse", "HEAD").Stdout)
	if err := os.WriteFile(filepath.Join(wiki, ".git", "HEAD"), []byte("garbage\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return outer, head
}

// pinnedCheck: a Repo at dir (the damaged "wiki") fails to read and to
// write, by Run and by Stream, and the outer repository's HEAD is as it
// was; one that is to Find its repository finds the outer one.
func pinnedCheck(t *testing.T, dir, outer, head string) {
	t.Helper()
	ctx, call := context.Background(), Call{Timeout: time.Minute}
	r := Repo{Dir: dir}
	if res := r.Run(ctx, call, "log", "--format=%s"); res.Code == 0 {
		t.Errorf("a read answered: %q", res.Stdout)
	}
	var streamed string
	res := r.Stream(ctx, call, func(out io.Reader) bool {
		b, _ := io.ReadAll(out)
		streamed = string(b)
		return false
	}, "log", "--format=%s")
	if res.Code == 0 || streamed != "" {
		t.Errorf("a streamed read answered: %q %+v", streamed, res)
	}
	if res := r.Run(ctx, call, "-c", "user.name=w", "-c", "user.email=w@w", "commit", "-q", "--allow-empty", "-m", "from the wiki"); res.Code == 0 {
		t.Errorf("a commit went through")
	}
	if got := strings.TrimSpace(Repo{Dir: outer}.Run(ctx, call, "rev-parse", "HEAD").Stdout); got != head {
		t.Errorf("the outer repository's HEAD moved: %s, was %s", got, head)
	}
	if res := (Repo{Dir: dir, Find: true}).Run(ctx, call, "log", "--format=%s"); strings.TrimSpace(res.Stdout) != "in "+filepath.Base(outer) {
		t.Errorf("a Repo to Find its repository: %+v", res)
	}
}

// Every call names Dir's own repository: a .git there that git can't read
// is git's error, never a repository around Dir read or written instead;
// also under a folder with a ':' in its name (which a ceiling,
// GIT_CEILING_DIRECTORIES, would split) and by a relative Dir ("wiki" from
// the outer folder, "." from the wiki's).
func TestARepoNamesItsOwnRepository(t *testing.T) {
	for _, name := range []string{"outer", "a:b"} {
		outer, head := pinnedOuter(t, name)
		pinnedCheck(t, filepath.Join(outer, "wiki"), outer, head)
	}
	for _, rel := range []string{"wiki", "."} {
		outer, head := pinnedOuter(t, "outer")
		t.Chdir(filepath.Join(outer, strings.TrimSuffix("wiki", rel)))
		pinnedCheck(t, rel, outer, head)
	}
}

// A healthy repository named so works as before: by a relative Dir, by a
// symlink to its folder, and with .git a file naming the repository
// elsewhere (git init --separate-git-dir); git init there makes Dir's .git
// and records no working tree in its config.
func TestARepoNamedWorksAsFound(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ctx, call := context.Background(), Call{Timeout: time.Minute}
	top := t.TempDir()
	plain, separate, link := filepath.Join(top, "plain"), filepath.Join(top, "separate"), filepath.Join(top, "link")
	for _, dir := range []string{plain, separate} {
		if err := os.Mkdir(dir, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if res := (Repo{Dir: plain}).Run(ctx, call, "init", "-q"); res.Code != 0 {
		t.Fatal(res.Stderr)
	}
	if res := (Repo{Dir: plain}).Run(ctx, call, "config", "--get", "core.worktree"); res.Code == 0 {
		t.Errorf("git init recorded a working tree: %q", res.Stdout)
	}
	if res := (Repo{Dir: separate, Find: true}).Run(ctx, call, "init", "-q", "--separate-git-dir", filepath.Join(top, "elsewhere")); res.Code != 0 {
		t.Fatal(res.Stderr)
	}
	if err := os.Symlink(plain, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(top)
	for _, dir := range []string{plain, "plain", link, separate} {
		if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte(dir), 0o666); err != nil {
			t.Fatal(err)
		}
		r := Repo{Dir: dir}
		for _, args := range [][]string{{"add", "a.md"}, {"-c", "user.name=o", "-c", "user.email=o@o", "commit", "-q", "-m", dir}} {
			if res := r.Run(ctx, call, args...); res.Code != 0 {
				t.Fatalf("%s: git %v: %s", dir, args, res.Stderr)
			}
		}
		if res := r.Run(ctx, call, "show", "HEAD:a.md"); res.Stdout != dir {
			t.Errorf("%s: HEAD's a.md is %q", dir, res.Stdout)
		}
	}
}

// A relative Dir that can't be made absolute (the working folder is gone)
// runs no git: it fails, by Run and by Stream, rather than leave git to
// find a repository.
func TestARepoWithoutAWorkingFolderRunsNoGit(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(gone, 0o777); err != nil {
		t.Fatal(err)
	}
	t.Chdir(gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	ctx, call, r := context.Background(), Call{Timeout: time.Minute}, Repo{Dir: "wiki"}
	if res := r.Run(ctx, call, "version"); res.Code != 1 || res.Stderr == "" {
		t.Errorf("Run: %+v", res)
	}
	read := false
	if res := r.Stream(ctx, call, func(io.Reader) bool { read = true; return false }, "version"); res.Code != 1 || read {
		t.Errorf("Stream: %+v, read %v", res, read)
	}
}

// joinLock: a commit lock that says when someone first asks for it.
type joinLock struct {
	sync.Mutex
	asked chan struct{}
	once  sync.Once
}

func (l *joinLock) Lock() {
	l.once.Do(func() { close(l.asked) })
	l.Mutex.Lock()
}

// A join beside a bulk landing: the landing's pack (git add's bulk
// check-in) is renamed into place before its index names its blobs, and
// the landing commits them, all under the commit lock. A join that took
// that pack for one to drop while its blobs were still unnamed would have
// left them out of the joined pack, and its Drop would take the committed
// blobs away. Join lists the packs to drop under the commit lock, so it
// lists the landing's pack only once its commit names the blobs.
func TestJoinNeverDropsABulkLandingsPack(t *testing.T) {
	r := repo(t)
	ctx := context.Background()
	for first := 0; first < 6; first += 3 { // two packs, so the join writes a third
		commitFiles(t, r, Call{}, first, 3)
		must(t, r, Call{}, "repack", "-q")
	}
	commits := &joinLock{asked: make(chan struct{})}
	commits.Mutex.Lock() // the landing holds it, unasked
	for i := 0; i < 40; i++ {
		if err := os.WriteFile(filepath.Join(r.Dir, fmt.Sprintf("bulk%d.txt", i)), []byte(fmt.Sprintf("bulk %d\n", i)), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// The pack written, the index not yet: an index of its own.
	must(t, r, Call{Env: []string{"GIT_INDEX_FILE=" + filepath.Join(r.Dir, ".git", "other-index")}}, "-c", "core.bigFileThreshold=1", "add", "-A")
	done := make(chan Result)
	go func() { // JoinPacks
		old, res := r.Join(ctx, time.Minute, commits)
		commits.Lock()
		r.Drop(old)
		commits.Unlock()
		done <- res
	}()
	<-commits.asked
	commitFiles(t, r, Call{}, 100, 0) // the landing's add (its blobs are in its pack) and commit
	commits.Unlock()
	if res := <-done; res.Code != 0 {
		t.Fatalf("join: %+v", res)
	}
	listed := must(t, r, Call{}, "rev-list", "--objects", "--no-object-names", "--all")
	if res := r.Run(ctx, Call{Timeout: time.Minute, Input: listed}, "cat-file", "--batch-check"); res.Code != 0 || strings.Contains(res.Stdout, " missing") {
		t.Errorf("the landing's blobs dropped by the join: %s%s", res.Stdout, res.Stderr)
	}
}

// A join beside a landing of blobs that a pack already holds and nothing
// reached when git read what to join: a bulk add cut before its index
// write leaves its pack, which the start indexes again (mendPackIndex),
// the files still to land. Their landing finds the blobs packed and writes
// no copy; git read the refs and index before it (here: once the join is
// written, before its Drop, the same window), so a join of the reachable
// alone left them out, and the Drop took the committed blobs away.
func TestJoinKeepsBlobsNoCommitReachedYet(t *testing.T) {
	r := repo(t)
	ctx := context.Background()
	for first := 0; first < 6; first += 3 {
		commitFiles(t, r, Call{}, first, 3)
		must(t, r, Call{}, "repack", "-q")
	}
	for i := 0; i < 40; i++ {
		if err := os.WriteFile(filepath.Join(r.Dir, fmt.Sprintf("bulk%d.txt", i)), []byte(fmt.Sprintf("bulk %d\n", i)), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// The cut add: its pack is there, the index never named its blobs.
	other := filepath.Join(r.Dir, ".git", "other-index")
	must(t, r, Call{Env: []string{"GIT_INDEX_FILE=" + other}}, "-c", "core.bigFileThreshold=1", "add", "-A")
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	old, res := r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 || len(old.Old) != 3 {
		t.Fatalf("join: %+v, %d to drop", res, len(old.Old))
	}
	loose, _ := objects(t, r)
	commitFiles(t, r, Call{}, 100, 0) // the landing: git add finds the blobs packed
	if got, _ := objects(t, r); got > loose+3 {
		t.Fatalf("the landing wrote %d loose objects, its blobs among them: the test shows nothing", got-loose)
	}
	r.Drop(old)
	listed := must(t, r, Call{}, "rev-list", "--objects", "--no-object-names", "--all")
	if res := r.Run(ctx, Call{Timeout: time.Minute, Input: listed}, "cat-file", "--batch-check"); res.Code != 0 || strings.Contains(res.Stdout, " missing") {
		t.Errorf("the landing's blobs dropped by the join: %s%s", res.Stdout, res.Stderr)
	}
}

// A join's pack is written while commits go on: the commit lock is held
// for its listing only. Here git's pack-objects waits until a commit has
// been made beside it (a git on PATH that says when it starts).
func TestJoinPacksBesideCommits(t *testing.T) {
	r := repo(t)
	for first := 0; first < 6; first += 3 {
		commitFiles(t, r, Call{}, first, 3)
		must(t, r, Call{}, "repack", "-q")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	started, proceed := filepath.Join(dir, "started"), filepath.Join(dir, "go")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" pack-objects \"*) : > '%s'; while [ ! -e '%s' ]; do sleep 0.02; done;; esac\nexec '%s' \"$@\"\n", started, proceed, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	commits := &sync.Mutex{}
	type joined struct {
		old Joined
		res Result
	}
	done := make(chan joined, 1)
	go func() {
		old, res := r.Join(context.Background(), time.Minute, commits)
		done <- joined{old, res}
	}()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the join's pack-objects never started")
		}
	}
	if commits.TryLock() {
		commitFiles(t, r, Call{}, 100, 2)
		commits.Unlock()
	} else {
		t.Error("the commit lock is held while the join's pack is written")
	}
	if err := os.WriteFile(proceed, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	j := <-done
	if j.res.Code != 0 || len(j.old.Old) != 2 {
		t.Fatalf("join: %+v, %d to drop", j.res, len(j.old.Old))
	}
	commits.Lock()
	r.Drop(j.old)
	commits.Unlock()
	if got := must(t, r, Call{}, "show", "HEAD:f101.txt"); got != "file 101\n" {
		t.Errorf("the commit made beside the join: %q", got)
	}
}
