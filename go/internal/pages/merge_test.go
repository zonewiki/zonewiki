package pages

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// pastContentMergePage: a content with git and the users alice and bob,
// its page p.md holding now, as bob left it (his draft); the path.
func pastContentMergePage(t *testing.T, now string) (*Pages, string) {
	t.Helper()
	cn := testPages(t, nil)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Skip("no git")
	}
	withUsers(t, cn, "alice", "bob")
	path := filepath.Join(cn.Cfg.Data, "p.md")
	if store.OpenerInUse() != nil { // bob's draft, landed as one: no version made
		cn.PageStore()
		if _, err := cn.Land(store.Landing{User: "bob", Message: "Update p", Draft: true, Writes: []storage.Write{{Rel: "p.md", Text: &now}}}); err != nil {
			t.Fatal(err)
		}
		return cn, path
	}
	if err := os.WriteFile(path, []byte(now), 0o666); err != nil {
		t.Fatal(err)
	}
	cn.NoteDraft(path, "bob")
	t.Cleanup(func() { cn.ForgetDrafts("p.md") })
	return cn, path
}

// An editor's save that meets bob's change of the same line is merged
// with both kept: neither side's line is lost, each between git's
// markers, bob's named, and ConflictBlocks shows both and nothing around
// them. A save that changed other lines merges clean, with both changes,
// and its own text is kept as the base of its next save.
func TestMergeSaveKeepsBothSidesOfAConflict(t *testing.T) {
	t.Parallel()
	base := "# P\n\none\ntwo\nthree\n"
	theirs := "# P\n\none, bob's\ntwo\nthree\n"
	cn, path := pastContentMergePage(t, theirs)
	alice := access.AsUser("alice")
	s := &EditorSave{Slug: "p", Path: path, Text: "# P\n\none, alice's\ntwo\nthree\n", FileHash: cn.KeepGivenBase(base), Current: &theirs}
	m, ok := cn.MergeSave(s, alice)
	if !ok || m.Clean || m.By != "bob" || m.SentHash != "" {
		t.Fatalf("a conflict: ok %v, clean %v, by %q, sent %q", ok, m.Clean, m.By, m.SentHash)
	}
	for _, line := range []string{"one, alice's", "one, bob's", "<<<<<<< ", ">>>>>>> bob", "two\nthree\n"} {
		if !strings.Contains(m.Content, line) {
			t.Errorf("the merged text lacks %q:\n%s", line, m.Content)
		}
	}
	blocks := ConflictBlocks(m.Content + m.Content)
	if strings.Count(blocks, "one, alice's") != 2 || strings.Count(blocks, "one, bob's") != 2 || strings.Count(blocks, "…\n") != 1 ||
		strings.Contains(blocks, "three") || strings.Contains(blocks, "# P") {
		t.Errorf("the conflict's blocks:\n%s", blocks)
	}
	if ConflictBlocks("# P\n\nno conflict\n") != "" {
		t.Error("blocks of a text without a conflict")
	}

	mine := "# P\n\none\ntwo\nthree, alice's\n"
	s.Text = mine
	m, ok = cn.MergeSave(s, alice)
	if !ok || !m.Clean || m.Content != "# P\n\none, bob's\ntwo\nthree, alice's\n" || m.SentHash != mdtext.ContentHash(mine) {
		t.Errorf("a clean merge: ok %v, clean %v, sent %q:\n%s", ok, m.Clean, m.SentHash, m.Content)
	}
	if kept, ok := cn.BaseText(m.SentHash); !ok || kept != mine {
		t.Errorf("the save's own text isn't kept as its next base: %q %v", kept, ok)
	}
}

// A section's save is spliced into the text it came from and merged as a
// whole page: bob's change elsewhere stays, and the section's range is
// found again in the merge by its heading.
func TestMergeSaveOfASectionFindsItAgain(t *testing.T) {
	t.Parallel()
	base := "# P\n\nintro\n\n## A\n\na\n\n## B\n\nb\n"
	theirs := "# P\n\nintro, bob's\n\n## A\n\na\n\n## B\n\nb\n"
	cn, path := pastContentMergePage(t, theirs)
	start := strings.Index(base, "## B")
	s := &EditorSave{Slug: "p", Path: path, Text: "## B\n\nb, alice's\n", FileHash: cn.KeepGivenBase(base),
		Section: true, Start: start, End: len(base), Current: &theirs}
	m, ok := cn.MergeSave(s, access.AsUser("alice"))
	if !ok || !m.Clean || m.Content != "# P\n\nintro, bob's\n\n## A\n\na\n\n## B\n\nb, alice's\n" {
		t.Fatalf("a section: ok %v, clean %v:\n%s", ok, m.Clean, m.Content)
	}
	if got := m.Content[m.Start:m.End]; !strings.HasPrefix(got, "## B\n\nb, alice's") {
		t.Errorf("the section's range: %q", got)
	}
	// A range off the text it came from is no merge.
	s.End = len(base) + 10
	if _, ok := cn.MergeSave(s, access.AsUser("alice")); ok {
		t.Error("a section out of its text merged")
	}
}

// No merge is made where it can't be: no file now, no hash, a base no
// longer kept (an old tab), a binary text (with git and without). The
// save is then not taken (ok false: the caller says it conflicts), never
// written over the page. Without git a merge is made all the same
// (textmerge's), and a conflict there isn't written either.
func TestMergeSaveRefusesWhatItCantMerge(t *testing.T) {
	t.Parallel()
	theirs := "# P\n\nbob's\n"
	cn, path := pastContentMergePage(t, theirs)
	hash := cn.KeepGivenBase("# P\n\n")
	for what, s := range map[string]*EditorSave{
		"no file":         {Path: path, Text: "# P\n\nmine\n", FileHash: hash},
		"no hash":         {Path: path, Text: "# P\n\nmine\n", Current: &theirs},
		"a base not kept": {Path: path, Text: "# P\n\nmine\n", FileHash: mdtext.ContentHash("# P\n\nlong ago\n"), Current: &theirs},
	} {
		if m, ok := cn.MergeSave(s, access.AsUser("alice")); ok || m.Content != "" {
			t.Errorf("%s: merged %q", what, m.Content)
		}
	}
	for _, git := range []bool{true, false} {
		cn.Cfg.Caps.History = git
		if m, ok := cn.MergeSave(&EditorSave{Path: path, Text: "# P\n\nmine\x00\n", FileHash: hash, Current: &theirs}, access.AsUser("alice")); ok {
			t.Errorf("git %v: merged a binary text: %q", git, m.Content)
		}
	}
	m, ok := cn.MergeSave(&EditorSave{Path: path, Text: "# P\n\nmine\n", FileHash: hash, Current: &theirs}, access.AsUser("alice"))
	if want := "# P\n\n<<<<<<< yours\nmine\n=======\nbob's\n>>>>>>> bob\n"; !ok || m.Clean || m.Content != want {
		t.Errorf("without git: %v %v %q, want the conflict %q", ok, m.Clean, m.Content, want)
	}
	if got := storeFile(t, cn, path); got != theirs {
		t.Errorf("the page after the refused merges: %q", got)
	}
}

// A page left in conflict keeps its user's text as their draft, with the
// text it started from: theirs alone (not another user's, not a
// visitor's, whom none is kept for), until they save the page.
func TestALeftDraftIsKeptForItsUserAlone(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	withUsers(t, cn, "alice", "bob")
	path := "notes/p"
	cn.LeaveDraft(ph, "alice", path, "# P\n\nalice's unsaved words\n", "# P\n")
	d, ok := cn.DraftLeft("alice", path)
	if !ok || d.Content != "# P\n\nalice's unsaved words\n" || d.Base != "# P\n" || time.Since(d.At) > time.Minute {
		t.Fatalf("alice's draft: %+v %v", d, ok)
	}
	if _, ok := cn.DraftLeft("bob", path); ok {
		t.Error("bob is offered alice's draft")
	}
	if _, err := os.Stat(filepath.Join(cn.LeftDraftsDir(), "alice", "notes", "p.json")); err != nil {
		t.Errorf("the draft's file: %v", err)
	}
	if err := cn.LeaveDraft(ph, store.Visitor, path, "a visitor's", ""); err != nil {
		t.Errorf("a visitor's draft, none kept as before, an error: %v", err)
	}
	if _, ok := cn.DraftLeft(store.Visitor, path); ok {
		t.Error("a visitor's draft is kept")
	}
	if _, err := os.Stat(filepath.Join(cn.LeftDraftsDir(), store.Visitor)); !os.IsNotExist(err) {
		t.Errorf("a visitor's draft folder: %v", err)
	}
	cn.LeaveDraft(ph, "", path, "no one's", "")
	if d, ok := cn.DraftLeft("", path); !ok || d.Content != "no one's" {
		t.Errorf("an asker of no name: %+v %v", d, ok)
	}
	cn.DropDraft(ph, "alice", path, "# P\n\nother words\n", mdtext.ContentHash("# P\n"))
	if _, ok := cn.DraftLeft("alice", path); ok {
		t.Error("the draft is still offered after the save")
	}
}

// A draft that can't be kept is said in the log, not lost in silence; one
// that can't be read is not offered but stays on disk, never removed as
// if there were none. One that doesn't
// parse (a write cut by a crash or a full disk) is not offered, but stays
// and is said in the log, a save of the page leaving it too: the text it
// still holds may be saved by hand, and CleanLeftDrafts takes it out by
// its file's age.
func TestALeftDraftThatCantBeKeptOrReadIsSaid(t *testing.T) {
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	path := "p"
	draft := filepath.Join(cn.LeftDraftsDir(), "alice", "p.json")
	if err := os.MkdirAll(filepath.Dir(draft), 0o700); err != nil {
		t.Fatal(err)
	}
	// Its file a folder: it can't be read, nor written.
	if err := os.Mkdir(draft, 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	said := stderrOf(t, func() { err = cn.LeaveDraft(ph, "alice", path, "# P\n\nunsaved\n", "") })
	if err == nil {
		t.Error("a draft not kept said kept")
	}
	if !strings.Contains(said, "could not keep the draft left in") {
		t.Errorf("a draft not kept, logged %q", said)
	}
	if _, ok := cn.DraftLeft("alice", path); ok {
		t.Error("a draft that can't be read is offered")
	}
	if st, err := os.Stat(draft); err != nil || !st.IsDir() {
		t.Errorf("what can't be read is gone: %v", err)
	}
	if err := os.Remove(draft); err != nil {
		t.Fatal(err)
	}
	cut := []byte(`{"content":"# P\n\nhalf of what alice wro`)
	if err := os.WriteFile(draft, cut, 0o600); err != nil {
		t.Fatal(err)
	}
	said = stderrOf(t, func() {
		if _, ok := cn.DraftLeft("alice", path); ok {
			t.Error("a draft that doesn't parse is offered")
		}
	})
	if b, err := os.ReadFile(draft); err != nil || string(b) != string(cut) {
		t.Errorf("a draft that doesn't parse is gone or changed: %q %v", b, err)
	}
	if !strings.Contains(said, draft) {
		t.Errorf("a draft that doesn't parse, logged %q", said)
	}
	// Saving the page leaves it too: it was never offered, so the save
	// didn't take its text in.
	cn.DropDraft(ph, "alice", path, "", "")
	if b, err := os.ReadFile(draft); err != nil || string(b) != string(cut) {
		t.Errorf("a draft that doesn't parse is gone at the save: %q %v", b, err)
	}
	os.Remove(draft)
	if _, ok := cn.DraftLeft("alice", path); ok {
		t.Error("no draft: offered")
	}
}

// A draft older than LeftDraftDays isn't offered, but DraftLeft, a read,
// leaves its file: it goes under the page lock, at the user's next save
// of the page (DropDraft) or their next draft left for it (LeaveDraft,
// which merges nothing of it in), or at start (CleanLeftDrafts).
func TestAnExpiredDraftGoesOnlyUnderTheLock(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	p, ok := cn.leftDraftPath("alice", "p")
	if !ok {
		t.Fatal("no draft path")
	}
	expired := func() {
		t.Helper()
		b := must(json.Marshal(leftDraft{Content: "old words", At: time.Now().AddDate(0, 0, -leftDraftDays-1)}))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	expired()
	if _, ok := cn.DraftLeft("alice", "p"); ok {
		t.Error("an expired draft is offered")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("an expired draft is gone at a read: %v", err)
	}
	cn.DropDraft(ph, "alice", "p", "the page's own words", "")
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("an expired draft is still there after the page's save: %v", err)
	}
	expired()
	if err := cn.LeaveDraft(ph, "alice", "p", "new words", ""); err != nil {
		t.Fatal(err)
	}
	if d, ok := cn.DraftLeft("alice", "p"); !ok || d.Content != "new words" {
		t.Errorf("the draft left over an expired one: %v %+v", ok, d)
	}
}

// LeaveDraft puts a new file in the draft's place, never writes over the
// one there: two tabs closed at once, or a write cut short, can't leave a
// file holding the start of one text and the tail of another. A reader
// that has the old file open (here: a second name of it) has it whole.
func TestLeaveDraftReplacesTheFileWhole(t *testing.T) {
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	path := "p"
	draft := filepath.Join(cn.LeftDraftsDir(), "alice", "p.json")
	long := "# P\n\n" + strings.Repeat("a long unsaved text ", 50)
	cn.LeaveDraft(ph, "alice", path, long, "")
	held := filepath.Join(filepath.Dir(draft), "held")
	if err := os.Link(draft, held); err != nil {
		t.Skip("no hard links here:", err)
	}
	cn.LeaveDraft(ph, "alice", path, "# P\n\nshort\n", long) // made from the first: no earlier text to keep
	if d, ok := cn.DraftLeft("alice", path); !ok || d.Content != "# P\n\nshort\n" {
		t.Errorf("the new draft: %+v %v", d, ok)
	}
	var old leftDraft
	if b, err := os.ReadFile(held); err != nil || json.Unmarshal(b, &old) != nil || old.Content != long {
		t.Errorf("the old file was written over: %q %v", b, err)
	}
	if st, err := os.Stat(draft); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the draft's mode: %v %v", st, err)
	}
}

// At start the drafts older than LeftDraftDays go, by their file's time;
// a newer one stays, its text as it was.
func TestCleanLeftDraftsTakesTheOldOnesOnly(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	old, fresh := "old", "deep/fresh"
	cn.LeaveDraft(ph, "alice", old, "old words", "")
	cn.LeaveDraft(ph, "bob", fresh, "fresh words", "")
	long := time.Now().AddDate(0, 0, -leftDraftDays-1)
	if err := os.Chtimes(filepath.Join(cn.LeftDraftsDir(), "alice", "old.json"), long, long); err != nil {
		t.Fatal(err)
	}
	cn.CleanLeftDrafts()
	if _, err := os.Stat(filepath.Join(cn.LeftDraftsDir(), "alice", "old.json")); !os.IsNotExist(err) {
		t.Errorf("the old draft: %v", err)
	}
	if d, ok := cn.DraftLeft("bob", fresh); !ok || d.Content != "fresh words" {
		t.Errorf("the fresh draft: %+v %v", d, ok)
	}
	// No drafts folder at all: nothing to do, nothing made.
	empty := testPages(t, nil)
	empty.CleanLeftDrafts()
	if _, err := os.Stat(empty.LeftDraftsDir()); !os.IsNotExist(err) {
		t.Errorf("the drafts folder: %v", err)
	}
}

func mergeWiki(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testPages(t, nil)
	cn.Cfg.Caps.History = true
	return cn
}

func TestMergeText(t *testing.T) {
	t.Parallel()
	cn := mergeWiki(t)
	base := "# Plans\n\n## One\n\nFirst.\n\n## Two\n\nSecond.\n"
	cases := []struct {
		name, base, theirs, mine, want string
		clean                          bool
	}{
		{"different sections", base,
			strings.Replace(base, "First.", "First, by Bob.", 1),
			strings.Replace(base, "Second.", "Second, by Alice.", 1),
			"# Plans\n\n## One\n\nFirst, by Bob.\n\n## Two\n\nSecond, by Alice.\n", true},
		{"the same change on both sides", base,
			strings.Replace(base, "First.", "Same.", 1), strings.Replace(base, "First.", "Same.", 1),
			strings.Replace(base, "First.", "Same.", 1), true},
		{"mine only", base, base, base + "\nMore.\n", base + "\nMore.\n", true},
		{"no final newline", "a\nb\nc", "A\nb\nc", "a\nb\nC", "A\nb\nC", true},
		{"empty base", "", "", "New.\n", "New.\n", true},
		{"the same line", base,
			strings.Replace(base, "First.", "Bob's.", 1), strings.Replace(base, "First.", "Alice's.", 1),
			"# Plans\n\n## One\n\n<<<<<<< yours\nAlice's.\n=======\nBob's.\n>>>>>>> bob\n\n## Two\n\nSecond.\n", false},
	}
	// With git (git merge-file) and without (textmerge's Merge3), the same.
	for _, git := range []bool{true, false} {
		cn.Cfg.Caps.History = git
		for _, c := range cases {
			got, clean, err := cn.MergeText(c.base, c.theirs, c.mine, "bob")
			if err != nil || got != c.want || clean != c.clean {
				t.Errorf("git %v, %s: %q %v %v", git, c.name, got, clean, err)
			}
		}
	}
	// Its temporary files go.
	if entries, _ := os.ReadDir(filepath.Join(cn.Cfg.Data, ".zone", "tmp")); len(entries) != 0 {
		t.Errorf("left %d files", len(entries))
	}
	// A binary text is an error without git too, never a merge.
	if _, _, err := cn.MergeText("a\n", "b\x00\n", "c\n", "bob"); err == nil {
		t.Error("binary without git: no error")
	}
}

// A git that doesn't start is an error, not a conflict with no text.
func TestMergeTextWithoutAGitThatRuns(t *testing.T) {
	storeOnDiskOnly(t, "the merge is git's where git keeps the wiki")
	cn := mergeWiki(t)
	t.Setenv("PATH", t.TempDir())
	if _, _, err := cn.MergeText("a\n", "b\n", "c\n", "bob"); err == nil {
		t.Error("no error")
	}
}

// A draft left while the user's earlier one for the page is kept never
// replaces it unseen (two of her tabs refused in turn): the two merged
// from the new one's base, both texts in it; a draft made from the
// earlier one replaces it. A name no page has keeps and drops nothing.
func TestALeftDraftKeepsTheEarlierOne(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	base := "# P\n\none\n\ntwo\n\nthree\n"
	first := "# P\n\none, first tab\n\ntwo\n\nthree\n"
	if err := cn.LeaveDraft(ph, "alice", "p", first, base); err != nil {
		t.Fatal(err)
	}
	second := "# P\n\none\n\ntwo\n\nthree, second tab\n"
	if err := cn.LeaveDraft(ph, "alice", "p", second, base); err != nil {
		t.Fatal(err)
	}
	d, ok := cn.DraftLeft("alice", "p")
	if !ok || !strings.Contains(d.Content, "first tab") || !strings.Contains(d.Content, "second tab") {
		t.Errorf("the draft after the second tab: %v %+v", ok, d)
	}
	third := d.Content + "\nfour\n"
	if err := cn.LeaveDraft(ph, "alice", "p", third, d.Content); err != nil {
		t.Fatal(err)
	}
	if d, ok := cn.DraftLeft("alice", "p"); !ok || d.Content != third {
		t.Errorf("a draft made from the earlier one: %v %+v", ok, d)
	}
	if err := cn.LeaveDraft(ph, "alice", "", "no page's", ""); err == nil {
		t.Error("a draft of no name said kept")
	}
	cn.DropDraft(ph, "alice", "", "no page's", "")
	if _, ok := cn.DraftLeft("alice", "p"); !ok {
		t.Error("DropDraft of no name dropped a draft")
	}
}

// OwnNewPage: a new page's save finding the page holding its own text,
// or the user's own pending text, isn't a conflict; another's, a
// visitor's (all one), or none there is.
func TestOwnNewPageIsTheUsersOwnSaveAlone(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	text, other := "# P\n\nmine\n", "# P\n\nmine and more\n"
	s := &EditorSave{Slug: "p", Path: filepath.Join(cn.Cfg.Data, "p.md"), Text: text}
	if cn.OwnNewPage(s, "alice") {
		t.Error("no page there: own")
	}
	s.Current = &text
	if !cn.OwnNewPage(s, store.Visitor) {
		t.Error("the page holds the save's text: not own")
	}
	s.Current = &other
	if cn.OwnNewPage(s, "alice") || cn.OwnNewPage(s, store.Visitor) || cn.OwnNewPage(s, "") {
		t.Error("nobody's pending text: own")
	}
}

// An earlier draft made from another base than the new one's is never
// merged from the new one's base: the lines changed between the two
// bases (bob's) would read as the earlier draft changing them back and go
// unmarked. Both kept whole, every clash marked.
func TestALeftDraftOfAnotherBaseRevertsNothing(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	base0, base1 := "a\n\nx\n\nb\n\ny\n\nc\n", "A by bob\n\nx\n\nb\n\ny\n\nc\n"
	if err := cn.LeaveDraft(ph, "alice", "p", "a\n\nx\n\nb, tab1\n\ny\n\nc\n", base0); err != nil {
		t.Fatal(err)
	}
	if err := cn.LeaveDraft(ph, "alice", "p", "A by bob\n\nx\n\nb\n\ny\n\nc, tab2\n", base1); err != nil {
		t.Fatal(err)
	}
	d, ok := cn.DraftLeft("alice", "p")
	if !ok || !strings.Contains(d.Content, "A by bob") || !strings.Contains(d.Content, "tab1") || !strings.Contains(d.Content, "tab2") || !strings.Contains(d.Content, "<<<<<<<") {
		t.Errorf("the draft of two bases: %v %q", ok, d.Content)
	}
}

// DropDraft of the draft an editor was offered (its base's hash) drops it
// while it has that base; a draft of another base, or with none offered,
// stays.
func TestDropDraftOfTheOfferedBaseAlone(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.LeaveDraft(ph, "alice", "p", "tab B's", "base B"); err != nil {
		t.Fatal(err)
	}
	for _, offered := range []string{"", mdtext.ContentHash("base A"), mdtext.ContentHash("")} {
		cn.DropDraft(ph, "alice", "p", "tab A's", offered)
		if d, ok := cn.DraftLeft("alice", "p"); !ok || d.Content != "tab B's" {
			t.Fatalf("offered %q: tab B's draft dropped: %v %+v", offered, ok, d)
		}
	}
	cn.DropDraft(ph, "alice", "p", "tab A's", mdtext.ContentHash("base B"))
	if _, ok := cn.DraftLeft("alice", "p"); ok {
		t.Error("the offered draft is still there")
	}
}

// A draft of no base (its editor's base unknown) is never named by an
// offered base: the empty base's hash would name any such draft. It goes
// only when the page holds it.
func TestDropDraftOfNoBaseByItsTextAlone(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.LeaveDraft(ph, "alice", "p", "tab B's", ""); err != nil {
		t.Fatal(err)
	}
	cn.DropDraft(ph, "alice", "p", "tab A's", mdtext.ContentHash(""))
	if d, ok := cn.DraftLeft("alice", "p"); !ok || d.Content != "tab B's" {
		t.Fatalf("a draft of no base dropped by the empty base's hash: %v %+v", ok, d)
	}
	cn.DropDraft(ph, "alice", "p", "tab B's", "")
	if _, ok := cn.DraftLeft("alice", "p"); ok {
		t.Error("the draft the page holds is still there")
	}
}

// DropDraft with the text it was read with drops only that draft: one
// left (merged) since stays.
func TestDropDraftOfATextLeavesANewerOne(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.LeaveDraft(ph, "alice", "p", "newer", ""); err != nil {
		t.Fatal(err)
	}
	older := "older"
	cn.DropDraft(ph, "alice", "p", older, "")
	if d, ok := cn.DraftLeft("alice", "p"); !ok || d.Content != "newer" {
		t.Errorf("a draft not the one read, dropped: %v %+v", ok, d)
	}
	newer := "newer"
	cn.DropDraft(ph, "alice", "p", newer, "")
	if _, ok := cn.DraftLeft("alice", "p"); ok {
		t.Error("the draft read is still there")
	}
}

// DropDraft of a text keeps a draft it can't read: no compare, no drop.
func TestDropDraftKeepsADraftItCantRead(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	if err := cn.LeaveDraft(ph, "alice", "p", "newer", ""); err != nil {
		t.Fatal(err)
	}
	p, ok := cn.leftDraftPath("alice", "p")
	if !ok {
		t.Fatal("no draft path")
	}
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	older := "older"
	cn.DropDraft(ph, "alice", "p", older, "")
	if _, err := os.Lstat(p); err != nil {
		t.Errorf("a draft that couldn't be read, dropped: %v", err)
	}
}

// OwnNewPage by its writer: the page's pending text the user's own is
// theirs, another user's is not, and a writer that can't be read is no
// proof (the conflict).
func TestOwnNewPageByItsWriter(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	bobs := "# Home\n\nbob's line\n"
	if err := cn.WriteDraft(ph, access.AsUser("bob"), draftSaveRead(cn, "index"), bobs, false); err != nil {
		t.Fatal(err)
	}
	s := draftSaveRead(cn, "index")
	s.Text = bobs + "\nmore\n"
	if !cn.OwnNewPage(s, "bob") {
		t.Error("bob's own pending text: not his")
	}
	if cn.OwnNewPage(s, "alice") {
		t.Error("bob's pending text: alice's")
	}
}
