package content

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
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A name git would quote without -z (a letter outside ASCII, a space, a
// comma, a quote) comes out of the history as the file's own: in the
// wiki's log (Changes, which judged a quoted name a shared file's), across
// a rename in a page's log, in the latest commits and among the deleted
// pages (which left such a page out).
func TestGitLogsNameFilesAsTheyAre(t *testing.T) {
	storeOnDiskOnly(t, "names git quotes")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	odd := []string{"notes/Kündigung an Chef.md", "notes/Brief, Kopie (1).md", "_assets/Arztbrief März.pdf"}
	for _, name := range odd {
		writeTestPage(t, cn, name)
		storeCommit(t, cn, "", "Add "+name, filepath.Join(cn.Cfg.Data, name))
	}
	var files []string
	for _, e := range must(cn.changesLog("", nil, 10, nil, nil)) {
		files = append(files, e.Files...)
	}
	for _, name := range odd {
		if !slices.Contains(files, name) {
			t.Errorf("changesLog: %q not in %q", name, files)
		}
		if cn.recentCommits().Files[name] == nil {
			t.Errorf("recentCommits: no %q", name)
		}
	}
	old, renamed := filepath.Join(cn.Cfg.Data, odd[0]), filepath.Join(cn.Cfg.Data, "notes/Größe.md")
	if err := os.Rename(old, renamed); err != nil {
		t.Fatal(err)
	}
	storeCommit(t, cn, "", "Rename", old, renamed)
	entries := must(cn.GitLog(renamed, 0))
	if len(entries) != 2 || entries[0].Path != "notes/Größe.md" || entries[1].Path != odd[0] {
		t.Errorf("GitLog: %+v", entries)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, odd[1])); err != nil {
		t.Fatal(err)
	}
	storeCommit(t, cn, "", "Delete", filepath.Join(cn.Cfg.Data, odd[1]))
	if deleted := cn.ListDeletedPages(); len(deleted) != 1 || deleted[0].Slug != "notes/Brief, Kopie (1)" {
		t.Errorf("ListDeletedPages: %+v", deleted)
	}
}

// Before Zonewiki exits idle, a draft is committed in the name of who wrote it:
// only memory knows, and the next Zonewiki couldn't say.
func TestCommitDrafts(t *testing.T) {
	storeOnDiskOnly(t, "text left uncommitted on disk, read back with git log")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	t.Cleanup(func() { cn.ForgetDrafts("p.md", "q.md") })
	for _, rel := range []string{"p.md", "q.md"} {
		writeTestPage(t, cn, rel)
	}
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "p.md"), "alice")
	cn.CommitDrafts()
	if got := strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", "p.md").Stdout); got != "alice: Save p" {
		t.Errorf("alice's draft: %q", got)
	}
	if must(cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "p.md"))) || !must(cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "q.md"))) {
		t.Error("the draft isn't committed, or a file nobody's draft is")
	}
	if draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "p.md")) != "" {
		t.Error("the draft is still remembered")
	}
}

// A file that isn't a page, left uncommitted by a write whose commit git
// failed, is committed before the exit in its writer's name with the
// words a file's commit has ("Update uploads/x.png"), not a page's "Save".
func TestCommitDraftsOfAFile(t *testing.T) {
	storeOnDiskOnly(t, "git commit failing and its file left uncommitted")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	path := filepath.Join(cn.Cfg.Data, "uploads", "x.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	realPath := os.Getenv("PATH")
	failingGit(t, "commit")
	if err := storeCommit(t, cn, "alice", "Upload x.png", path); err == nil {
		t.Fatal("the commit didn't fail")
	}
	t.Setenv("PATH", realPath)
	cn.CommitDrafts()
	if got := strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", "uploads/x.png").Stdout); got != "alice: Update uploads/x.png" {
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
	storeOnDiskOnly(t, "compares with git log --follow")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	g := pastContentGitWrites{t}
	text := "# Page\n\none\ntwo\nthree\nfour\nfive\nsix\n"
	g.write(cn, "a.md", text)
	g.write(cn, "a.md", text+"seven\n")
	g.move(cn, "a.md", "b.md")
	g.write(cn, "b.md", text+"eight\n")
	// A rename with an edit, then a move to another folder.
	if err := os.WriteFile(g.at(cn, "b.md"), []byte(text+"eight\nnine\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	g.move(cn, "b.md", "notes/c.md")
	g.move(cn, "notes/c.md", "archive/c.md")
	g.write(cn, "archive/c.md", text+"ten\n")
	// Deleted and made again: one name's history.
	g.write(cn, "d.md", "# D\n\nfirst life\n")
	g.remove(cn, "d.md")
	g.write(cn, "d.md", "# D\n\nsecond life\n")
	g.write(cn, "d.md", "# D\n\nsecond life, edited\n")
	// A rename onto a name a deleted page had.
	g.write(cn, "e.md", "# E\n\nthe old e\n")
	g.remove(cn, "e.md")
	x := "# X\n\nx's own text, long enough to be found again\nline\nline\n"
	g.write(cn, "x.md", x)
	g.write(cn, "x.md", x+"more\n")
	g.move(cn, "x.md", "e.md")
	g.write(cn, "solo.md", "# Solo\n")

	// What git log --follow says: a commit, the file's name there and its
	// lines added and deleted.
	follow := func(rel string) []string {
		t.Helper()
		var out []string
		for _, record := range history.LogRecords(cn.RunGit("log", "--follow", "-z", "--numstat", "--format=\x1e%H", "--", rel).Stdout) {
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
		for _, e := range must(cn.GitLog(g.at(cn, rel), max)) {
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
	storeOnDiskOnly(t, "a history rewritten by git reset")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	g := pastContentGitWrites{t}
	write := func(slug, title string) { g.write(cn, slug+".md", "# "+title+"\n") }
	remove := func(slug string) { g.remove(cn, slug+".md") }
	list := func() []string {
		var out []string
		for _, p := range cn.ListDeletedPages() {
			if _, subject, ok := cn.CommitOf(p.Sha); !ok || subject != "Delete "+p.Slug+".md" {
				t.Errorf("%s: %q is not its deletion (%q)", p.Slug, p.Sha, subject)
			}
			out = append(out, p.Slug+": "+p.Title)
		}
		return out
	}
	write("one", "One")
	write("two", "Two")
	remove("one")
	before := strings.TrimSpace(cn.RunGit("rev-parse", "HEAD").Stdout)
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
	if r := cn.RunGit("reset", "-q", "--hard", before); r.Code != 0 {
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
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	g := pastContentGitWrites{t}
	list := func() []string {
		var out []string
		for _, p := range cn.ListDeletedPages() {
			out = append(out, p.Slug+": "+p.Title)
		}
		return out
	}
	for _, slug := range []string{"plans", "notes/a", "gone"} {
		g.write(cn, slug+".md", "# "+slug+"\n")
	}
	g.remove(cn, "gone.md")
	if got := list(); !reflect.DeepEqual(got, []string{"gone: gone"}) {
		t.Fatalf("first: %q", got)
	}
	g.move(cn, "plans.md", "spaces/~/alice/plans.md")
	g.move(cn, "notes/a.md", "papers/a.md")
	g.write(cn, "gone.md", "# gone again\n")
	g.move(cn, "gone.md", "kept.md")
	if got := list(); !reflect.DeepEqual(got, []string{"plans: plans", "gone: gone"}) {
		t.Errorf("not named yet, plans didn't leave the main space: %q", got)
	}
	withUsers(t, cn, "alice")
	if got := list(); !reflect.DeepEqual(got, []string{"plans: plans", "gone: gone"}) {
		t.Errorf("with users: %q", got)
	}
	g.move(cn, "spaces/~/alice/plans.md", "plans.md")
	if got := list(); !reflect.DeepEqual(got, []string{"spaces/~/alice/plans: plans", "gone: gone"}) {
		t.Errorf("moved back: %q", got)
	}
	// Renamed again inside its place, read from what is new: the older
	// deletion stays behind it.
	g.write(cn, "gone.md", "# gone a third time\n")
	g.move(cn, "gone.md", "kept-too.md")
	if got := list(); !reflect.DeepEqual(got, []string{"spaces/~/alice/plans: plans", "gone: gone"}) {
		t.Errorf("renamed again: %q", got)
	}
}

// pastContentGitWrites: helpers that change the test wiki's pages and commit each
// change, as Zonewiki's page writes do (rel: a file's path in the wiki).
type pastContentGitWrites struct{ t *testing.T }

func (g pastContentGitWrites) at(cn *Content, rel string) string {
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
}

func (g pastContentGitWrites) write(cn *Content, rel, text string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(cn, rel)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(g.at(cn, rel), []byte(text), 0o666); err != nil {
		g.t.Fatal(err)
	}
	if err := storeCommit(g.t, cn, "", "Save "+rel, g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
}

func (g pastContentGitWrites) move(cn *Content, from, to string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(cn, to)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if store.OpenStore != nil { // a move, as git's rename detection finds one
		storeLandByHand(g.t, cn, "", "Rename "+from, []storage.Write{{Rel: to, From: from}})
		return
	}
	if err := os.Rename(g.at(cn, from), g.at(cn, to)); err != nil {
		g.t.Fatal(err)
	}
	if store.OpenStore != nil { // a move, as git's rename detection finds the one on disk
		x5Moves(g.t, cn, "", "Rename "+from, []string{from}, func(string) string { return to })
		return
	}
	if err := storeCommit(g.t, cn, "", "Rename "+from, g.at(cn, from), g.at(cn, to)); err != nil {
		g.t.Fatal(err)
	}
}

func (g pastContentGitWrites) remove(cn *Content, rel string) {
	g.t.Helper()
	if err := os.Remove(g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
	if err := storeCommit(g.t, cn, "", "Delete "+rel, g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
}

// A version handed in is asked of the store's form (VersionForm): a git
// commit's id and its short form are, a decimal id or a ref's name not;
// one in the form the store doesn't have names no commit (CommitOf),
// never the newest.
func TestAVersionHandedInIsAskedOfTheStoresForm(t *testing.T) {
	storeOnDiskOnly(t, "git commit ids and refs")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, map[string]string{"a": "# A\n"})
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	head := headSHA(t, cn)
	for _, v := range []string{head, head[:7]} {
		if sha, _, ok := cn.CommitOf(v); !cn.VersionForm(v) || !ok || sha != head {
			t.Errorf("%q: form %v, commit %q %v", v, cn.VersionForm(v), sha, ok)
		}
	}
	for _, v := range []string{"1", "HEAD", head[:6], "-" + head[:7], ""} {
		if cn.VersionForm(v) {
			t.Errorf("%q taken for a version", v)
		}
	}
	if sha, _, ok := cn.CommitOf("0000000"); ok || sha != "" {
		t.Errorf("an id the store doesn't have: %q %v", sha, ok)
	}
}
