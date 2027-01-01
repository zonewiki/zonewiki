package pages

import (
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// GitLog follows renames itself (a log of one path, which the
// commit-graph's filters answer, instead of --follow, which reads the whole
// history) and has what git log --follow has: the same commits, the file's
// name at each and the lines each added and deleted. Across a rename, one
// with an edit, a move between folders, a page deleted and made again (its
// older commits are the name's, as --follow has them) and a rename onto a
// name a deleted page had (the deleted page's commits are not), with and
// without a limit.
func TestGitLogFollowsRenamesAsGitDoes(t *testing.T) {
	storeOnDiskOnly(t, "compares with git log --follow")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testPages(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	storetest.GitOn(t, cn.Store)
	g := pastContentGitWrites{t}
	text := "# Page\n\none\ntwo\nthree\nfour\nfive\nsix\n"
	g.write(cn, "main/a.md", text)
	g.write(cn, "main/a.md", text+"seven\n")
	g.move(cn, "main/a.md", "main/b.md")
	g.write(cn, "main/b.md", text+"eight\n")
	// A rename with an edit, then a move to another folder.
	if err := os.WriteFile(g.at(cn, "main/b.md"), []byte(text+"eight\nnine\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	g.move(cn, "main/b.md", "main/notes/c.md")
	g.move(cn, "main/notes/c.md", "main/archive/c.md")
	g.write(cn, "main/archive/c.md", text+"ten\n")
	// Deleted and made again: one name's history.
	g.write(cn, "main/d.md", "# D\n\nfirst life\n")
	g.remove(cn, "main/d.md")
	g.write(cn, "main/d.md", "# D\n\nsecond life\n")
	g.write(cn, "main/d.md", "# D\n\nsecond life, edited\n")
	// A rename onto a name a deleted page had.
	g.write(cn, "main/e.md", "# E\n\nthe old e\n")
	g.remove(cn, "main/e.md")
	x := "# X\n\nx's own text, long enough to be found again\nline\nline\n"
	g.write(cn, "main/x.md", x)
	g.write(cn, "main/x.md", x+"more\n")
	g.move(cn, "main/x.md", "main/e.md")
	g.write(cn, "main/solo.md", "# Solo\n")

	// What git log --follow says: a commit, the file's name there and its
	// lines added and deleted.
	follow := func(rel string) []string {
		t.Helper()
		var out []string
		for _, record := range history.LogRecords(storetest.GitIn(t, cn.Store, place.MainSpaceName, "log", "--follow", "-z", "--numstat", "--format=\x1e%H", "--", strings.TrimPrefix(rel, "main/")).Stdout) {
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
			out = append(out, fmt.Sprintf("%s main/%s +%d -%d", record.Head[:8], name, added, deleted)) // the wiki's rel of main's name
		}
		return out
	}
	ours := func(rel string, max int) []string {
		var out []string
		for _, e := range must(cn.GitLog(g.at(cn, rel), max)) {
			out = append(out, fmt.Sprintf("%s %s +%d -%d", e.Sha.ID[:8], e.Path, e.Added, e.Deleted))
		}
		return out
	}
	for rel, n := range map[string]int{"main/archive/c.md": 7, "main/d.md": 4, "main/e.md": 3, "main/solo.md": 1} {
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
	storeOnDiskOnly(t, "a history rewritten by git reset")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testPages(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	storetest.GitOn(t, cn.Store)
	g := pastContentGitWrites{t}
	write := func(slug, title string) { g.write(cn, "main/"+slug+".md", "# "+title+"\n") }
	remove := func(slug string) { g.remove(cn, "main/"+slug+".md") }
	list := func() []string {
		var out []string
		for _, p := range must(cn.ListDeletedPages(must(cn.EveryPart()), must((&shared.Req{}).ListedStats(cn.Shared)))) {
			if _, subject, ok := cn.CommitOf(storage.VersionAt{Store: place.MainSpaceName, ID: storage.Version(p.Sha)}); !ok || subject != "Delete "+p.Slug+".md" {
				t.Errorf("%s: %q is not its deletion (%q)", p.Slug, p.Sha, subject)
			}
			out = append(out, p.Slug+": "+p.Title)
		}
		return out
	}
	write("one", "One")
	write("two", "Two")
	remove("one")
	before := storetest.HeadSHA(t, cn.Store, place.MainSpaceName)
	if got := list(); !reflect.DeepEqual(got, []string{"main/one: One"}) {
		t.Fatalf("first: %q", got)
	}
	remove("two")
	write("three", "Three")
	write("three", "Three, changed")
	remove("three")
	if got := list(); !reflect.DeepEqual(got, []string{"main/three: Three, changed", "main/two: Two", "main/one: One"}) {
		t.Errorf("after more deletions: %q", got)
	}
	write("one", "One again")
	remove("one")
	if got := list(); !reflect.DeepEqual(got, []string{"main/one: One again", "main/three: Three, changed", "main/two: Two"}) {
		t.Errorf("deleted again: %q", got)
	}
	write("two", "Two again")
	if got := list(); !reflect.DeepEqual(got, []string{"main/one: One again", "main/three: Three, changed"}) {
		t.Errorf("made again: %q", got)
	}
	// The history rewritten: back to before, and another deletion on it.
	if r := storetest.GitIn(t, cn.Store, place.MainSpaceName, "reset", "-q", "--hard", before); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	write("four", "Four")
	remove("four")
	if got := list(); !reflect.DeepEqual(got, []string{"main/four: Four", "main/one: One"}) {
		t.Errorf("rewritten: %q", got)
	}
}

// A page renamed into another place is deleted in the one it left (its
// store's repository, a commit in each), a rename inside one place is
// none, and hides no older deletion of the name, a page of its own: read
// with the rest from what is new.
func TestAPageMovedToAnotherPlaceIsDeletedThere(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testPages(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	storetest.GitOn(t, cn.Store)
	g := pastContentGitWrites{t}
	list := func() []string {
		var out []string
		for _, p := range must(cn.ListDeletedPages(must(cn.EveryPart()), must((&shared.Req{}).ListedStats(cn.Shared)))) {
			out = append(out, p.Slug+": "+p.Title)
		}
		return out
	}
	sortedList := func() []string { return slices.Sorted(slices.Values(list())) }
	for _, slug := range []string{"plans", "notes/a", "gone"} {
		g.write(cn, "main/"+slug+".md", "# "+slug+"\n")
	}
	g.remove(cn, "main/gone.md")
	if got := list(); !reflect.DeepEqual(got, []string{"main/gone: gone"}) {
		t.Fatalf("first: %q", got)
	}
	accesstest.Land(t, cn.Access, "alice", "Her first page", map[string]string{layouttest.Own("alice", "first.md"): "# First\n"})
	g.move(cn, "main/plans.md", layouttest.Own("alice", "plans.md"))
	g.move(cn, "main/notes/a.md", "main/papers/a.md")
	g.write(cn, "main/gone.md", "# gone again\n")
	g.move(cn, "main/gone.md", "main/kept.md")
	if got := list(); !reflect.DeepEqual(got, []string{"main/plans: plans", "main/gone: gone"}) {
		t.Errorf("plans left the main space: %q", got)
	}
	g.move(cn, layouttest.Own("alice", "plans.md"), "main/plans.md")
	// Two stores' deletions, each newest first by its time: here in one
	// second, so in either order.
	if got := sortedList(); !reflect.DeepEqual(got, []string{"main/gone: gone", layouttest.Own("alice", "plans") + ": plans"}) {
		t.Errorf("moved back: %q", got)
	}
	// Renamed again inside its place, read from what is new: the older
	// deletion stays behind it.
	g.write(cn, "main/gone.md", "# gone a third time\n")
	g.move(cn, "main/gone.md", "main/kept-too.md")
	if got := sortedList(); !reflect.DeepEqual(got, []string{"main/gone: gone", layouttest.Own("alice", "plans") + ": plans"}) {
		t.Errorf("renamed again: %q", got)
	}
	// The wiki's guide is a place of its own, the page main/AGENTS.md, in the
	// file main/AGENTS.md.md, one of the main space's.
	for _, name := range []string{"main/AGENTS", "main/CLAUDE.md"} {
		g.write(cn, name+".md", "# was "+name+"\n")
		g.move(cn, name+".md", name+"-old.md")
	}
	if got := sortedList(); !reflect.DeepEqual(got, []string{"main/AGENTS: was main/AGENTS", "main/gone: gone", layouttest.Own("alice", "plans") + ": plans"}) {
		t.Errorf("the guide and a page named as its file renamed: %q", got)
	}
}
