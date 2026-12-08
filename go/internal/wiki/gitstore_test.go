package wiki_test

import (
	"bytes"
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
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestRelativeTime(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	at := wikitest.Clock(t, wk, time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local))
	for _, c := range []struct {
		ago  time.Duration
		want string
	}{
		{5 * time.Second, "just now"}, {65 * time.Second, "1 minute ago"}, {5*time.Minute + 5*time.Second, "5 minutes ago"},
		{61 * time.Minute, "1 hour ago"}, {181 * time.Minute, "3 hours ago"}, {24*time.Hour + time.Minute, "1 day ago"},
		{240*time.Hour + time.Minute, "10 days ago"}, {65 * 24 * time.Hour, "2 months ago"},
		{366 * 24 * time.Hour, "1 year ago"}, {800 * 24 * time.Hour, "2 years ago"},
	} {
		if got := wk.RelativeTime(at.Add(-c.ago)); got != c.want {
			t.Errorf("%v ago: %q, want %q", c.ago, got, c.want)
		}
	}
}

func TestCommitMessage(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"notes.md": "Save notes", "journal/day.md": "Save journal/day", "_assets/a.png": "Update _assets/a.png",
	} {
		if got := history.CommitMessage(path); got != want {
			t.Errorf("CommitMessage(%q) = %q, want %q", path, got, want)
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
	wk := wikitest.New(t, nil)
	for _, key := range []string{"maintenance.autoDetach", "gc.autoDetach"} {
		if r := wk.RunGit("config", "--get", key); strings.TrimSpace(r.Stdout) != "false" {
			t.Errorf("%s: %q", key, r.Stdout)
		}
	}
	// Nor does a commit pack: Zonewiki does, between commits (packSoon).
	for key, want := range map[string]string{"gc.auto": "0", "maintenance.auto": "false"} {
		if r := wk.RunGit("config", "--get", key); strings.TrimSpace(r.Stdout) != want {
			t.Errorf("%s: %q, want %s", key, r.Stdout, want)
		}
	}
}

// packed waits for a pack that runs to end (at most limit); false: one still runs.
func packed(wk *wiki.Wiki, limit time.Duration) bool {
	for end := time.Now().Add(limit); ; time.Sleep(5 * time.Millisecond) {
		wk.Packing.Lock()
		running := wk.Packing.Running
		wk.Packing.Unlock()
		if !running || time.Now().After(end) {
			return !running
		}
	}
}

// gitObjects: the wiki's loose objects and packs.
func gitObjects(t *testing.T, wk *wiki.Wiki) (loose, packs int) {
	t.Helper()
	r := wk.RunGit("count-objects", "-v")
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
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	if !packed(wk, 10*time.Second) {
		t.Fatal("a pack runs before the test")
	}
	state := func() (commits int, running bool) {
		wk.Packing.Lock()
		defer wk.Packing.Unlock()
		return wk.Packing.Commits, wk.Packing.Running
	}
	set := func(commits int, running bool) {
		wk.Packing.Lock()
		defer wk.Packing.Unlock()
		wk.Packing.Commits, wk.Packing.Running = commits, running
	}
	n := 0
	commit := func() {
		t.Helper()
		n++
		name := fmt.Sprintf("p%d.md", n)
		wikitest.WritePage(t, wk, name)
		if err := wk.GitCommit("", "Add "+name, filepath.Join(wk.Cfg.Data, name)); err != nil {
			t.Fatal(err)
		}
	}
	// A commit counts, and packs nothing.
	set(0, false)
	for range 3 {
		commit()
	}
	loose, packs := gitObjects(t, wk)
	if c, running := state(); c != 3 || running || loose < 6 || packs != 0 {
		t.Fatalf("after 3 commits: counted %d, running %v, %d loose objects, %d packs", c, running, loose, packs)
	}
	// A commit that commits nothing (the file is as committed) doesn't count.
	if err := wk.GitCommit("", "Nothing", filepath.Join(wk.Cfg.Data, "p1.md")); err != nil {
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
	if l, p := gitObjects(t, wk); p != 0 || l <= loose {
		t.Errorf("a second pack ran beside the first: %d loose objects, %d packs", l, p)
	}
	// It ended: the next commit packs, what it made too or not (it runs beside).
	set(history.PackEvery+1, false)
	commit()
	if !packed(wk, 30*time.Second) {
		t.Fatal("the pack didn't end")
	}
	if c, _ := state(); c != 0 {
		t.Errorf("counted after a pack started: %d", c)
	}
	if l, p := gitObjects(t, wk); p != 1 || l > 3 {
		t.Errorf("after the pack: %d loose objects, %d packs", l, p)
	}
	// The PackEvery-th commit packs, counted from there.
	for range history.PackEvery - 1 {
		wk.Packing.Lock()
		wk.Packing.Commits++ // a commit, without git
		wk.Packing.Unlock()
	}
	if _, running := state(); running {
		t.Fatal("packed before its time")
	}
	commit()
	if c, running := state(); c != 0 || !packed(wk, 30*time.Second) {
		t.Errorf("the %dth commit: counted %d, running %v", history.PackEvery, c, running)
	}
	if _, p := gitObjects(t, wk); p != 2 {
		t.Errorf("packs after the second: %d", p)
	}
	// The loose objects go while no commit runs: with a commit under way
	// (here: its lock held) the pack is made and waits with removing them.
	commit()
	commit()
	before, _ := gitObjects(t, wk)
	wk.CommitMu.Lock()
	set(0, true)
	go wk.PackNow(0)
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if _, p := gitObjects(t, wk); p == 3 {
			break
		}
	}
	time.Sleep(100 * time.Millisecond)
	l, p := gitObjects(t, wk)
	_, running := state()
	wk.CommitMu.Unlock()
	if p != 3 || l != before || before < 4 || !running {
		t.Errorf("beside a commit: %d loose objects (were %d), %d packs, running %v", l, before, p, running)
	}
	if !packed(wk, 30*time.Second) {
		t.Fatal("the pack didn't end after the commit")
	}
	if l, p := gitObjects(t, wk); l != 0 || p != 3 {
		t.Errorf("after the commit: %d loose objects, %d packs", l, p)
	}
	// At the start: a few loose objects are left alone,
	commit()
	commit()
	wk.PackAtStart()
	if !packed(wk, 30*time.Second) {
		t.Fatal("the start's look didn't end")
	}
	if l, p := gitObjects(t, wk); l < 4 || l >= history.PackLoose || p != 3 || wk.LooseObjects() != l {
		t.Errorf("a start with few loose objects: %d (counted %d), %d packs", l, wk.LooseObjects(), p)
	}
	// many are packed.
	for i := range history.PackLoose {
		if err := os.WriteFile(filepath.Join(wk.Cfg.Data, fmt.Sprintf("loose%d.md", i)), []byte(fmt.Sprintf("# %d\n", i)), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if r := wk.RunGit("add", "-A"); r.Code != 0 {
		t.Fatalf("add: %s", r.Stderr)
	}
	if got := wk.LooseObjects(); got < history.PackLoose {
		t.Fatalf("loose objects before a start: %d", got)
	}
	wk.PackAtStart()
	if !packed(wk, 30*time.Second) {
		t.Fatal("the start's pack didn't end")
	}
	if l, p := gitObjects(t, wk); l != 0 || p != 4 {
		t.Errorf("after a start: %d loose objects, %d packs", l, p)
	}
	if c, _ := state(); c != 2 {
		t.Errorf("the start's pack changed the count: %d", c)
	}
	// The history is whole: every commit, every page, nothing left to commit.
	if r := wk.RunGit("fsck", "--full", "--strict"); r.Code != 0 {
		t.Errorf("fsck: %s%s", r.Stderr, r.Stdout)
	}
	if r := wk.RunGit("log", "--format=%s"); strings.Count(r.Stdout, "\nAdd p") != n-1 || !strings.HasPrefix(r.Stdout, fmt.Sprintf("Add p%d.md\n", n)) {
		t.Errorf("the log:\n%s", r.Stdout)
	}
	if r := wk.RunGit("show", "HEAD:p1.md"); r.Stdout != "# P\n" {
		t.Errorf("the first page: %q", r.Stdout)
	}
	if r := wk.RunGit("status", "--porcelain", "--", "p1.md", fmt.Sprintf("p%d.md", n)); strings.TrimSpace(r.Stdout) != "" {
		t.Errorf("status: %q", r.Stdout)
	}
	// A join doesn't wait for a commit, nor a commit for it: with a commit
	// under way (its lock held) the one pack is written, and the packs it
	// stands for stay until the commit has ended.
	commit()
	set(0, true)
	go wk.PackNow(0)
	if !packed(wk, 30*time.Second) || wk.WikiRepo().TimeToJoin() {
		t.Fatal("five packs of a size are to be joined, and were not")
	}
	if l, p := gitObjects(t, wk); l != 0 || p != 1 {
		t.Errorf("after the join: %d loose objects, %d packs", l, p)
	}
	commit()
	wk.CommitMu.Lock()
	joined := make(chan gitrepo.Result, 1)
	go func() { joined <- wk.JoinPacks(wk.WikiRepo()) }()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if _, p := gitObjects(t, wk); p == 2 {
			break
		}
	}
	time.Sleep(100 * time.Millisecond)
	l, p = gitObjects(t, wk)
	wk.CommitMu.Unlock()
	if p != 2 || l < 3 || len(joined) != 0 {
		t.Errorf("a join beside a commit: %d loose objects, %d packs, ended %v", l, p, len(joined) != 0)
	}
	if r := <-joined; r.Code != 0 {
		t.Errorf("the join: %+v", r)
	}
	if l, p := gitObjects(t, wk); l != 0 || p != 1 {
		t.Errorf("after the commit: %d loose objects, %d packs", l, p)
	}
	// A wiki without git packs nothing, at the start or later.
	wk.Cfg.GitEnabled = false
	set(history.PackEvery-1, false)
	wk.PackAtStart()
	if err := wk.GitCommit("", "No git", filepath.Join(wk.Cfg.Data, "p1.md")); err != nil {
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
	wk := wikitest.New(t, nil)
	start := time.Now()
	r := wk.RunGitFor(50*time.Millisecond, "-c", "alias.hang=!sleep 5", "hang")
	if r.Code != 124 || !strings.Contains(r.Stderr, "timed out") || time.Since(start) > 3*time.Second {
		t.Errorf("%+v after %v", r, time.Since(start))
	}
}

// GitLogAll fills its limit with the commits see takes, however far back
// they are: here across several of its (growing) batches.
func TestGitLogAllFillsTheLimit(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	var want []string
	for i := range 160 {
		name := fmt.Sprintf("hidden/p%d.md", i)
		if i%40 == 0 {
			name = fmt.Sprintf("p%d.md", i)
			want = append([]string{name}, want...)
		}
		wikitest.WritePage(t, wk, name)
		wk.GitCommit("", "Add "+name, filepath.Join(wk.Cfg.Data, name))
	}
	see := func(_, path string) bool { return !strings.HasPrefix(path, "hidden/") }
	var got []string
	for _, e := range wikitest.Must(wk.GitLogAll("", nil, 3, see, nil)) {
		got = append(got, e.Files...)
	}
	if !reflect.DeepEqual(got, want[:3]) {
		t.Errorf("%v, want %v", got, want[:3])
	}
	if n := len(wikitest.Must(wk.GitLogAll("", nil, 10, see, nil))); n != 5 { // and the initial import (index.md)
		t.Errorf("all of them: %d", n)
	}
}

// A log of some paths lists of each commit the files git lists for those
// paths, and keeps the commit's other files as outside (for HideNames:
// what a message hides doesn't depend on the paths).
func TestGitLogAllOfPathsKnowsTheOtherFiles(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	all := []string{"notes.md", "notes/a.md", "notes/sub/b.md", "notesx/c.md", "spaces/~/alice/how to quit.md"}
	var files []string
	for _, name := range all {
		wikitest.WritePage(t, wk, name)
		files = append(files, filepath.Join(wk.Cfg.Data, name))
	}
	wk.GitCommit("", "Add them", files...)
	for _, paths := range [][]string{{"notes/"}, {"notes.md"}, {"notes/sub/", "notesx/c.md"}, {"notes//"}, {"notesx/../notes/"}, {"nowhere/"}} {
		var want []string // as git lists them for the paths alone
		for _, name := range strings.Split(wk.RunGit(append([]string{"log", "-z", "-n", "1", "--name-only", "--format=", "--"}, paths...)...).Stdout, "\x00") {
			if name = strings.TrimSpace(name); name != "" {
				want = append(want, name)
			}
		}
		entries := wikitest.Must(wk.GitLogAll("", paths, 10, nil, nil))
		if len(want) == 0 {
			if len(entries) != 0 {
				t.Errorf("%q: %+v", paths, entries)
			}
			continue
		}
		if len(entries) != 1 || !slices.Equal(entries[0].Files, want) || entries[0].Hidden != 0 ||
			len(entries[0].Files)+len(entries[0].Outside) != len(all) || slices.ContainsFunc(entries[0].Outside, func(c wiki.FileChange) bool { return slices.Contains(want, c.Path) }) {
			t.Errorf("%q: %+v, want the files %q", paths, entries, want)
		}
	}
	if e := wikitest.Must(wk.GitLogAll("", nil, 1, nil, nil))[0]; len(e.Files) != len(all) || e.Outside != nil {
		t.Errorf("no paths: %+v", e)
	}
}

// A path with a "/" after it is a folder only, as git reads it: the log of
// solo/ lists no file named solo, in a commit that put the folder where the
// file was neither; and a commit with files of several folders outside the
// paths keeps them all. Each commit's files are held against git's own
// listing for the paths.
func TestGitLogAllTakesAFolderOnlyWithItsSlash(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	commit := func(msg string, names ...string) {
		t.Helper()
		var files []string
		for _, name := range names {
			wikitest.WritePage(t, wk, name)
			files = append(files, filepath.Join(wk.Cfg.Data, name))
		}
		if err := wk.GitCommit("", msg, files...); err != nil {
			t.Fatal(err)
		}
	}
	commit("The file", "solo", "other.md", "spaces/~/alice/a, b.md", "spaces/dev/c to d.md")
	if err := os.Remove(filepath.Join(wk.Cfg.Data, "solo")); err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("rm", "-q", "--cached", "solo"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	commit("The folder", "solo/a.md", "solo/sub/b.md")
	if r := wk.RunGit("log", "-1", "--name-status", "--no-renames", "--format="); !strings.Contains(r.Stdout, "D\tsolo\n") || !strings.Contains(r.Stdout, "A\tsolo/a.md") {
		t.Fatalf("the commit doesn't put the folder where the file was: %q", r.Stdout)
	}
	for _, paths := range [][]string{{"solo/"}, {"solo"}, {"solo", "solo/"}, {"solo/", "solo"}, {"solo/", "other.md"}, {"solo/sub/"}, {"solo/sub"}, {"other.md/"}} {
		entries := wikitest.Must(wk.GitLogAll("", paths, 10, nil, nil))
		commits := strings.Fields(wk.RunGit(append([]string{"log", "--format=%H", "--"}, paths...)...).Stdout)
		if len(entries) != len(commits) {
			t.Errorf("%q: %d commits, git lists %d", paths, len(entries), len(commits))
			continue
		}
		for i, e := range entries {
			var want []string // as git lists the commit's files for the paths alone
			for _, name := range strings.Split(wk.RunGit(append([]string{"diff-tree", "--root", "--no-commit-id", "--name-only", "-r", "-z", e.Sha, "--"}, paths...)...).Stdout, "\x00") {
				if name != "" {
					want = append(want, name)
				}
			}
			all := strings.Count(wk.RunGit("diff-tree", "--root", "--no-commit-id", "--name-only", "-r", "-z", e.Sha).Stdout, "\x00")
			if e.Sha != commits[i] || !slices.Equal(e.Files, want) || len(e.Files)+len(e.Outside) != all {
				t.Errorf("%q, %q: the files %q and outside %q, git lists %q of %d", paths, e.Msg, e.Files, e.Outside, want, all)
			}
		}
	}
	if e := wikitest.Must(wk.GitLogAll("", []string{"other.md"}, 1, nil, nil)); len(e) != 1 || !slices.Equal(e[0].Outside, []wiki.FileChange{{Path: "solo", Kind: 'A'}, {Path: "spaces/dev/c to d.md", Kind: 'A'}, {Path: "spaces/~/alice/a, b.md", Kind: 'A'}}) {
		t.Errorf("the files outside other.md: %+v", e)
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

// A name git would quote without -z (a letter outside ASCII, a space, a
// comma, a quote) comes out of the history as the file's own: in the
// wiki's log (Changes, which judged a quoted name a shared file's), across
// a rename in a page's log, in the latest commits and among the deleted
// pages (which left such a page out).
func TestGitLogsNameFilesAsTheyAre(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	odd := []string{"notes/Kündigung an Chef.md", "notes/Brief, Kopie (1).md", "_assets/Arztbrief März.pdf"}
	for _, name := range odd {
		wikitest.WritePage(t, wk, name)
		wk.GitCommit("", "Add "+name, filepath.Join(wk.Cfg.Data, name))
	}
	var files []string
	for _, e := range wikitest.Must(wk.GitLogAll("", nil, 10, nil, nil)) {
		files = append(files, e.Files...)
	}
	for _, name := range odd {
		if !slices.Contains(files, name) {
			t.Errorf("GitLogAll: %q not in %q", name, files)
		}
		if wk.LatestCommits(10).Files[name] == nil {
			t.Errorf("LatestCommits: no %q", name)
		}
	}
	old, renamed := filepath.Join(wk.Cfg.Data, odd[0]), filepath.Join(wk.Cfg.Data, "notes/Größe.md")
	if err := os.Rename(old, renamed); err != nil {
		t.Fatal(err)
	}
	wk.GitCommit("", "Rename", old, renamed)
	entries := wikitest.Must(wk.GitLog(renamed, 0))
	if len(entries) != 2 || entries[0].Path != "notes/Größe.md" || entries[1].Path != odd[0] {
		t.Errorf("GitLog: %+v", entries)
	}
	if err := os.Remove(filepath.Join(wk.Cfg.Data, odd[1])); err != nil {
		t.Fatal(err)
	}
	wk.GitCommit("", "Delete", filepath.Join(wk.Cfg.Data, odd[1]))
	if deleted := wk.ListDeletedPages(); len(deleted) != 1 || deleted[0].Slug != "notes/Brief, Kopie (1)" {
		t.Errorf("ListDeletedPages: %+v", deleted)
	}
}

// A commit starts only after a NUL: a \x1e in a subject (a tag's name in
// its rename's message) doesn't start another, whose author and files a
// writer would choose.
func TestLogRecordsStartAfterANul(t *testing.T) {
	t.Parallel()
	out := "\x1eaaa\x1falice\x1fRename tag #x\x1ebbb\x1fdana\x1fy\x00\nM\x00notes/a.md\x00\x1eccc\x1fbob\x1fEmpty\x00"
	want := []wiki.LogRecord{
		{Head: "aaa\x1falice\x1fRename tag #x\x1ebbb\x1fdana\x1fy", Fields: []string{"M", "notes/a.md"}},
		{Head: "ccc\x1fbob\x1fEmpty", Fields: nil},
	}
	if got := history.LogRecords(out); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

// Before Zonewiki exits idle, a draft is committed in the name of who wrote it:
// only memory knows, and the next Zonewiki couldn't say.
func TestCommitDrafts(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	t.Cleanup(func() { wk.ForgetDrafts("p.md", "q.md") })
	for _, rel := range []string{"p.md", "q.md"} {
		wikitest.WritePage(t, wk, rel)
	}
	wk.NoteDraft(filepath.Join(wk.Cfg.Data, "p.md"), "alice")
	wk.CommitDrafts()
	if got := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%an: %s", "--", "p.md").Stdout); got != "alice: Save p" {
		t.Errorf("alice's draft: %q", got)
	}
	if wk.IsUncommitted(filepath.Join(wk.Cfg.Data, "p.md")) || !wk.IsUncommitted(filepath.Join(wk.Cfg.Data, "q.md")) {
		t.Error("the draft isn't committed, or a file nobody's draft is")
	}
	if wk.DraftAuthor(filepath.Join(wk.Cfg.Data, "p.md")) != "" {
		t.Error("the draft is still remembered")
	}
}

// A file that isn't a page, left uncommitted by a write whose commit git
// failed, is committed before the exit in its writer's name with the
// words a file's commit has ("Update uploads/x.png"), not a page's "Save".
func TestCommitDraftsOfAFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	path := filepath.Join(wk.Cfg.Data, "uploads", "x.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	realPath := os.Getenv("PATH")
	wikitest.FailingGit(t, "commit")
	if err := wk.GitCommit("alice", "Upload x.png", path); err == nil {
		t.Fatal("the commit didn't fail")
	}
	t.Setenv("PATH", realPath)
	wk.CommitDrafts()
	if got := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%an: %s", "--", "uploads/x.png").Stdout); got != "alice: Update uploads/x.png" {
		t.Errorf("alice's upload: %q", got)
	}
}

// A wiki whose history has users' commits but no settings file lost its
// users (a clone of its remote): Zonewiki won't start on it, open.
func TestMissingUsers(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	_ = os.Remove(wk.ConfigPath()) // testWiki's
	wk.Cfg.GitEnabled = true
	if r := wk.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("no commit yet: %v", err)
	}
	wk.GitSetup()
	wikitest.WritePage(t, wk, "p.md")
	wk.GitCommit("", "By Zonewiki", filepath.Join(wk.Cfg.Data, "p.md"))
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("no users ever: %v", err)
	}
	wikitest.WritePage(t, wk, "q.md")
	wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
	err := wk.MissingUsers()
	if err == nil || !strings.Contains(err.Error(), "maria made changes") || !strings.Contains(err.Error(), "zonewiki config set no-login yes") {
		t.Fatalf("users in history: %v", err)
	}
	wk.Settings().NoLogin = true // no login on purpose
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("with no-login = yes: %v", err)
	}
}

// The settings a start reads, not whether their file is there, say whether
// the history is asked: a file emptied (a failed write, a truncation), of
// comments only, of other keys only, or whose users were all removed is
// no login on purpose as little as a missing one, and is refused where the
// history has users; no-login = yes starts. A user or a password starts
// without git asked (none on the PATH); a history without users starts in
// every state.
func TestMissingUsersAsksTheSettingsNotTheFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	removed := wikitest.MustParse(t, "locale = de\n[user maria]\npassword = "+people.HashPassword("pw")+"\n")
	removed.RemoveUser("maria")
	noLogin := map[string]string{
		"missing": "", "empty": "", "comments only": "# a vacation's notes\n\n# nothing set\n",
		"other keys only": "locale = de\nhosts = wiki.example\n", "its users all removed": removed.Text(),
	}
	starts := func(wk *wiki.Wiki, name, text string) error {
		t.Helper()
		_ = os.Remove(wk.ConfigPath())
		if name != "missing" {
			if err := os.WriteFile(wk.ConfigPath(), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		f, err := people.ReadConfigFile(wk.ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		s, err := people.LoadSettings(f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		wk.StartSettings(s)
		return wk.MissingUsers()
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	wikitest.WritePage(t, wk, "p.md")
	wk.GitCommit("", "By Zonewiki", filepath.Join(wk.Cfg.Data, "p.md"))
	for name, text := range noLogin {
		if err := starts(wk, name, text); err != nil {
			t.Errorf("no users in the history, %s: %v", name, err)
		}
	}
	wikitest.WritePage(t, wk, "q.md")
	wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
	for name, text := range noLogin {
		err := starts(wk, name, text)
		if err == nil || !strings.Contains(err.Error(), "maria made changes") || !strings.Contains(err.Error(), "no-login yes") ||
			strings.Contains(err.Error(), "create an empty") {
			t.Errorf("users in the history, %s: %v", name, err)
		}
		if err := starts(wk, name, text+"no-login = yes\n"); name != "missing" && err != nil {
			t.Errorf("users in the history, %s, no-login = yes: %v", name, err)
		}
	}
	t.Setenv("PATH", t.TempDir()) // git asked would fail
	for _, text := range []string{"[user maria]\npassword = " + people.HashPassword("pw") + "\n", "password = " + people.HashPassword("pw") + "\n"} {
		if err := starts(wk, "a login", text); err != nil {
			t.Errorf("a login, %q: %v", text, err)
		}
	}
}

// A wiki without its settings file whose history git can't read isn't
// taken for one without users: not when git can't start (gone from PATH
// since Zonewiki looked: its exit is 1, as a branch's without a commit
// was), nor when HEAD is a branch with no commit beside one with users'.
func TestMissingUsersWhenGitCantSay(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	_ = os.Remove(wk.ConfigPath()) // testWiki's
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	wikitest.WritePage(t, wk, "q.md")
	wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
	if r := wk.RunGit("checkout", "-q", "--orphan", "fresh"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("users on another branch: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := wk.MissingUsers(); err == nil {
		t.Error("a git that can't start says no users")
	}
}

// A wiki without its settings file whose .git isn't a folder git can be
// asked about isn't taken for one without users: a .git file pointing at
// the repository (a worktree, --separate-git-dir) is read as git reads it,
// a .git that can't be looked at refuses the start, and so does a history
// with no git on the PATH to read it. No .git at all is no history: the
// start goes ahead.
func TestMissingUsersWithoutAGitFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	_ = os.Remove(wk.ConfigPath()) // testWiki's
	wk.Cfg.GitEnabled = false
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("no .git, no git: %v", err)
	}
	wk.Cfg.GitEnabled = true
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("no .git: %v", err)
	}
	repo := filepath.Join(t.TempDir(), "repo.git")
	if r := wk.RunGit("init", "-q", "--separate-git-dir="+repo); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePage(t, wk, "q.md")
	wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
	if pagefiles.IsDir(filepath.Join(wk.Cfg.Data, ".git")) {
		t.Fatal(".git is a folder, not a file pointing at the repository")
	}
	if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("a .git file: %v", err)
	}
	wk.Cfg.GitEnabled = false // git not on the PATH
	err := wk.MissingUsers()
	if err == nil || !strings.Contains(err.Error(), "Install git") || !strings.Contains(err.Error(), "no-login yes") {
		t.Errorf("a history and no git: %v", err)
	}
	wk.Cfg.GitEnabled = true
	loop := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.Data = loop // .git can't be looked at (a symlink loop: not root-only, as a folder without permission is)
	if err := wk.MissingUsers(); err == nil {
		t.Error("a .git that can't be looked at says no users")
	}
}

// A .git symlink to a repository that is gone (an unmounted volume, a
// deleted folder), no settings file: the start (GitSetup, then
// MissingUsers, as MakeReady asks them) is refused, and no new repository
// is made at the symlink's target, whose fresh history would have no users.
// Nor is an empty .git folder taken for no users.
func TestMissingUsersWithABrokenGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	_ = os.Remove(wk.ConfigPath()) // testWiki's
	wk.Cfg.GitEnabled = true
	gone := filepath.Join(t.TempDir(), "wiki.git")
	if err := os.Symlink(gone, filepath.Join(wk.Cfg.Data, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := wk.MissingUsers(); err == nil {
		t.Error("before GitSetup: a dangling .git says no users")
	}
	if err := wk.GitSetup(); err == nil {
		t.Error("GitSetup goes ahead with a dangling .git")
	}
	if pagefiles.Exists(gone) {
		t.Error("GitSetup made a repository at the symlink's target")
	}
	if err := wk.MissingUsers(); err == nil {
		t.Error("after GitSetup: no users, the wiki starts without a login")
	}
	// A .git folder git doesn't take for a repository (an empty mount
	// point) in another repository's folder: the history read isn't that
	// one's, which has no users' commits.
	outer := t.TempDir()
	wk.Cfg.Data = outer
	if r := wk.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	wk.SetCommitter()
	if r := wk.RunGit("commit", "-q", "--allow-empty", "-m", "Outer"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	wk.Cfg.Data = filepath.Join(outer, "wiki")
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, ".git"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := wk.MissingUsers(); err == nil {
		t.Error("an empty .git in another repository's folder: that one's history says no users")
	}
}

// A .git whose branches are lost (refs and packed-refs gone: a botched
// copy) while its objects, packed here, still hold a user's commit, no
// settings file: the history can't say there were no users, so the start
// is refused. A repository with no commit yet still starts, and so does one
// with only an added file (a blob, no commit): a first start whose
// "Initial import" failed.
func TestMissingUsersWithItsBranchesLost(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	_ = os.Remove(wk.ConfigPath()) // testWiki's
	wk.Cfg.GitEnabled = true
	if r := wk.RunGit("init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("no commit yet: %v", err)
	}
	wikitest.WritePage(t, wk, "q.md")
	if r := wk.RunGit("add", "q.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("an added file, no commit: %v", err)
	}
	wk.SetCommitter()
	wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
	if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Fatalf("maria's commit: %v", err)
	}
	if r := wk.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, wk)
	err := wk.MissingUsers()
	if err == nil || !strings.Contains(err.Error(), "maria made changes") || !strings.Contains(err.Error(), "zonewiki config set no-login yes") {
		t.Errorf("branches lost, a user's commit kept: %v", err)
	}
}

// loseRefs deletes every ref of the wiki's repository, loose and packed
// (a botched copy), and leaves HEAD and the objects.
func loseRefs(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	if r := wk.RunGit("pack-refs", "--all"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	git := filepath.Join(wk.Cfg.Data, ".git")
	if err := os.Remove(filepath.Join(git, "packed-refs")); err != nil {
		t.Fatal(err)
	}
	_ = filepath.WalkDir(filepath.Join(git, "refs"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			err = os.Remove(path)
		}
		return err
	})
	if r := wk.RunGit("for-each-ref"); r.Code != 0 || r.Stdout != "" {
		t.Fatalf("refs left: %d %q %s", r.Code, r.Stdout, r.Stderr)
	}
}

// A user's commit no branch reaches, no settings file, is found among the
// repository's objects and refuses the start: the branches lost but a tag,
// another ref or a stash left on a commit without users; and a commit
// reachable from a detached HEAD alone. A repository without users whose
// commits no branch reaches (undo's leftovers, a detached HEAD whose
// branch was deleted) starts.
func TestMissingUsersWithCommitsNoBranchReaches(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	setup := func(t *testing.T, user bool) (*wiki.Wiki, string) {
		wk := wikitest.New(t, nil)
		_ = os.Remove(wk.ConfigPath()) // testWiki's
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
		wikitest.WritePage(t, wk, "q.md")
		author := ""
		if user {
			author = "maria"
		}
		wk.GitCommit(author, "q", filepath.Join(wk.Cfg.Data, "q.md"))
		head := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
		r := wk.RunGit("commit-tree", "-m", "Other", strings.TrimSpace(wk.RunGit("rev-parse", "HEAD^{tree}").Stdout))
		if r.Code != 0 || head == "" {
			t.Fatal(r.Stderr)
		}
		return wk, strings.TrimSpace(r.Stdout) // a commit without users, which no ref has yet
	}
	for _, ref := range []string{"refs/tags/t", "refs/backup/x", "refs/stash"} {
		wk, other := setup(t, true)
		loseRefs(t, wk)
		if r := wk.RunGit("update-ref", ref, other); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "maria made changes") {
			t.Errorf("only %s left: %v", ref, err)
		}
	}
	wk, _ := setup(t, true)
	if r := wk.RunGit("checkout", "-q", "--detach"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, wk)
	if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("a detached HEAD alone reaches maria's commit: %v", err)
	}
	wk, _ = setup(t, false)
	if r := wk.RunGit("reset", "-q", "--hard", "HEAD~1"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("no users, a commit no branch reaches: %v", err)
	}
	if r := wk.RunGit("checkout", "-q", "--detach"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, wk)
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("no users, a detached HEAD and no branch: %v", err)
	}
}

// A pack whose index is lost is an object git can't read, which may hold a
// user's commit (git passes over a .pack without its .idx, so the search
// among all objects finds nothing): with no settings file, the start is
// refused. What an interrupted gc leaves in objects/pack (tmp_pack_*) and
// a stray file there don't refuse the start of a wiki without users.
func TestMissingUsersWithAPackIndexLost(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	_ = os.Remove(wk.ConfigPath()) // testWiki's
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	pack := filepath.Join(wk.Cfg.Data, ".git", "objects", "pack")
	for _, litter := range []string{"tmp_pack_abc123", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(pack, litter), nil, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := wk.MissingUsers(); err != nil {
		t.Errorf("litter in objects/pack: %v", err)
	}
	wikitest.WritePage(t, wk, "q.md")
	wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
	if r := wk.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	loseRefs(t, wk)
	idx, _ := filepath.Glob(filepath.Join(pack, "*.idx"))
	if len(idx) != 1 {
		t.Fatalf("packs: %v", idx)
	}
	if err := os.Remove(idx[0]); err != nil {
		t.Fatal(err)
	}
	if err := wk.MissingUsers(); err == nil {
		t.Error("a pack without its index, the refs lost: no users")
	}
}

// A pack whose index is there but empty or corrupt, the refs lost, no
// settings file: git lists none of its objects, says why on stderr and
// exits 0, so the start is refused. A partial clone without users, whose
// listing warns of its promisor remote on stderr, starts.
func TestMissingUsersWithABadPackIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for name, idx := range map[string][]byte{"empty": nil, "corrupt": bytes.Repeat([]byte{0xff, 0, 0x7f, 1}, 300)} {
		wk := wikitest.New(t, nil)
		_ = os.Remove(wk.ConfigPath()) // testWiki's
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
		wikitest.WritePage(t, wk, "q.md")
		wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
		if r := wk.RunGit("repack", "-adq"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		loseRefs(t, wk)
		found, _ := filepath.Glob(filepath.Join(wk.Cfg.Data, ".git", "objects", "pack", "*.idx"))
		if len(found) != 1 {
			t.Fatalf("packs: %v", found)
		}
		if err := os.WriteFile(found[0], idx, 0o666); err != nil {
			t.Fatal(err)
		}
		if err := wk.MissingUsers(); err == nil {
			t.Errorf("a pack index %s, the refs lost: no users", name)
		}
	}
	src := wikitest.New(t, nil)
	src.Cfg.GitEnabled = true
	if err := src.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wk := wikitest.New(t, nil)
	_ = os.Remove(wk.ConfigPath()) // testWiki's
	wk.Cfg.GitEnabled = true
	_ = os.RemoveAll(wk.Cfg.Data)
	if r := src.RunGit("-c", "uploadpack.allowFilter=true", "clone", "-q", "--filter=blob:none", "file://"+src.Cfg.Data, wk.Cfg.Data); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := wk.MissingUsers(); err != nil {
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
func TestMissingUsersWhatTheRepositorySaysCantHide(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cases := map[string]func(wk *wiki.Wiki, maria string) []string{
		".mailmap": func(wk *wiki.Wiki, _ string) []string {
			return writeMailmap(t, filepath.Join(wk.Cfg.Data, ".mailmap"), nil)
		},
		"mailmap.file": func(wk *wiki.Wiki, _ string) []string {
			mm := filepath.Join(t.TempDir(), "mailmap")
			return writeMailmap(t, mm, []string{"config", "mailmap.file", mm})
		},
		"mailmap.blob": func(wk *wiki.Wiki, _ string) []string {
			r := wk.RunGitIn(history.GitTimeout, "Maria <maria@example.org> <maria@zone>\n", "hash-object", "-w", "--stdin")
			return []string{"config", "mailmap.blob", strings.TrimSpace(r.Stdout)}
		},
		"a replace ref": func(wk *wiki.Wiki, maria string) []string {
			r := wk.RunGit("commit-tree", "-m", "Copy", maria+"^{tree}")
			return []string{"replace", maria, strings.TrimSpace(r.Stdout)}
		},
		"i18n.logOutputEncoding": func(*wiki.Wiki, string) []string {
			return []string{"config", "i18n.logOutputEncoding", "UTF-16"}
		},
		"i18n.commitEncoding": func(*wiki.Wiki, string) []string {
			return []string{"config", "i18n.commitEncoding", "UTF-16"}
		},
	}
	for name, hide := range cases {
		wk := wikitest.New(t, nil)
		_ = os.Remove(wk.ConfigPath()) // testWiki's
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
		wikitest.WritePage(t, wk, "q.md")
		wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
		if args := hide(wk, strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)); args != nil {
			if r := wk.RunGit(args...); r.Code != 0 {
				t.Fatal(name, r.Stderr)
			}
		}
		if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "maria made changes") {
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
func TestMissingUsersWhatACommitsEncodingCantHide(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, enc := range []string{"UTF-16", "IBM037"} {
		wk := wikitest.New(t, nil)
		_ = os.Remove(wk.ConfigPath()) // testWiki's
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
		wk.RunGit("config", "i18n.commitEncoding", enc)
		wikitest.WritePage(t, wk, "q.md")
		wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
		if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "had users") {
			t.Errorf("%s, branches intact: %v", enc, err)
		}
		loseRefs(t, wk)
		if err := wk.MissingUsers(); err == nil || !strings.Contains(err.Error(), "had users") {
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
func TestMissingUsersInAFolderOfAnotherOwner(t *testing.T) {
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
		wk := wikitest.New(t, nil)
		_ = os.Remove(wk.ConfigPath()) // testWiki's
		wk.Cfg.GitEnabled = true
		if users {
			wk.GitSetup()
			wikitest.WritePage(t, wk, "q.md")
			wk.GitCommit("maria", "By maria", filepath.Join(wk.Cfg.Data, "q.md"))
		}
		t.Setenv("PATH", bin)
		if err := wk.GitSetup(); err != nil {
			t.Fatal(err)
		}
		if r := wk.RunGit("status"); !strings.Contains(r.Stderr, "dubious ownership") {
			t.Fatalf("git doesn't take the folder for another user's: %d %s", r.Code, r.Stderr)
		}
		err := wk.MissingUsers()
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
	wk := wikitest.New(t, map[string]string{"p": "# P\n"})
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	if !pagefiles.IsDir(filepath.Join(wk.Cfg.Data, ".git")) {
		t.Fatal("no repository")
	}
	path := filepath.Join(wk.Cfg.Data, ".git", "info", "attributes")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("*.psd binary"), 0o666); err != nil {
		t.Fatal(err)
	}
	history.NoDeltaForUploads(wk.Cfg.Data)
	history.NoDeltaForUploads(wk.Cfg.Data)
	b, _ := os.ReadFile(path)
	if want := "*.psd binary\n_assets/** -delta\nspaces/*/_assets/** -delta\n_tasks/files/*/_assets/** -delta\nspaces/*/_tasks/files/*/_assets/** -delta\nspaces/~/*/_assets/** -delta\nspaces/~/*/_tasks/files/*/_assets/** -delta\nspaces/~/*/*/_assets/** -delta\n"; string(b) != want {
		t.Errorf("attributes: %q, want %q", b, want)
	}
	if out := wk.RunGitEnv(history.GitTimeout, "", []string{"GIT_LITERAL_PATHSPECS=0"}, "check-attr", "delta", "--", "_assets/photo.png", "spaces/~/anna/_assets/a.pdf", "p.md").Stdout; !strings.Contains(out, "_assets/photo.png: delta: unset") ||
		!strings.Contains(out, "spaces/~/anna/_assets/a.pdf: delta: unset") || !strings.Contains(out, "p.md: delta: unspecified") {
		t.Errorf("git reads them as: %s", out)
	}
	if out := wk.RunGit("status", "--porcelain").Stdout; strings.Contains(out, "attributes") {
		t.Errorf("the attributes are in the work tree: %s", out)
	}
}

// gitWrites: helpers that change the test wiki's pages and commit each
// change, as Zonewiki's page writes do (rel: a file's path in the wiki).
type gitWrites struct{ t *testing.T }

func (g gitWrites) at(wk *wiki.Wiki, rel string) string {
	return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
}

func (g gitWrites) write(wk *wiki.Wiki, rel, text string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(wk, rel)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(g.at(wk, rel), []byte(text), 0o666); err != nil {
		g.t.Fatal(err)
	}
	if err := wk.GitCommit("", "Save "+rel, g.at(wk, rel)); err != nil {
		g.t.Fatal(err)
	}
}

func (g gitWrites) move(wk *wiki.Wiki, from, to string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(wk, to)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if err := os.Rename(g.at(wk, from), g.at(wk, to)); err != nil {
		g.t.Fatal(err)
	}
	if err := wk.GitCommit("", "Rename "+from, g.at(wk, from), g.at(wk, to)); err != nil {
		g.t.Fatal(err)
	}
}

func (g gitWrites) remove(wk *wiki.Wiki, rel string) {
	g.t.Helper()
	if err := os.Remove(g.at(wk, rel)); err != nil {
		g.t.Fatal(err)
	}
	if err := wk.GitCommit("", "Delete "+rel, g.at(wk, rel)); err != nil {
		g.t.Fatal(err)
	}
}

// GitLog follows renames itself (a log of one path, which the
// commit-graph's filters answer, instead of --follow, which reads the whole
// history) and has what git log --follow has: the same commits, the file's
// name at each and the lines each added and deleted. Across a rename, one
// with an edit, a move between folders, a page deleted and made again (its
// older commits are the name's, as --follow has them) and a rename onto a
// name a deleted page had (the deleted page's commits are not), with and
// without a limit.
func TestGitLogFollowsRenamesAsGitDoes(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	g := gitWrites{t}
	text := "# Page\n\none\ntwo\nthree\nfour\nfive\nsix\n"
	g.write(wk, "a.md", text)
	g.write(wk, "a.md", text+"seven\n")
	g.move(wk, "a.md", "b.md")
	g.write(wk, "b.md", text+"eight\n")
	// A rename with an edit, then a move to another folder.
	if err := os.WriteFile(g.at(wk, "b.md"), []byte(text+"eight\nnine\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	g.move(wk, "b.md", "notes/c.md")
	g.move(wk, "notes/c.md", "archive/c.md")
	g.write(wk, "archive/c.md", text+"ten\n")
	// Deleted and made again: one name's history.
	g.write(wk, "d.md", "# D\n\nfirst life\n")
	g.remove(wk, "d.md")
	g.write(wk, "d.md", "# D\n\nsecond life\n")
	g.write(wk, "d.md", "# D\n\nsecond life, edited\n")
	// A rename onto a name a deleted page had.
	g.write(wk, "e.md", "# E\n\nthe old e\n")
	g.remove(wk, "e.md")
	x := "# X\n\nx's own text, long enough to be found again\nline\nline\n"
	g.write(wk, "x.md", x)
	g.write(wk, "x.md", x+"more\n")
	g.move(wk, "x.md", "e.md")
	g.write(wk, "solo.md", "# Solo\n")

	// What git log --follow says: a commit, the file's name there and its
	// lines added and deleted.
	follow := func(rel string) []string {
		t.Helper()
		var out []string
		for _, record := range history.LogRecords(wk.RunGit("log", "--follow", "-z", "--numstat", "--format=\x1e%H", "--", rel).Stdout) {
			name, added, deleted := "", 0, 0
			for i := 0; i < len(record.Fields); i++ {
				cols := strings.SplitN(record.Fields[i], "\t", 3)
				if len(cols) != 3 {
					continue
				}
				added, _ = strconv.Atoi(cols[0])
				deleted, _ = strconv.Atoi(cols[1])
				if name = cols[2]; name == "" && i+2 < len(record.Fields) {
					name, i = record.Fields[i+2], i+2 // a rename: the old name, the new
				}
			}
			out = append(out, fmt.Sprintf("%s %s +%d -%d", record.Head[:8], name, added, deleted))
		}
		return out
	}
	ours := func(rel string, max int) []string {
		var out []string
		for _, e := range wikitest.Must(wk.GitLog(g.at(wk, rel), max)) {
			out = append(out, fmt.Sprintf("%s %s +%d -%d", e.Sha[:8], e.Path, e.Added, e.Deleted))
		}
		return out
	}
	for rel, n := range map[string]int{"archive/c.md": 7, "d.md": 4, "e.md": 3, "solo.md": 1} {
		want := follow(rel)
		if len(want) != n {
			t.Fatalf("%s: git log --follow has %d commits, the test meant %d: %q", rel, len(want), n, want)
		}
		if got := ours(rel, 0); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", rel, got, want)
		}
		for _, max := range []int{1, 3, 5} {
			if got := ours(rel, max); !reflect.DeepEqual(got, want[:min(max, len(want))]) {
				t.Errorf("%s, at most %d: %q, want %q", rel, max, got, want[:min(max, len(want))])
			}
		}
	}
}

// The deleted pages are read from the whole history once, and after that
// from what was committed since: a page deleted later is there too (once,
// with its latest deletion), one made again is gone, and a history that was
// rewritten is read anew. Each comes with its deleting commit and its title
// as its last version has it.
func TestDeletedPagesReadWhatIsNew(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	g := gitWrites{t}
	write := func(slug, title string) { g.write(wk, slug+".md", "# "+title+"\n") }
	remove := func(slug string) { g.remove(wk, slug+".md") }
	list := func() []string {
		var out []string
		for _, p := range wk.ListDeletedPages() {
			if _, subject, ok := wk.CommitOf(p.Sha); !ok || subject != "Delete "+p.Slug+".md" {
				t.Errorf("%s: %q is not its deletion (%q)", p.Slug, p.Sha, subject)
			}
			out = append(out, p.Slug+": "+p.Title)
		}
		return out
	}
	write("one", "One")
	write("two", "Two")
	remove("one")
	before := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	if got := list(); !reflect.DeepEqual(got, []string{"one: One"}) {
		t.Fatalf("first: %q", got)
	}
	remove("two")
	write("three", "Three")
	write("three", "Three, changed")
	remove("three")
	if got := list(); !reflect.DeepEqual(got, []string{"three: Three, changed", "two: Two", "one: One"}) {
		t.Errorf("after more deletions: %q", got)
	}
	write("one", "One again")
	remove("one")
	if got := list(); !reflect.DeepEqual(got, []string{"one: One again", "three: Three, changed", "two: Two"}) {
		t.Errorf("deleted again: %q", got)
	}
	write("two", "Two again")
	if got := list(); !reflect.DeepEqual(got, []string{"one: One again", "three: Three, changed"}) {
		t.Errorf("made again: %q", got)
	}
	// The history rewritten: back to before, and another deletion on it.
	if r := wk.RunGit("reset", "-q", "--hard", before); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	write("four", "Four")
	remove("four")
	if got := list(); !reflect.DeepEqual(got, []string{"four: Four", "one: One"}) {
		t.Errorf("rewritten: %q", got)
	}
}

// A page renamed into another place is deleted in the one it left, a
// rename inside one place is none, and hides no older deletion of the
// name, a page of its own: read with the rest from what is new, judged by
// who the users are as the list is asked (without users every page is in
// one place).
func TestAPageMovedToAnotherPlaceIsDeletedThere(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	g := gitWrites{t}
	list := func() []string {
		var out []string
		for _, p := range wk.ListDeletedPages() {
			out = append(out, p.Slug+": "+p.Title)
		}
		return out
	}
	for _, slug := range []string{"plans", "notes/a", "gone"} {
		g.write(wk, slug+".md", "# "+slug+"\n")
	}
	g.remove(wk, "gone.md")
	if got := list(); !reflect.DeepEqual(got, []string{"gone: gone"}) {
		t.Fatalf("first: %q", got)
	}
	g.move(wk, "plans.md", "spaces/~/alice/plans.md")
	g.move(wk, "notes/a.md", "papers/a.md")
	g.write(wk, "gone.md", "# gone again\n")
	g.move(wk, "gone.md", "kept.md")
	if got := list(); !reflect.DeepEqual(got, []string{"gone: gone"}) {
		t.Errorf("without users, nothing left its place: %q", got)
	}
	wikitest.WithUsers(t, wk, "alice")
	if got := list(); !reflect.DeepEqual(got, []string{"plans: plans", "gone: gone"}) {
		t.Errorf("with users: %q", got)
	}
	g.move(wk, "spaces/~/alice/plans.md", "plans.md")
	if got := list(); !reflect.DeepEqual(got, []string{"spaces/~/alice/plans: plans", "gone: gone"}) {
		t.Errorf("moved back: %q", got)
	}
	// Renamed again inside its place, read from what is new: the older
	// deletion stays behind it.
	g.write(wk, "gone.md", "# gone a third time\n")
	g.move(wk, "gone.md", "kept-too.md")
	if got := list(); !reflect.DeepEqual(got, []string{"spaces/~/alice/plans: plans", "gone: gone"}) {
		t.Errorf("renamed again: %q", got)
	}
}

// Zonewiki writes the commit-graph, with the paths each commit changed, when it
// packs, and at the start for a wiki that has none (git's own maintenance,
// which would write it, is off): a log of one path asks its filters.
func TestTheCommitGraphIsWritten(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	if !packed(wk, 10*time.Second) {
		t.Fatal("a pack runs before the test")
	}
	gitWrites{t}.write(wk, "p.md", "# P\n")
	repo := wk.WikiRepo()
	if repo.HasGraph() {
		t.Fatal("a graph before the start")
	}
	wk.PackAtStart()
	if !packed(wk, 30*time.Second) || !repo.HasGraph() {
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
		wk := wikitest.New(t, nil)
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		wk.Cfg.Data, wk.Cfg.GitEnabled = real, true
		return wk.GitSetup()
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
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	for name, want := range map[string]string{"Zonewiki": "", "Zone": "", "alice": "alice"} {
		if got := wk.CommitAuthor(name); got != want {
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
		wk := wikitest.New(t, nil)
		wk.Cfg.GitEnabled = true
		wk.GitSetup()
		lock := filepath.Join(wk.Cfg.Data, ".git", "index.lock")
		if err := os.WriteFile(lock, nil, 0o666); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-tc.age)
		if err := os.Chtimes(lock, at, at); err != nil {
			t.Fatal(err)
		}
		wk.GitSetup() // the next start
		wikitest.WritePage(t, wk, "p.md")
		err := wk.GitCommit("", "Add p.md", filepath.Join(wk.Cfg.Data, "p.md"))
		if _, statErr := os.Stat(lock); (statErr == nil) != tc.left || (err == nil) == tc.left {
			t.Errorf("lock %v old: left %v, commit %v", tc.age, statErr == nil, err)
		}
	}
}
