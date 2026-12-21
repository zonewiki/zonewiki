package store

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

func TestRelativeTime(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	at := clock(t, st, time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local))
	for _, c := range []struct {
		ago  time.Duration
		want string
	}{
		{5 * time.Second, "just now"}, {65 * time.Second, "1 minute ago"}, {5*time.Minute + 5*time.Second, "5 minutes ago"},
		{61 * time.Minute, "1 hour ago"}, {181 * time.Minute, "3 hours ago"}, {24*time.Hour + time.Minute, "1 day ago"},
		{240*time.Hour + time.Minute, "10 days ago"}, {65 * 24 * time.Hour, "2 months ago"},
		{366 * 24 * time.Hour, "1 year ago"}, {800 * 24 * time.Hour, "2 years ago"},
	} {
		if got := st.RelativeTime(at.Add(-c.ago)); got != c.want {
			t.Errorf("%v ago: %q, want %q", c.ago, got, c.want)
		}
	}
}

// Regression: git (2.47+) detached its auto-maintenance after each commit;
// with Zonewiki as the container's PID 1 nobody reaped it, and zombies piled
// up to the PID limit.
func TestGitDoesNotDetach(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	for _, key := range []string{"maintenance.autoDetach", "gc.autoDetach"} {
		if r := st.RunGit("config", "--get", key); strings.TrimSpace(r.Stdout) != "false" {
			t.Errorf("%s: %q", key, r.Stdout)
		}
	}
	// Nor does a commit pack: Zonewiki does, between commits (packSoon).
	for key, want := range map[string]string{"gc.auto": "0", "maintenance.auto": "false"} {
		if r := st.RunGit("config", "--get", key); strings.TrimSpace(r.Stdout) != want {
			t.Errorf("%s: %q, want %s", key, r.Stdout, want)
		}
	}
}

// packed waits for a pack that runs to end (at most limit); false: one still runs.
func packed(st *Store, limit time.Duration) bool {
	for end := time.Now().Add(limit); ; time.Sleep(5 * time.Millisecond) {
		st.Packing.Lock()
		running := st.Packing.Running
		st.Packing.Unlock()
		if !running || time.Now().After(end) {
			return !running
		}
	}
}

// gitObjects: the wiki's loose objects and packs.
func gitObjects(t *testing.T, st *Store) (loose, packs int) {
	t.Helper()
	r := st.RunGit("count-objects", "-v")
	if r.Code != 0 {
		t.Fatalf("count-objects: %s", r.Stderr)
	}
	for _, line := range strings.Split(r.Stdout, "\n") {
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

// Commits leave loose objects; every PackEvery commits Zonewiki packs them in
// the background, one pack at a time (a commit that comes while one runs
// starts no second, and is not forgotten), and at the start when many are
// loose. The loose objects go only while no commit runs. The history is
// whole afterwards.
func TestPackSoon(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	st.GitSetup()
	if !packed(st, 10*time.Second) {
		t.Fatal("a pack runs before the test")
	}
	state := func() (commits int, running bool) {
		st.Packing.Lock()
		defer st.Packing.Unlock()
		return st.Packing.Commits, st.Packing.Running
	}
	set := func(commits int, running bool) {
		st.Packing.Lock()
		defer st.Packing.Unlock()
		st.Packing.Commits, st.Packing.Running = commits, running
	}
	n := 0
	commit := func() {
		t.Helper()
		n++
		name := fmt.Sprintf("p%d.md", n)
		writePage(t, st, name)
		if err := st.GitCommit("", "Add "+name, filepath.Join(st.Cfg.Data, name)); err != nil {
			t.Fatal(err)
		}
	}
	// A commit counts, and packs nothing.
	set(0, false)
	for range 3 {
		commit()
	}
	loose, packs := gitObjects(t, st)
	if c, running := state(); c != 3 || running || loose < 6 || packs != 0 {
		t.Fatalf("after 3 commits: counted %d, running %v, %d loose objects, %d packs", c, running, loose, packs)
	}
	// A commit that commits nothing (the file is as committed) doesn't count.
	if err := st.GitCommit("", "Nothing", filepath.Join(st.Cfg.Data, "p1.md")); err != nil {
		t.Fatal(err)
	}
	if c, _ := state(); c != 3 {
		t.Errorf("a commit of nothing counted: %d", c)
	}
	// Up to the one before PackEvery: nothing.
	set(history.PackEvery-2, false)
	commit()
	if c, running := state(); c != history.PackEvery-1 || running {
		t.Fatalf("one before: counted %d, running %v", c, running)
	}
	// While a pack runs (here: one that never ends), the next starts none.
	set(history.PackEvery-1, true)
	commit()
	commit()
	time.Sleep(100 * time.Millisecond)
	if c, running := state(); c != history.PackEvery+1 || !running {
		t.Errorf("while one runs: counted %d, running %v", c, running)
	}
	if l, p := gitObjects(t, st); p != 0 || l <= loose {
		t.Errorf("a second pack ran beside the first: %d loose objects, %d packs", l, p)
	}
	// It ended: the next commit packs, what it made too or not (it runs beside).
	set(history.PackEvery+1, false)
	commit()
	if !packed(st, 30*time.Second) {
		t.Fatal("the pack didn't end")
	}
	if c, _ := state(); c != 0 {
		t.Errorf("counted after a pack started: %d", c)
	}
	if l, p := gitObjects(t, st); p != 1 || l > 3 {
		t.Errorf("after the pack: %d loose objects, %d packs", l, p)
	}
	// The PackEvery-th commit packs, counted from there.
	for range history.PackEvery - 1 {
		st.Packing.Lock()
		st.Packing.Commits++ // a commit, without git
		st.Packing.Unlock()
	}
	if _, running := state(); running {
		t.Fatal("packed before its time")
	}
	commit()
	if c, running := state(); c != 0 || !packed(st, 30*time.Second) {
		t.Errorf("the %dth commit: counted %d, running %v", history.PackEvery, c, running)
	}
	if _, p := gitObjects(t, st); p != 2 {
		t.Errorf("packs after the second: %d", p)
	}
	// The loose objects go while no commit runs: with a commit under way
	// (here: its lock held) the pack is made and waits with removing them.
	commit()
	commit()
	before, _ := gitObjects(t, st)
	st.CommitMu.Lock()
	set(0, true)
	go st.PackNow(0)
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if _, p := gitObjects(t, st); p == 3 {
			break
		}
	}
	time.Sleep(100 * time.Millisecond)
	l, p := gitObjects(t, st)
	_, running := state()
	st.CommitMu.Unlock()
	if p != 3 || l != before || before < 4 || !running {
		t.Errorf("beside a commit: %d loose objects (were %d), %d packs, running %v", l, before, p, running)
	}
	if !packed(st, 30*time.Second) {
		t.Fatal("the pack didn't end after the commit")
	}
	if l, p := gitObjects(t, st); l != 0 || p != 3 {
		t.Errorf("after the commit: %d loose objects, %d packs", l, p)
	}
	// At the start: a few loose objects are left alone,
	commit()
	commit()
	st.PackAtStart()
	if !packed(st, 30*time.Second) {
		t.Fatal("the start's look didn't end")
	}
	if l, p := gitObjects(t, st); l < 4 || l >= history.PackLoose || p != 3 || st.LooseObjects() != l {
		t.Errorf("a start with few loose objects: %d (counted %d), %d packs", l, st.LooseObjects(), p)
	}
	// many are packed.
	for i := range history.PackLoose {
		if err := os.WriteFile(filepath.Join(st.Cfg.Data, fmt.Sprintf("loose%d.md", i)), []byte(fmt.Sprintf("# %d\n", i)), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if r := st.RunGit("add", "-A"); r.Code != 0 {
		t.Fatalf("add: %s", r.Stderr)
	}
	if got := st.LooseObjects(); got < history.PackLoose {
		t.Fatalf("loose objects before a start: %d", got)
	}
	st.PackAtStart()
	if !packed(st, 30*time.Second) {
		t.Fatal("the start's pack didn't end")
	}
	if l, p := gitObjects(t, st); l != 0 || p != 4 {
		t.Errorf("after a start: %d loose objects, %d packs", l, p)
	}
	if c, _ := state(); c != 2 {
		t.Errorf("the start's pack changed the count: %d", c)
	}
	// The history is whole: every commit, every page, nothing left to commit.
	if r := st.RunGit("fsck", "--full", "--strict"); r.Code != 0 {
		t.Errorf("fsck: %s%s", r.Stderr, r.Stdout)
	}
	if r := st.RunGit("log", "--format=%s"); strings.Count(r.Stdout, "\nAdd p") != n-1 || !strings.HasPrefix(r.Stdout, fmt.Sprintf("Add p%d.md\n", n)) {
		t.Errorf("the log:\n%s", r.Stdout)
	}
	if r := st.RunGit("show", "HEAD:p1.md"); r.Stdout != "# P\n" {
		t.Errorf("the first page: %q", r.Stdout)
	}
	if r := st.RunGit("status", "--porcelain", "--", "p1.md", fmt.Sprintf("p%d.md", n)); strings.TrimSpace(r.Stdout) != "" {
		t.Errorf("status: %q", r.Stdout)
	}
	commit()
	set(0, true)
	go st.PackNow(0)
	if !packed(st, 30*time.Second) || st.WikiRepo().TimeToJoin() {
		t.Fatal("five packs of a size are to be joined, and were not")
	}
	if l, p := gitObjects(t, st); l != 0 || p != 1 {
		t.Errorf("after the join: %d loose objects, %d packs", l, p)
	}
	// A join lists the packs it stands for under the commit lock (a bulk
	// landing's pack is renamed in before its index names its blobs): with
	// a commit under way it waits, writing nothing, and goes on once the
	// commit has ended; the packs it stands for are dropped after it. Its
	// long write runs beside commits (Repo.Join's tests).
	commit()
	st.CommitMu.Lock()
	joined := make(chan gitrepo.Result, 1)
	go func() { joined <- st.JoinPacks(st.WikiRepo()) }()
	time.Sleep(100 * time.Millisecond)
	l, p = gitObjects(t, st)
	ended := len(joined) != 0
	st.CommitMu.Unlock()
	if p != 1 || l < 3 || ended {
		t.Errorf("a join beside a commit: %d loose objects, %d packs, ended %v", l, p, ended)
	}
	if r := <-joined; r.Code != 0 {
		t.Errorf("the join: %+v", r)
	}
	if l, p := gitObjects(t, st); l != 0 || p != 1 {
		t.Errorf("after the commit: %d loose objects, %d packs", l, p)
	}
	// A wiki without git packs nothing, at the start or later.
	st.Cfg.Caps.History = false
	set(history.PackEvery-1, false)
	st.PackAtStart()
	if err := st.GitCommit("", "No git", filepath.Join(st.Cfg.Data, "p1.md")); err != nil {
		t.Fatal(err)
	}
	if c, running := state(); c != history.PackEvery-1 || running {
		t.Errorf("without git: counted %d, running %v", c, running)
	}
}

// A hung git counts as failed (124), so a request doesn't block on it.
func TestHungGitCountsAsFailed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	start := time.Now()
	r := st.RunGitFor(50*time.Millisecond, "-c", "alias.hang=!sleep 5", "hang")
	if r.Code != 124 || !strings.Contains(r.Stderr, "timed out") || time.Since(start) > 3*time.Second {
		t.Errorf("%+v after %v", r, time.Since(start))
	}
}

// History's Log in a folder fills its Max with the commits that touched
// it, however far back they are among the commits of other folders.
func TestLogInAFolderFillsTheLimit(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	st.GitSetup()
	var want []string
	for i := range 160 {
		name := fmt.Sprintf("hidden/p%d.md", i)
		if i%40 == 0 {
			name = fmt.Sprintf("shown/p%d.md", i)
			want = append([]string{name}, want...)
		}
		writePage(t, st, name)
		st.GitCommit("", "Add "+name, filepath.Join(st.Cfg.Data, name))
	}
	files := func(max int) (got []string) {
		for _, c := range must(portChanges(st, storage.LogAsk{In: storage.Under("shown"), Max: max, Files: true})) {
			for _, f := range c.Files {
				got = append(got, f.Rel)
			}
		}
		return got
	}
	if got := files(3); !reflect.DeepEqual(got, want[:3]) {
		t.Errorf("%v, want %v", got, want[:3])
	}
	if got := files(10); !reflect.DeepEqual(got, want) {
		t.Errorf("all of them: %v", got)
	}
}

// A log of some folders lists the commits git lists for those folders,
// each with all its files: what a message hides doesn't depend on the
// folders.
func TestLogOfFoldersKnowsTheOtherFiles(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	st.GitSetup()
	all := []string{"notes.md", "notes/a.md", "notes/sub/b.md", "notesx/c.md", layouttest.Own("alice", "how to quit.md")}
	var files []string
	for _, name := range all {
		writePage(t, st, name)
		files = append(files, filepath.Join(st.Cfg.Data, name))
	}
	st.GitCommit("", "Add them", files...)
	for _, folders := range [][]string{{"notes"}, {"notes/sub"}, {"notes/sub", "notesx"}, {"nowhere"}} {
		var paths []string
		for _, f := range folders {
			paths = append(paths, f+"/")
		}
		var want []string // as git lists them for the paths alone
		for _, name := range strings.Split(st.RunGit(append([]string{"log", "-z", "-n", "1", "--name-only", "--format=", "--"}, paths...)...).Stdout, "\x00") {
			if name = strings.TrimSpace(name); name != "" {
				want = append(want, name)
			}
		}
		log := must(portChanges(st, storage.LogAsk{In: storage.Under(folders...), Files: true}))
		if len(want) == 0 {
			if len(log) != 0 {
				t.Errorf("%q: %+v", folders, log)
			}
			continue
		}
		if len(log) != 1 {
			t.Errorf("%q: %+v, want one commit", folders, log)
			continue
		}
		var got []string
		for _, f := range log[0].Files {
			got = append(got, f.Rel)
		}
		wantAll := slices.Sorted(slices.Values(all))
		if slices.Sort(got); !slices.Equal(got, wantAll) {
			t.Errorf("%q: the files %q, want all of them %q", folders, got, wantAll)
		}
	}
}

// A folder is a folder only: the log of solo lists no commit for a file
// named solo, only the one that put the folder where the file was; and a
// commit with files of several folders is found by each folder. Each
// folder's commits are held against git's own listing for it.
func TestLogInAFolderTakesAFolderOnly(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	st.GitSetup()
	commit := func(msg string, names ...string) {
		t.Helper()
		var files []string
		for _, name := range names {
			writePage(t, st, name)
			files = append(files, filepath.Join(st.Cfg.Data, name))
		}
		if err := st.GitCommit("", msg, files...); err != nil {
			t.Fatal(err)
		}
	}
	commit("The file", "solo", "other.md", layouttest.Own("alice", "a, b.md"), layouttest.Space("dev", "c to d.md"))
	if err := os.Remove(filepath.Join(st.Cfg.Data, "solo")); err != nil {
		t.Fatal(err)
	}
	if r := st.RunGit("rm", "-q", "--cached", "solo"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	commit("The folder", "solo/a.md", "solo/sub/b.md")
	if r := st.RunGit("log", "-1", "--name-status", "--no-renames", "--format="); !strings.Contains(r.Stdout, "D\tsolo\n") || !strings.Contains(r.Stdout, "A\tsolo/a.md") {
		t.Fatalf("the commit doesn't put the folder where the file was: %q", r.Stdout)
	}
	for _, folders := range [][]string{{"solo"}, {"solo/sub"}, {"solo", "solo/sub"}, {"solo", "dev"}} {
		var paths []string
		for _, f := range folders {
			paths = append(paths, f+"/")
		}
		got := must(portIDs(st, storage.LogAsk{In: storage.Under(folders...)}))
		commits := strings.Fields(st.RunGit(append([]string{"log", "--format=%H", "--"}, paths...)...).Stdout)
		if !slices.Equal(got, commits) {
			t.Errorf("%q: %v, git lists %v", folders, got, commits)
		}
	}
}

// pathSet.takes with what a long watch list and a wide commit ask of it:
// 2000 paths (pages and folders), the 5000 files of one commit.
func BenchmarkPathSetTakes(b *testing.B) {
	paths, files := benchPaths()
	b.ResetTimer()
	for range b.N {
		set, n := history.PathsOf(paths), 0
		for _, f := range files {
			if set.Takes(f) {
				n++
			}
		}
		if n != 400 {
			b.Fatalf("%d files taken", n)
		}
	}
}

// benchPaths: 2000 watched paths, every tenth a folder, and a commit's
// 5000 files, 400 of them in the paths.
func benchPaths() (paths, files []string) {
	for i := range 2000 {
		if i%10 == 0 {
			paths = append(paths, fmt.Sprintf("area-%d/watched-%d/", i%7, i))
		} else {
			paths = append(paths, fmt.Sprintf("area-%d/topic-%d/page-%d.md", i%7, i%50, i))
		}
	}
	for i := range 5000 {
		switch {
		case i%25 == 0:
			files = append(files, fmt.Sprintf("area-%d/watched-%d/sub/page-%d.md", (i/25*10)%7, i/25*10, i))
		case i%25 == 1 && i/25*10+1 < 2000:
			n := i/25*10 + 1
			files = append(files, fmt.Sprintf("area-%d/topic-%d/page-%d.md", n%7, n%50, n))
		default:
			files = append(files, fmt.Sprintf("area-%d/topic-%d/other-%d.md", i%7, i%50, i))
		}
	}
	return paths, files
}

// A wiki whose history has users' commits but no settings file lost its
// users (a clone of its remote): Zonewiki won't start on it, open.
func TestStartKindLostUsers(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	_ = os.Remove(st.ConfigPath()) // testStore's
	st.Cfg.Caps.History = true
	if r := st.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := startKindError(st); err != nil {
		t.Errorf("no commit yet: %v", err)
	}
	st.GitSetup()
	writePage(t, st, "p.md")
	st.GitCommit("", "By Zonewiki", filepath.Join(st.Cfg.Data, "p.md"))
	if err := startKindError(st); err != nil {
		t.Errorf("no users ever: %v", err)
	}
	writePage(t, st, "q.md")
	st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
	err := startKindError(st)
	if err == nil || !strings.Contains(err.Error(), "maria made changes") || strings.Contains(err.Error(), "no-login") {
		t.Fatalf("users in history: %v", err)
	}
}

// A user who committed only as Zonewiki wrote it from 2026-10-27 to 10-31
// (name@leaf) had users too: a start without users is refused as one that
// lost them, and the naming (HadUsersBefore) refuses, on a branch and
// among commits no ref reaches alike; a hand commit with another address
// refuses neither.
func TestStartKindLostUsersCommittedAsLeaf(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct {
		author string
		lost   bool
	}{{"carol <carol@leaf>", false}, {"carol <carol@leaf>", true}, {"dave <dave@example.org>", false}} {
		st := testStore(t, nil)
		_ = os.Remove(st.ConfigPath()) // testStore's
		st.Cfg.Caps.History = true
		if err := st.GitSetup(); err != nil {
			t.Fatal(err)
		}
		writePage(t, st, "q.md")
		if r := st.RunGit("add", "q.md"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if r := st.RunGit("commit", "-q", "-m", "q", "--author="+c.author); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if c.lost {
			if r := st.RunGit("checkout", "-q", "--detach"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			loseRefs(t, st)
		}
		want := strings.HasSuffix(c.author, "@leaf>")
		if err := startKindError(st); (err != nil && strings.Contains(err.Error(), "carol made changes")) != want {
			t.Errorf("%s (refs lost %v), no users: %v", c.author, c.lost, err)
		}
		if err := st.HadUsersBefore(); (err != nil && strings.Contains(err.Error(), "carol made changes")) != want {
			t.Errorf("%s (refs lost %v), the naming: %v", c.author, c.lost, err)
		}
	}
}

// The settings a start reads, not whether their file is there, say whether
// the history is asked: a file emptied (a failed write, a truncation), of
// comments only, of other keys only, or whose users were all removed is
// no login on purpose as little as a missing one, and is refused where the
// history has users; an old no-login = yes or a wiki password beside them
// too (no-login is ignored). A history without users starts in every
// state.
func TestStartKindLostUsersAsksTheSettingsNotTheFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	removed := mustParse(t, "locale = de\n[user maria]\npassword = "+people.HashPassword("pw")+"\n")
	removed.RemoveUser("maria")
	noLogin := map[string]string{
		"missing": "", "empty": "", "comments only": "# a vacation's notes\n\n# nothing set\n",
		"other keys only": "locale = de\nhosts = wiki.example\n", "its users all removed": removed.Text(),
	}
	starts := func(st *Store, name, text string) error {
		t.Helper()
		_ = os.Remove(st.ConfigPath())
		if name != "missing" {
			if err := os.WriteFile(st.ConfigPath(), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		f, err := people.ReadConfigFile(st.ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		s, err := people.LoadSettings(f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		st.StartSettings(s)
		return startKindError(st)
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	st.GitSetup()
	writePage(t, st, "p.md")
	st.GitCommit("", "By Zonewiki", filepath.Join(st.Cfg.Data, "p.md"))
	for name, text := range noLogin {
		if err := starts(st, name, text); err != nil {
			t.Errorf("no users in the history, %s: %v", name, err)
		}
	}
	writePage(t, st, "q.md")
	st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
	for name, text := range noLogin {
		err := starts(st, name, text)
		if err == nil || !strings.Contains(err.Error(), "maria made changes") || strings.Contains(err.Error(), "no-login") ||
			strings.Contains(err.Error(), "create an empty") {
			t.Errorf("users in the history, %s: %v", name, err)
		}
		if err := starts(st, name, text+"no-login = yes\n"); name != "missing" && (err == nil || !strings.Contains(err.Error(), "maria made changes")) {
			t.Errorf("users in the history, %s, no-login = yes: %v", name, err)
		}
	}
	err := starts(st, "a password", "password = "+people.HashPassword("pw")+"\n")
	if err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("users in the history, a wiki password: %v", err)
	}
}

// A wiki without its settings file whose history git can't read isn't
// taken for one without users: not when git can't start (gone from PATH
// since Zonewiki looked: its exit is 1, as a branch's without a commit
// was), nor when HEAD is a branch with no commit beside one with users'.
func TestStartKindLostUsersWhenGitCantSay(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	_ = os.Remove(st.ConfigPath()) // testStore's
	st.Cfg.Caps.History = true
	st.GitSetup()
	writePage(t, st, "q.md")
	st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
	if r := st.RunGit("checkout", "-q", "--orphan", "fresh"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("users on another branch: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := startKindError(st); err == nil {
		t.Error("a git that can't start says no users")
	}
}

// A wiki without its settings file whose .git isn't a folder git can be
// asked about isn't taken for one without users: a .git file pointing at
// the repository (a worktree, --separate-git-dir) is read as git reads it,
// a .git that can't be looked at refuses the start, and so does a history
// with no git on the PATH to read it. No .git at all is no history: the
// start goes ahead.
func TestStartKindLostUsersWithoutAGitFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	_ = os.Remove(st.ConfigPath()) // testStore's
	st.Cfg.Caps.History = false
	if err := startKindError(st); err != nil {
		t.Errorf("no .git, no git: %v", err)
	}
	st.Cfg.Caps.History = true
	if err := startKindError(st); err != nil {
		t.Errorf("no .git: %v", err)
	}
	repo := filepath.Join(t.TempDir(), "repo.git")
	if r := st.RunGit("init", "-q", "--separate-git-dir="+repo); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	writePage(t, st, "q.md")
	st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
	if pagefiles.IsDir(filepath.Join(st.Cfg.Data, ".git")) {
		t.Fatal(".git is a folder, not a file pointing at the repository")
	}
	if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("a .git file: %v", err)
	}
	st.Cfg.Caps.History = false // git not on the PATH
	err := startKindError(st)
	if err == nil || !strings.Contains(err.Error(), "install git") || strings.Contains(err.Error(), "no-login") {
		t.Errorf("a history and no git: %v", err)
	}
	st.Cfg.Caps.History = true
	loop := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	st.Cfg.Data = loop // .git can't be looked at (a symlink loop: not root-only, as a folder without permission is)
	if err := startKindError(st); err == nil {
		t.Error("a .git that can't be looked at says no users")
	}
}

// A .git symlink to a repository that is gone (an unmounted volume, a
// deleted folder), no settings file: the start (StartKind and GitSetup,
// as a start asks them) is refused, and no new repository
// is made at the symlink's target, whose fresh history would have no users.
// Nor is an empty .git folder taken for no users.
func TestStartKindLostUsersWithABrokenGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	_ = os.Remove(st.ConfigPath()) // testStore's
	st.Cfg.Caps.History = true
	gone := filepath.Join(t.TempDir(), "wiki.git")
	if err := os.Symlink(gone, filepath.Join(st.Cfg.Data, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := startKindError(st); err == nil {
		t.Error("before GitSetup: a dangling .git says no users")
	}
	if err := st.GitSetup(); err == nil {
		t.Error("GitSetup goes ahead with a dangling .git")
	}
	if pagefiles.Exists(gone) {
		t.Error("GitSetup made a repository at the symlink's target")
	}
	if err := startKindError(st); err == nil {
		t.Error("after GitSetup: no users, the wiki starts without a login")
	}
	// A .git folder git doesn't take for a repository (an empty mount
	// point) in another repository's folder: the history read isn't that
	// one's, which has no users' commits.
	outer := t.TempDir()
	st.Cfg.Data = outer
	if r := st.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	st.SetCommitter()
	if r := st.RunGit("commit", "-q", "--allow-empty", "-m", "Outer"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	st.Cfg.Data = filepath.Join(outer, "wiki")
	if err := os.MkdirAll(filepath.Join(st.Cfg.Data, ".git"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := startKindError(st); err == nil {
		t.Error("an empty .git in another repository's folder: that one's history says no users")
	}
}

// A .git whose branches are lost (refs and packed-refs gone: a botched
// copy) while its objects, packed here, still hold a user's commit, no
// settings file: the history can't say there were no users, so the start
// is refused. A repository with no commit yet still starts, and so does one
// with only an added file (a blob, no commit): a first start whose
// "Initial import" failed.
func TestStartKindLostUsersWithItsBranchesLost(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	_ = os.Remove(st.ConfigPath()) // testStore's
	st.Cfg.Caps.History = true
	if r := st.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := startKindError(st); err != nil {
		t.Errorf("no commit yet: %v", err)
	}
	writePage(t, st, "q.md")
	if r := st.RunGit("add", "q.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := startKindError(st); err != nil {
		t.Errorf("an added file, no commit: %v", err)
	}
	st.SetCommitter()
	st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
	if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Fatalf("maria's commit: %v", err)
	}
	if r := st.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, st)
	err := startKindError(st)
	if err == nil || !strings.Contains(err.Error(), "maria made changes") || strings.Contains(err.Error(), "no-login") {
		t.Errorf("branches lost, a user's commit kept: %v", err)
	}
}

// loseRefs deletes every ref of the wiki's repository, loose and packed
// (a botched copy), and leaves HEAD and the objects.
func loseRefs(t *testing.T, st *Store) {
	t.Helper()
	if r := st.RunGit("pack-refs", "--all"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	git := filepath.Join(st.Cfg.Data, ".git")
	if err := os.Remove(filepath.Join(git, "packed-refs")); err != nil {
		t.Fatal(err)
	}
	_ = filepath.WalkDir(filepath.Join(git, "refs"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			err = os.Remove(path)
		}
		return err
	})
	if r := st.RunGit("for-each-ref"); r.Code != 0 || r.Stdout != "" {
		t.Fatalf("refs left: %d %q %s", r.Code, r.Stdout, r.Stderr)
	}
}

// A user's commit no branch reaches, no settings file, is found among the
// repository's objects and refuses the start: the branches lost but a tag,
// another ref or a stash left on a commit without users; and a commit
// reachable from a detached HEAD alone. A repository without users whose
// commits no branch reaches (undo's leftovers, a detached HEAD whose
// branch was deleted) starts.
func TestStartKindLostUsersWithCommitsNoBranchReaches(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	setup := func(t *testing.T, user bool) (*Store, string) {
		st := testStore(t, nil)
		_ = os.Remove(st.ConfigPath()) // testStore's
		st.Cfg.Caps.History = true
		if err := st.GitSetup(); err != nil {
			t.Fatal(err)
		}
		writePage(t, st, "q.md")
		author := ""
		if user {
			author = "maria"
		}
		st.GitCommit(author, "q", filepath.Join(st.Cfg.Data, "q.md"))
		head := strings.TrimSpace(st.RunGit("rev-parse", "HEAD").Stdout)
		r := st.RunGit("commit-tree", "-m", "Other", strings.TrimSpace(st.RunGit("rev-parse", "HEAD^{tree}").Stdout))
		if r.Code != 0 || head == "" {
			t.Fatal(r.Stderr)
		}
		return st, strings.TrimSpace(r.Stdout) // a commit without users, which no ref has yet
	}
	for _, ref := range []string{"refs/tags/t", "refs/backup/x", "refs/stash"} {
		st, other := setup(t, true)
		loseRefs(t, st)
		if r := st.RunGit("update-ref", ref, other); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "maria made changes") {
			t.Errorf("only %s left: %v", ref, err)
		}
	}
	st, _ := setup(t, true)
	if r := st.RunGit("checkout", "-q", "--detach"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, st)
	if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("a detached HEAD alone reaches maria's commit: %v", err)
	}
	st, _ = setup(t, false)
	if r := st.RunGit("reset", "-q", "--hard", "HEAD~1"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := startKindError(st); err != nil {
		t.Errorf("no users, a commit no branch reaches: %v", err)
	}
	if r := st.RunGit("checkout", "-q", "--detach"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, st)
	if err := startKindError(st); err != nil {
		t.Errorf("no users, a detached HEAD and no branch: %v", err)
	}
}

// A pack whose index is lost (a bulk add or a repack cut off between the
// pack's rename and its index's) is indexed again by git, so the search
// among all objects reads it: a user's commit there is found, and with no
// settings file the start is refused for it, not for the pack. One git
// can't index (cut short) is objects lost: the start is refused, saying
// to restore the repository. What an interrupted gc leaves in
// objects/pack (tmp_pack_*) and a stray file there don't refuse the start
// of a wiki without users.
func TestStartKindLostUsersWithAPackIndexLost(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	_ = os.Remove(st.ConfigPath()) // testStore's
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if r := st.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	pack := filepath.Join(st.Cfg.Data, ".git", "objects", "pack")
	for _, litter := range []string{"tmp_pack_abc123", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(pack, litter), nil, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := startKindError(st); err != nil {
		t.Errorf("litter in objects/pack: %v", err)
	}
	lone, _ := filepath.Glob(filepath.Join(pack, "*.idx"))
	for _, idx := range lone {
		if err := os.Remove(idx); err != nil {
			t.Fatal(err)
		}
	}
	if err := startKindError(st); err != nil || len(lone) == 0 {
		t.Errorf("%d packs without their index, no user's commit: %v", len(lone), err)
	}
	writePage(t, st, "q.md")
	st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
	if r := st.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, st)
	idx, _ := filepath.Glob(filepath.Join(pack, "*.idx"))
	if len(idx) != 1 {
		t.Fatalf("packs: %v", idx)
	}
	if err := os.Remove(idx[0]); err != nil {
		t.Fatal(err)
	}
	if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("a pack without its index holding maria's commit, the refs lost: %v", err)
	}
	if !pagefiles.Exists(idx[0]) {
		t.Errorf("the pack's index wasn't written again")
	}
	// Cut short: the history can't be read, said so, without the
	// no-login advice of a lost settings file.
	if err := os.Remove(idx[0]); err != nil {
		t.Fatal(err)
	}
	packFile := strings.TrimSuffix(idx[0], ".idx") + ".pack"
	if err := os.Chmod(packFile, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(packFile, 40); err != nil {
		t.Fatal(err)
	}
	if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "restore the repository") || strings.Contains(err.Error(), "no-login") {
		t.Errorf("a pack cut short without its index, the refs lost: %v", err)
	}
}

// A pack whose index is there but empty or corrupt, the refs lost, no
// settings file: git lists none of its objects, says why on stderr and
// exits 0, so the start is refused. A partial clone without users, whose
// listing warns of its promisor remote on stderr, starts.
func TestStartKindLostUsersWithABadPackIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for name, idx := range map[string][]byte{"empty": nil, "corrupt": bytes.Repeat([]byte{0xff, 0, 0x7f, 1}, 300)} {
		st := testStore(t, nil)
		_ = os.Remove(st.ConfigPath()) // testStore's
		st.Cfg.Caps.History = true
		if err := st.GitSetup(); err != nil {
			t.Fatal(err)
		}
		writePage(t, st, "q.md")
		st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
		if r := st.RunGit("repack", "-adq"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		loseRefs(t, st)
		found, _ := filepath.Glob(filepath.Join(st.Cfg.Data, ".git", "objects", "pack", "*.idx"))
		if len(found) != 1 {
			t.Fatalf("packs: %v", found)
		}
		// git writes a pack's index read-only: written over by its owner,
		// not by root's capability to write past a file's mode.
		if err := os.Chmod(found[0], 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(found[0], idx, 0o666); err != nil {
			t.Fatal(err)
		}
		if err := startKindError(st); err == nil {
			t.Errorf("a pack index %s, the refs lost: no users", name)
		}
	}
	src := testStore(t, nil)
	src.Cfg.Caps.History = true
	if err := src.GitSetup(); err != nil {
		t.Fatal(err)
	}
	st := testStore(t, nil)
	_ = os.Remove(st.ConfigPath()) // testStore's
	st.Cfg.Caps.History = true
	_ = os.RemoveAll(st.Cfg.Data)
	if r := pinnedFindGit(src.Cfg.Data, "-c", "uploadpack.allowFilter=true", "clone", "-q", "--filter=blob:none", "file://"+src.Cfg.Data, st.Cfg.Data); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := startKindError(st); err != nil {
		t.Errorf("a partial clone without users: %v", err)
	}
}

// What the repository's own files and config say can't hide a user's
// commit from the history reads, every branch intact, no settings file: a
// .mailmap in the data folder (a clone brings a tracked one along) or one
// named in the config (mailmap.file, mailmap.blob), which git applies
// before --author matches; a replace ref swapping the commit for a copy
// without users; an output encoding (i18n.logOutputEncoding, or
// i18n.commitEncoding, its default) that --author's ASCII doesn't match.
func TestStartKindLostUsersWhatTheRepositorySaysCantHide(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cases := map[string]func(st *Store, maria string) []string{
		".mailmap": func(st *Store, _ string) []string {
			return writeMailmap(t, filepath.Join(st.Cfg.Data, ".mailmap"), nil)
		},
		"mailmap.file": func(st *Store, _ string) []string {
			mm := filepath.Join(t.TempDir(), "mailmap")
			return writeMailmap(t, mm, []string{"config", "mailmap.file", mm})
		},
		"mailmap.blob": func(st *Store, _ string) []string {
			r := st.RunGitIn(history.GitTimeout, "Maria <maria@example.org> <maria@zone>\n", "hash-object", "-w", "--stdin")
			return []string{"config", "mailmap.blob", strings.TrimSpace(r.Stdout)}
		},
		"a replace ref": func(st *Store, maria string) []string {
			r := st.RunGit("commit-tree", "-m", "Copy", maria+"^{tree}")
			return []string{"replace", maria, strings.TrimSpace(r.Stdout)}
		},
		"i18n.logOutputEncoding": func(*Store, string) []string {
			return []string{"config", "i18n.logOutputEncoding", "UTF-16"}
		},
		"i18n.commitEncoding": func(*Store, string) []string {
			return []string{"config", "i18n.commitEncoding", "UTF-16"}
		},
	}
	for name, hide := range cases {
		st := testStore(t, nil)
		_ = os.Remove(st.ConfigPath()) // testStore's
		st.Cfg.Caps.History = true
		if err := st.GitSetup(); err != nil {
			t.Fatal(err)
		}
		writePage(t, st, "q.md")
		st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
		if args := hide(st, strings.TrimSpace(st.RunGit("rev-parse", "HEAD").Stdout)); args != nil {
			if r := st.RunGit(args...); r.Code != 0 {
				t.Fatal(name, r.Stderr)
			}
		}
		if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "maria made changes") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// writeMailmap writes a mailmap giving maria@zone's commits another name
// and address at path, and returns then.
func writeMailmap(t *testing.T, path string, then []string) []string {
	t.Helper()
	if err := os.WriteFile(path, []byte("Maria <maria@example.org> <maria@zone>\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return then
}

// A user's commit made while i18n.commitEncoding named an encoding ASCII
// isn't part of (UTF-16, EBCDIC): git commit writes the bytes as given and
// the encoding in the commit's header, which log converted from before
// --author matched, so neither the branches' search nor the objects' found
// the user. No settings file: the start is refused, branches intact or lost.
func TestStartKindLostUsersWhatACommitsEncodingCantHide(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, enc := range []string{"UTF-16", "IBM037"} {
		st := testStore(t, nil)
		_ = os.Remove(st.ConfigPath()) // testStore's
		st.Cfg.Caps.History = true
		if err := st.GitSetup(); err != nil {
			t.Fatal(err)
		}
		st.RunGit("config", "i18n.commitEncoding", enc)
		writePage(t, st, "q.md")
		st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
		if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "had users") {
			t.Errorf("%s, branches intact: %v", enc, err)
		}
		loseRefs(t, st)
		if err := startKindError(st); err == nil || !strings.Contains(err.Error(), "had users") {
			t.Errorf("%s, refs lost: %v", enc, err)
		}
	}
}

// A data folder git calls of "dubious ownership" (a container running as
// root on a bind mount the host user owns), with no settings file: its
// first start goes ahead, without a history, as it did; with users in its
// history it is refused as one whose settings file was lost, not with
// git's ownership message. The history read names its repository
// (--git-dir, which alone makes git read it; safe.directory beside it:
// usersInHistory), so this holds the answer, not which of the two gave it.
func TestStartKindLostUsersInAFolderOfAnotherOwner(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nGIT_TEST_ASSUME_DIFFERENT_OWNER=1 exec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	for _, users := range []bool{false, true} {
		st := testStore(t, nil)
		_ = os.Remove(st.ConfigPath()) // testStore's
		st.Cfg.Caps.History = true
		if users {
			st.GitSetup()
			writePage(t, st, "q.md")
			st.GitCommit("maria", "By maria", filepath.Join(st.Cfg.Data, "q.md"))
		}
		t.Setenv("PATH", bin)
		if err := st.GitSetup(); err != nil {
			t.Fatal(err)
		}
		if r := pinnedFindGit(st.Cfg.Data, "status"); !strings.Contains(r.Stderr, "dubious ownership") {
			t.Fatalf("git doesn't take the folder for another user's: %d %s", r.Code, r.Stderr)
		}
		err := startKindError(st)
		if !users && err != nil {
			t.Errorf("a fresh folder's start is refused: %v", err)
		}
		if users && (err == nil || !strings.Contains(err.Error(), "maria made changes")) {
			t.Errorf("users in history: %v", err)
		}
		t.Setenv("PATH", path)
	}
}

// A wiki's repository is told not to look for differences between uploads
// when it packs (NoDeltaForUploads): its own attributes, in no commit,
// written once and beside what is there.
func TestNoDeltaForUploads(t *testing.T) {
	t.Parallel()
	st := testStore(t, map[string]string{"p": "# P\n"})
	st.Cfg.Caps.History = true
	st.GitSetup()
	if !pagefiles.IsDir(filepath.Join(st.Cfg.Data, ".git")) {
		t.Fatal("no repository")
	}
	path := filepath.Join(st.Cfg.Data, ".git", "info", "attributes")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("*.psd binary"), 0o666); err != nil {
		t.Fatal(err)
	}
	history.NoDeltaForUploads(st.Cfg.Data)
	history.NoDeltaForUploads(st.Cfg.Data)
	b, _ := os.ReadFile(path)
	if want := "*.psd binary\n_assets/** -delta\nspaces/*/_assets/** -delta\n_tasks/files/*/_assets/** -delta\nspaces/*/_tasks/files/*/_assets/** -delta\nspaces/~/*/_assets/** -delta\nspaces/~/*/_tasks/files/*/_assets/** -delta\nspaces/~/*/*/_assets/** -delta\nspaces/~/*/*/_tasks/files/*/_assets/** -delta\n"; string(b) != want {
		t.Errorf("attributes: %q, want %q", b, want)
	}
	if out := st.RunGitEnv(history.GitTimeout, "", []string{"GIT_LITERAL_PATHSPECS=0"}, "check-attr", "delta", "--", "_assets/photo.png", "spaces/~/anna/_assets/a.pdf", "p.md").Stdout; !strings.Contains(out, "_assets/photo.png: delta: unset") ||
		!strings.Contains(out, "spaces/~/anna/_assets/a.pdf: delta: unset") || !strings.Contains(out, "p.md: delta: unspecified") {
		t.Errorf("git reads them as: %s", out)
	}
	if out := st.RunGit("status", "--porcelain").Stdout; strings.Contains(out, "attributes") {
		t.Errorf("the attributes are in the work tree: %s", out)
	}
}

// storeGitWrites: helpers that change the test wiki's pages and commit each
// change, as Zonewiki's page writes do (rel: a file's path in the wiki).
type storeGitWrites struct{ t *testing.T }

func (g storeGitWrites) at(st *Store, rel string) string {
	return filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
}

func (g storeGitWrites) write(st *Store, rel, text string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(st, rel)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(g.at(st, rel), []byte(text), 0o666); err != nil {
		g.t.Fatal(err)
	}
	if err := st.GitCommit("", "Save "+rel, g.at(st, rel)); err != nil {
		g.t.Fatal(err)
	}
}

func (g storeGitWrites) move(st *Store, from, to string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(st, to)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if err := os.Rename(g.at(st, from), g.at(st, to)); err != nil {
		g.t.Fatal(err)
	}
	if err := st.GitCommit("", "Rename "+from, g.at(st, from), g.at(st, to)); err != nil {
		g.t.Fatal(err)
	}
}

func (g storeGitWrites) remove(st *Store, rel string) {
	g.t.Helper()
	if err := os.Remove(g.at(st, rel)); err != nil {
		g.t.Fatal(err)
	}
	if err := st.GitCommit("", "Delete "+rel, g.at(st, rel)); err != nil {
		g.t.Fatal(err)
	}
}

// Zonewiki writes the commit-graph, with the paths each commit changed, when it
// packs, and at the start for a wiki that has none (git's own maintenance,
// which would write it, is off): a log of one path asks its filters.
func TestTheCommitGraphIsWritten(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	st.GitSetup()
	if !packed(st, 10*time.Second) {
		t.Fatal("a pack runs before the test")
	}
	storeGitWrites{t}.write(st, "p.md", "# P\n")
	repo := st.WikiRepo()
	if repo.HasGraph() {
		t.Fatal("a graph before the start")
	}
	st.PackAtStart()
	if !packed(st, 30*time.Second) || !repo.HasGraph() {
		t.Fatal("no graph after the start")
	}
	r := repo.Run(t.Context(), gitrepo.Call{Timeout: time.Minute, Env: []string{"GIT_TRACE2_PERF=1"}},
		"log", "--format=%H", "--", "index.md")
	if !strings.Contains(r.Stderr, `"filter_not_present":0`) {
		t.Errorf("the log didn't use the graph's filters: %s", r.Stderr)
	}
}

// A wiki folder inside another repository's working tree gets a
// repository of its own only where the outer one ignores the folder (a
// home folder kept in git for its dotfiles); otherwise Zonewiki refuses to
// start, and says how to go on. A folder that is a repository already is
// the wiki's wherever it lies, and a folder in no repository is made one.
func TestAWikiInsideAnotherRepository(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	start := func(dir string) error {
		t.Helper()
		st := testStore(t, nil)
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		st.Cfg.Data, st.Cfg.Caps.History = real, true
		return st.GitSetup()
	}
	outer, _ := filepath.EvalSymlinks(t.TempDir())
	git(outer, "init", "-q")
	notes := filepath.Join(outer, "docs", "notes")
	if err := os.MkdirAll(notes, 0o777); err != nil {
		t.Fatal(err)
	}

	// Not ignored: refused, nothing made, and the message says how to go on.
	err := start(notes)
	if err == nil || !strings.Contains(err.Error(), "is inside the git repository "+outer) ||
		!strings.Contains(err.Error(), ".gitignore (docs/notes/)") {
		t.Fatalf("not refused as it should be: %v", err)
	}
	if _, err := os.Stat(filepath.Join(notes, ".git")); err == nil {
		t.Error("a nested repository was made all the same")
	}

	// Ignored by the outer repository (the folder, or a folder above it): its own repository.
	for _, ignore := range []string{"docs/notes/\n", "docs/\n", "*\n"} {
		if err := os.WriteFile(filepath.Join(outer, ".gitignore"), []byte(ignore), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := start(notes); err != nil {
			t.Fatalf("ignored as %q, refused: %v", ignore, err)
		}
		if _, err := os.Stat(filepath.Join(notes, ".git")); err != nil {
			t.Fatalf("ignored as %q, no repository made", ignore)
		}
		_ = os.RemoveAll(filepath.Join(notes, ".git"))
	}

	// A folder whose name has glob characters is judged by that name alone.
	odd := filepath.Join(outer, "a*", "x")
	if err := os.MkdirAll(odd, 0o777); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(outer, "ab", "x"), 0o777)
	if err := os.WriteFile(filepath.Join(outer, ".gitignore"), []byte("ab/\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := start(odd); err == nil {
		t.Error("a*/x passed for ab/x, which is ignored")
	}

	// A repository already (made by hand, or by Zonewiki before): the wiki's, wherever it lies.
	_ = os.Remove(filepath.Join(outer, ".gitignore"))
	git(notes, "init", "-q")
	if err := start(notes); err != nil {
		t.Fatalf("an existing repository refused: %v", err)
	}

	// The outer repository's own top is no folder inside it: Zonewiki goes on with it.
	if err := start(outer); err != nil {
		t.Fatalf("the repository's top refused: %v", err)
	}
}

// TestZonewikisOwnCommitsShowNoName: Zonewiki's own commits show no author,
// under its name now and under "Zone", the name older wikis' commits carry.
func TestZonewikisOwnCommitsShowNoName(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	withUsers(t, st, "alice")
	for name, want := range map[string]string{"Zonewiki": "", "Zone": "", "alice": "alice"} {
		if got := st.CommitAuthor(name); got != want {
			t.Errorf("CommitAuthor(%q) = %q, want %q", name, got, want)
		}
	}
}

// A start removes the index.lock a git that was stopped while it wrote the
// index left, if it is older than a minute, so commits go through again; a
// younger one (a person running git by hand) is left where it is, and so is
// one from the future (a clock set back since).
func TestGitSetupRemovesAStaleIndexLock(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, tc := range []struct {
		age  time.Duration
		left bool
	}{{2 * time.Minute, false}, {0, true}, {-2 * time.Minute, true}} {
		st := testStore(t, nil)
		st.Cfg.Caps.History = true
		st.GitSetup()
		lock := filepath.Join(st.Cfg.Data, ".git", "index.lock")
		if err := os.WriteFile(lock, nil, 0o666); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-tc.age)
		if err := os.Chtimes(lock, at, at); err != nil {
			t.Fatal(err)
		}
		st.GitSetup() // the next start
		writePage(t, st, "p.md")
		err := st.GitCommit("", "Add p.md", filepath.Join(st.Cfg.Data, "p.md"))
		if _, statErr := os.Stat(lock); (statErr == nil) != tc.left || (err == nil) == tc.left {
			t.Errorf("lock %v old: left %v, commit %v", tc.age, statErr == nil, err)
		}
	}
}

// gitStoreRepo: a store with git on, its wiki a repository with its first
// commit, for the tests of the git side.
func gitStoreRepo(t *testing.T) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return st
}

// gitStoreWrite writes text to the file rel in st's wiki.
func gitStoreWrite(t *testing.T, st *Store, rel, text string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// The git side is the store's storage.Remote, asked as of any store:
// pointRemote points origin at git-remote (added, then its url set), with
// git alone; Point says git's words where it can't.
func TestGitSidePointsTheRemote(t *testing.T) {
	st := gitStoreRepo(t)
	st.Cfg.Caps = gitCaps(true) // with git: it takes git-remote (Caps.Remote)
	origin := func() string { return strings.TrimSpace(st.RunGit("remote", "get-url", "origin").Stdout) }
	remote := func(url string) {
		s := *st.Current.Load()
		s.GitRemote = url
		st.Current.Store(&s)
		st.pointRemote()
	}
	remote("https://example.org/one.git")
	remote("https://example.org/two.git")
	if got := origin(); got != "https://example.org/two.git" {
		t.Errorf("origin %q after two settings, want the second", got)
	}
	st.Cfg.Caps = gitCaps(false)
	remote("https://example.org/three.git")
	if got := origin(); got != "https://example.org/two.git" {
		t.Errorf("origin %q without git, want it left", got)
	}
	plain := testStore(t, nil)
	r, ok := storage.RemoteOf(plain.Side())
	if !ok {
		t.Fatal("the git side has no remote")
	}
	if err := r.Point(context.Background(), "https://example.org/one.git"); err == nil {
		t.Error("pointed a folder with no repository")
	}
}

// The wiki's git reads "local" as the wiki's timezone where one is set
// (ZoneEnv: TZ), as the process's where none is.
func TestWikiGitZoneEnv(t *testing.T) {
	st := gitStoreRepo(t)
	if env := st.ZoneEnv(); env != nil {
		t.Fatalf("%v, want none without a timezone", env)
	}
	s := *st.Settings()
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("no zone data")
	}
	s.Timezone, s.Zone = "Asia/Tokyo", tokyo
	st.Current.Store(&s)
	if env := st.ZoneEnv(); !slices.Equal(env, []string{"TZ=Asia/Tokyo"}) {
		t.Fatalf("%v, want TZ=Asia/Tokyo", env)
	}
	if r := st.RunGit("log", "-1", "--date=format-local:%z", "--format=%ad"); r.Code != 0 || strings.TrimSpace(r.Stdout) != "+0900" {
		t.Errorf("%+v, want the commit's time in Tokyo's zone", r)
	}
}

// RunGitPaths in the wiki: no paths, git isn't run (none would mean
// every file); paths, the command takes them (add stages each).
// RunGitShares: the outputs of each share, one after the other, where
// the paths don't fit in one; no paths, git runs with none; a failure
// ends it with git's code.
func TestWikiGitPathsAndShares(t *testing.T) {
	st := gitStoreRepo(t)
	gitStoreWrite(t, st, "a.md", "a\n")
	gitStoreWrite(t, st, "b.md", "b\n")
	if r := st.RunGitPaths(nil, "add"); r != (GitResult{}) {
		t.Fatalf("%+v, want git not run", r)
	}
	if r := st.RunGit("diff", "--cached", "--name-only"); r.Code != 0 || r.Stdout != "" {
		t.Fatalf("%+v, want nothing staged by no paths", r)
	}
	if r := st.RunGitPaths([]string{"a.md", "b.md"}, "add"); r.Code != 0 {
		t.Fatalf("add: %+v", r)
	}
	pad := make([]string, 2500) // 250 kB of paths: more than a share
	for i := range pad {
		pad[i] = fmt.Sprintf("none/%095d", i)
	}
	paths := append(append([]string{"a.md"}, pad...), "b.md")
	if r := st.RunGitShares(paths, "ls-files", "--cached"); r.Code != 0 || r.Stdout != "a.md\nb.md\n" {
		t.Errorf("%+v, want a.md from the first share, b.md from the last", r)
	}
	if r := st.RunGitShares(nil, "ls-files", "--cached"); r.Code != 0 || !strings.Contains(r.Stdout, "a.md\nb.md\n") {
		t.Errorf("%+v, want every file staged with no paths", r)
	}
	if r := st.RunGitShares(paths, "ls-files", "--error-unmatch"); r.Code == 0 || strings.Contains(r.Stdout, "b.md") {
		t.Errorf("%+v, want the first share's failure, the last share not run", r)
	}
}

// OwnerError asks the wiki's folder: nil where it is the runner's, an
// error naming the repository its .git file names once that is another
// user's.
func TestWikiGitOwnerError(t *testing.T) {
	st := testStore(t, nil)
	if err := st.OwnerError(); err != nil {
		t.Fatalf("own folder: %v", err)
	}
	other := "/" // root's: another user's for a user
	if os.Geteuid() == 0 {
		other = t.TempDir()
		if err := os.Lchown(other, 54321, -1); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, ".git"), []byte("gitdir: "+other+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.OwnerError(); err == nil || !strings.Contains(err.Error(), other) {
		t.Errorf("another user's repository %s: %v", other, err)
	}
}

// UncommittedFileOf: the file by its path as its title, its last
// change's day and how long ago; a file not there, its path alone.
func TestWikiGitUncommittedFileOf(t *testing.T) {
	st := testStore(t, nil)
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local)
	clock(t, st, at)
	gitStoreWrite(t, st, "notes/a.txt", "a\n")
	then := at.Add(-3 * time.Hour)
	if err := os.Chtimes(filepath.Join(st.Cfg.Data, "notes", "a.txt"), then, then); err != nil {
		t.Fatal(err)
	}
	want := UncommittedFile{Filepath: "notes/a.txt", Title: "notes/a.txt", Mtime: then.Format("2006-01-02"), Rel: "3 hours ago"}
	if f := st.UncommittedFileOf("notes/a.txt"); f != want {
		t.Errorf("%+v, want %+v", f, want)
	}
	if f := st.UncommittedFileOf("gone.md"); f != (UncommittedFile{Filepath: "gone.md", Title: "gone.md"}) {
		t.Errorf("%+v, want its path alone", f)
	}
}
