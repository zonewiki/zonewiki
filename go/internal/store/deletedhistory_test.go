package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// deletedHistoryRepo: a store with git on and a repository of its own, no
// commit yet, and the helpers that commit a change to it.
func deletedHistoryRepo(t *testing.T) (*Store, storeGitWrites) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	st.GitSetup()
	return st, storeGitWrites{t}
}

// Head: the commit HEAD is at; on a branch with none while another branch
// has commits, git couldn't say (ok false).
func TestHeadOfARepository(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	before := commitsHead(t, st)
	g.write(st, "a.md", "# A\n")
	if after := commitsHead(t, st); after == before || len(after) != 40 || len(before) != 40 {
		t.Errorf("head %q, then %q", before, after)
	}
	if r := st.RunGit("symbolic-ref", "HEAD", "refs/heads/unborn"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if h, ok := st.Head(); h != "" || ok {
		t.Errorf("on a branch with no commit beside one with commits: %q %v", h, ok)
	}
}

// RemovalsSince reads every deletion and rename away, newest first, the
// whole history the first time and what is new after; a known commit the
// history no longer has reads the whole again.
func TestRemovalsSinceWholeThenNew(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	g.write(st, "b.md", "# B\nsome text that stays the same\n")
	wrote := commitsHead(t, st)
	g.remove(st, "a.md")
	deleted := commitsHead(t, st)
	g.move(st, "b.md", "c.md")
	renamed := commitsHead(t, st)
	all, rs, ok := st.RemovalsSince("", renamed)
	want := []Removal{{Sha: renamed, Parent: deleted, Path: "b.md", To: "c.md"}, {Sha: deleted, Parent: wrote, Path: "a.md"}}
	if !ok || !all || len(rs) != 2 || !sameRemovals(rs, want) {
		t.Fatalf("whole: %v %+v %v", all, rs, ok)
	}
	g.remove(st, "c.md")
	last := commitsHead(t, st)
	all, rs, ok = st.RemovalsSince(renamed, last)
	if !ok || all || !sameRemovals(rs, []Removal{{Sha: last, Parent: renamed, Path: "c.md"}}) {
		t.Errorf("since: %v %+v %v", all, rs, ok)
	}
	// A commit off the history (as after a rewrite): the whole again.
	off := strings.TrimSpace(st.RunGitIn(0, "off\n", "commit-tree", wrote+"^{tree}").Stdout)
	if all, rs, ok = st.RemovalsSince(off, last); !ok || !all || len(rs) != 3 {
		t.Errorf("after a rewrite (%s): %v %+v %v", off, all, rs, ok)
	}
}

// sameRemovals: the removals have these shas, parents, paths and Tos, in
// this order, each with a day.
func sameRemovals(got, want []Removal) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		d := got[i].Date
		if got[i].Date = want[i].Date; got[i] != want[i] || len(d) != len("2006-01-02") {
			return false
		}
		got[i].Date = d
	}
	return true
}

// RemovalsSince runs no git for what isn't a commit id, and says it
// couldn't for a commit git hasn't.
func TestRemovalsSinceRefusesWhatIsNoCommit(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "a.md", "# A\n")
	head := commitsHead(t, st)
	for _, c := range [][2]string{{"", "--all"}, {"", "HEAD"}, {"-q", head}, {"HEAD~1", head}, {"", strings.Repeat("0", 40)}} {
		if all, rs, ok := st.RemovalsSince(c[0], c[1]); ok || all || rs != nil {
			t.Errorf("%q, %q: %v %+v %v", c[0], c[1], all, rs, ok)
		}
	}
}

// RemovedTexts gives each removal's text at its parent, "" for a name
// that can't go on a line; a file at a parent that isn't one of HEAD's
// removals is no answer (ok false), never "".
func TestRemovedTextsOfTheirParents(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "d/a.md", "# A\n")
	g.remove(st, "d/a.md")
	g.write(st, "d/a.md", "# A, later\n")
	g.remove(st, "d/a.md")
	_, rs, ok := st.RemovalsSince("", commitsHead(t, st))
	if !ok || len(rs) != 2 {
		t.Fatalf("removals: %+v %v", rs, ok)
	}
	texts, ok := st.RemovedTexts([]Removal{rs[0], rs[1], {Parent: rs[0].Parent, Path: "d/a\n.md"}, rs[0]})
	if want := []string{"# A, later\n", "# A\n", "", "# A, later\n"}; !ok || strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Errorf("%q %v", texts, ok)
	}
	if texts, ok := st.RemovedTexts(nil); !ok || len(texts) != 0 {
		t.Errorf("none asked: %q %v", texts, ok)
	}
	if texts, ok := st.RemovedTexts([]Removal{rs[1], {Parent: rs[0].Parent, Path: "d/none.md"}}); ok || texts[0] != "# A\n" {
		t.Errorf("no such removal: %q %v", texts, ok)
	}
}

// RemovedTexts reads the texts of many removals in one go: asking for
// three costs the gits asking for one does (Deleted's one batch), not a
// git each.
func TestRemovedTextsInOneBatch(t *testing.T) {
	st, g := deletedHistoryRepo(t)
	for _, rel := range []string{"a.md", "b.md", "c.md"} {
		g.write(st, rel, "# "+rel+"\n")
		g.remove(st, rel)
	}
	_, rs, ok := st.RemovalsSince("", commitsHead(t, st))
	if !ok || len(rs) != 3 {
		t.Fatalf("removals: %+v %v", rs, ok)
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin, runs := t.TempDir(), filepath.Join(t.TempDir(), "runs")
	script := "#!/bin/sh\necho >> " + runs + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	gits := func(rs []Removal) int {
		t.Helper()
		os.Remove(runs)
		texts, ok := st.RemovedTexts(rs)
		for i, text := range texts {
			if !ok || text != "# "+rs[i].Path+"\n" {
				t.Fatalf("%q %v", texts, ok)
			}
		}
		b, _ := os.ReadFile(runs)
		return strings.Count(string(b), "\n")
	}
	if one, three := gits(rs[:1]), gits(rs); one != three {
		t.Errorf("one removal's text: %d gits, three's: %d", one, three)
	}
}

// LastRemoval asks took of each commit that took the file away, newest
// first, a rename with where it went, and answers the first it takes.
func TestLastRemovalAsksNewestFirst(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "p.md", "# P\nsome text that stays the same\n")
	wrote := commitsHead(t, st)
	g.remove(st, "p.md")
	deleted := commitsHead(t, st)
	g.write(st, "p.md", "# P\nsome text that stays the same\n")
	again := commitsHead(t, st)
	g.move(st, "p.md", "q.md")
	renamed := commitsHead(t, st)
	var asked []Removal
	rm, ok := st.LastRemoval("p.md", func(rm Removal) bool { asked = append(asked, rm); return rm.To == "" })
	if !ok || !sameRemovals([]Removal{rm}, []Removal{{Sha: deleted, Parent: wrote, Path: "p.md"}}) ||
		!sameRemovals(asked, []Removal{{Sha: renamed, Parent: again, Path: "p.md", To: "q.md"}, {Sha: deleted, Parent: wrote, Path: "p.md"}}) {
		t.Errorf("%+v %v, asked %+v", rm, ok, asked)
	}
	if rm, ok := st.LastRemoval("p.md", func(Removal) bool { return false }); ok {
		t.Errorf("none taken: %+v", rm)
	}
	if rm, ok := st.LastRemoval("never.md", func(Removal) bool { return true }); ok {
		t.Errorf("never there: %+v", rm)
	}
}

// Removed: the commit took the file away, where to, and its last version
// before; not for a commit that didn't, nor for what isn't a commit id.
func TestRemovedSaysWhereToAndTheLastVersion(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "p.md", "# P\nsome text that stays the same\n")
	wrote := commitsHead(t, st)
	g.write(st, "other.md", "# O\n")
	g.move(st, "p.md", "q.md")
	renamed := commitsHead(t, st)
	g.remove(st, "q.md")
	deleted := commitsHead(t, st)
	if to, version, ok := st.Removed(renamed, "p.md"); !ok || to != "q.md" || version != wrote {
		t.Errorf("renamed: %q %q %v", to, version, ok)
	}
	if to, version, ok := st.Removed(deleted, "q.md"); !ok || to != "" || version != renamed {
		t.Errorf("deleted: %q %q %v", to, version, ok)
	}
	for _, c := range [][2]string{{wrote, "p.md"}, {deleted, "p.md"}, {"-p", "q.md"}, {"HEAD", "q.md"}, {deleted + "^", "q.md"}} {
		if to, version, ok := st.Removed(c[0], c[1]); ok {
			t.Errorf("%q, %q: %q %q", c[0], c[1], to, version)
		}
	}
}

// deletedHistoryLoseTree removes the tree of the folder dir as the commit
// sha has it from the repository (a loose object: the test waits for a
// pack that runs), as a disk's fault or a lost object would: git then
// fails on what reads that folder at sha, and answers the rest.
func deletedHistoryLoseTree(t *testing.T, st *Store, sha, dir string) {
	t.Helper()
	if !packed(st, 10*time.Second) {
		t.Fatal("a pack still runs")
	}
	tree := strings.TrimSpace(st.RunGit("rev-parse", sha+":"+dir).Stdout)
	if len(tree) != 40 {
		t.Fatalf("no tree %s:%s", sha, dir)
	}
	if err := os.Remove(filepath.Join(st.Cfg.Data, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
}

// Removed refuses where git can't say whether the commit still has the
// file, rather than reading that as the file gone: here the one git that
// asks it fails (a timeout, say), while every other git answers.
func TestRemovedRefusesWhatGitCantRead(t *testing.T) {
	st, g := deletedHistoryRepo(t)
	g.write(st, "d/x.md", "# X\n")
	g.write(st, "d/y.md", "# Y\n")
	changed := commitsHead(t, st)
	deletedHistoryFailingGit(t, "ls-tree", changed+"^{commit}:d/x.md")
	if to, version, ok := st.Removed(changed, "d/x.md"); ok {
		t.Errorf("a commit that kept d/x.md took it away: %q %q", to, version)
	}
}

// deletedHistoryFailingGit: from here to the test's end git exits 128,
// saying nothing on its standard output, when one of its arguments is one
// of fail, and is itself otherwise. It changes PATH: no t.Parallel().
func deletedHistoryFailingGit(t *testing.T, fail ...string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in"
	for _, f := range fail {
		script += " '" + f + "')"
		script += " echo 'fatal: failing on purpose' >&2; exit 128;;"
	}
	script += " esac; done\nexec " + real + " \"$@\"\n"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Where git can't say where a commit took the file (here its diff can't
// read a folder's tree the commit changed too), LastRemoval and Removed
// refuse rather than read the rename as a deletion; LastRemoval doesn't
// answer with an older deletion instead either.
func TestRemovalsRefuseWhereTheRenameCantBeRead(t *testing.T) {
	t.Parallel()
	st, g := deletedHistoryRepo(t)
	g.write(st, "p.md", "# P\nsome text that stays the same\n")
	g.remove(st, "p.md")
	g.write(st, "p.md", "# P\nsome text that stays the same\n")
	g.write(st, "d/x.md", "# X\n")
	writePage(t, st, "d/y.md")
	if err := os.Rename(g.at(st, "p.md"), g.at(st, "q.md")); err != nil {
		t.Fatal(err)
	}
	if err := st.GitCommit("", "Rename p, add d/y", g.at(st, "p.md"), g.at(st, "q.md"), g.at(st, "d/y.md")); err != nil {
		t.Fatal(err)
	}
	renamed := commitsHead(t, st)
	deletedHistoryLoseTree(t, st, renamed, "d")
	if to, version, ok := st.Removed(renamed, "p.md"); ok {
		t.Errorf("Removed: %q %q", to, version)
	}
	if rm, ok := st.LastRemoval("p.md", func(rm Removal) bool { return rm.To == "" }); ok {
		t.Errorf("LastRemoval: %+v", rm)
	}
}
