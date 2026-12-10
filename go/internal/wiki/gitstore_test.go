package wiki_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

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
	if got := list(); !reflect.DeepEqual(got, []string{"plans: plans", "gone: gone"}) {
		t.Errorf("not named yet, plans didn't leave the main space: %q", got)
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
