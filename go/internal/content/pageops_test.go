package content

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	pagespkg "zonewiki/internal/pages"

	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// moveHeadCommit: the newest commit's subject and the files it changed.
func moveHeadCommit(t *testing.T, cn *Content) (string, []string) {
	t.Helper()
	if store.OpenStore != nil {
		e := movesNewest(t, cn, "alice")
		return e.Msg, e.Files
	}
	r := cn.RunGit("show", "--name-only", "--format=%s", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	var files []string
	for _, l := range lines[1:] {
		if l != "" {
			files = append(files, l)
		}
	}
	slices.Sort(files)
	return lines[0], files
}

// WritePagesOp writes new pages and pages there already in one commit,
// a user's private one among them; what a page there already held that
// was never in git is committed first, by its own commit, and the new
// pages' bytes are counted in the wiki's usage.
func TestWritePagesOpWritesAMixedList(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "a.md", "bob", "Update a")
	// An auto-save never committed; on a store that keeps no text outside
	// its versions, an edit by hand: none to keep first.
	storeByHand(t, cn, "a.md", storeText("# P\n\ntyped, not saved\n"))
	commitPage(t, cn, "b.md", "bob", "Update b")
	freshUsage(t, cn)
	before := usedKnown(t, cn, false)

	kept, err := cn.WritePagesOp(access.AsUser("alice"), pagespkg.PagesWrite{
		Pages: []pagespkg.PageWrite{
			{Slug: "a", Text: "# A\n\nnew a\n"},
			{Slug: "new", Text: "# New\n", IsNew: true},
			{Slug: "b", Text: "# B\n\nnew b\n"},
			{Slug: "spaces/~/alice/deep/mine", Text: "# Mine\n", IsNew: true},
		},
		Message: "Import pages (MCP)",
		What:    "pages before the import",
	})
	if wantKept := map[bool]int{true: 1, false: 0}[store.OpenStore == nil]; err != nil || kept != wantKept {
		t.Fatalf("kept %d, %v", kept, err)
	}
	for rel, want := range map[string]string{
		"a.md": "# A\n\nnew a\n", "new.md": "# New\n", "b.md": "# B\n\nnew b\n", "spaces/~/alice/deep/mine.md": "# Mine\n",
	} {
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
	msg, files := moveHeadCommit(t, cn)
	if want := []string{"a.md", "b.md", "new.md", "spaces/~/alice/deep/mine.md"}; msg != "Import pages (MCP)" || !slices.Equal(files, want) {
		t.Errorf("the commit: %q %v, want %v", msg, files, want)
	}
	if store.OpenStore == nil { // text kept first: only git has text outside its versions
		if r := cn.RunGit("log", "-1", "--format=%s", "HEAD~1", "--", "a.md"); strings.TrimSpace(r.Stdout) != "Save pages before the import" {
			t.Errorf("text kept first: %q", r.Stdout)
		}
		if r := cn.RunGit("show", "HEAD~1:a.md"); !strings.Contains(r.Stdout, "typed, not saved") {
			t.Errorf("the kept text: %q", r.Stdout)
		}
	}
	if got, want := usedKnown(t, cn, false), before+int64(len("# New\n")+len("# Mine\n")); got != want {
		t.Errorf("usage %d, want %d", got, want)
	}
}

// One page that isn't as it was said to be, or not the asker's to write,
// refuses the whole write: no page written, no commit, not even of the
// text kept first; so does a wiki without room for the new pages, which a
// replacement alone never asks.
func TestWritePagesOpIsRefusedWhole(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "a.md", "bob", "Update a")
	commitPage(t, cn, "spaces/~/bob/b.md", "bob", "Update b")
	storeByHand(t, cn, "a.md", storeText("# P\n\ntyped, not saved\n"))
	head := storeHead(t, cn)
	ok := []pagespkg.PageWrite{{Slug: "a", Text: "# A\n\nnew\n"}, {Slug: "fresh", Text: "# Fresh\n", IsNew: true}}
	for _, c := range []struct {
		name string
		bad  pagespkg.PageWrite
		kind refusal.Refusal
	}{
		{"a new page that is there", pagespkg.PageWrite{Slug: "a", Text: "x", IsNew: true}, refusal.RefusedExists},
		{"a page that isn't there", pagespkg.PageWrite{Slug: "missing", Text: "x"}, refusal.RefusedNotFound},
		{"another user's private page", pagespkg.PageWrite{Slug: "spaces/~/bob/b", Text: "x"}, refusal.RefusedNotFound},
		{"a new page in another user's folder", pagespkg.PageWrite{Slug: "spaces/~/bob/c", Text: "x", IsNew: true}, refusal.RefusedNotFound},
		{"a new page in a hidden folder", pagespkg.PageWrite{Slug: "_assets/c", Text: "x", IsNew: true}, refusal.RefusedInvalid},
		{"a page named twice", pagespkg.PageWrite{Slug: "fresh", Text: "again", IsNew: true}, refusal.RefusedInvalid},
	} {
		pages := append(slices.Clone(ok), c.bad)
		_, err := cn.WritePagesOp(access.AsUser("alice"), pagespkg.PagesWrite{Pages: pages, Message: "Write", What: "pages"})
		if pe, isRefusal := refusal.RefusalOf(err); !isRefusal || pe.Kind != c.kind {
			t.Errorf("%s: %v, want a refusal of kind %v", c.name, err, c.kind)
		}
		if storeFile(t, cn, filepath.Join(cn.Cfg.Data, "fresh.md")) != "" || !strings.Contains(storeFile(t, cn, filepath.Join(cn.Cfg.Data, "a.md")), "typed, not saved") {
			t.Errorf("%s: written", c.name)
		}
		if now := storeHead(t, cn); now != head {
			t.Errorf("%s: committed", c.name)
		}
	}

	freshUsage(t, cn)
	s := *cn.Settings()
	s.StorageMax = usedKnown(t, cn, true) + 5
	cn.Current.Store(&s)
	_, err := cn.WritePagesOp(access.AsUser("alice"), pagespkg.PagesWrite{Pages: ok, Message: "Write", What: "pages"})
	if pe, isRefusal := refusal.RefusalOf(err); !isRefusal || pe.Kind != refusal.RefusedFull {
		t.Errorf("no room: %v", err)
	}
	if storeFile(t, cn, filepath.Join(cn.Cfg.Data, "fresh.md")) != "" || !strings.Contains(storeFile(t, cn, filepath.Join(cn.Cfg.Data, "a.md")), "typed, not saved") {
		t.Error("no room: written")
	}
	// Replacing a page's text adds nothing new: it is never refused for room.
	// The hand's text is kept first on git; on SQLite it is a version of
	// its own already (by hand through the store), none left to keep.
	wantKept := 1
	if store.OpenStore != nil {
		wantKept = 0
	}
	if kept, err := cn.WritePagesOp(access.AsUser("alice"), pagespkg.PagesWrite{Pages: ok[:1], Message: "Write", What: "pages"}); err != nil || kept != wantKept {
		t.Errorf("a replacement in a full wiki: kept %d, %v", kept, err)
	}
}

// An undo is asked, planned and done in three steps, and the first two
// write nothing: what was asked says which files the changes changed and
// how, and the plan what each will be (a page the change made gone, one it
// changed with its text from before), what the undo will say it did and
// its commit's message. Only applyUndo writes, and then the same question
// has no plan any more: the pages were changed again, by the undo.
func TestAnUndosPlanWritesNothing(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	if store.OpenStore != nil { // git's first commit takes the home; the store's landing here
		storeLand(t, cn, "", "Initial import", map[string]string{"index.md": "# Home\n\nWelcome.\n"})
	}
	alice := access.AsUser("alice")
	home, made := filepath.Join(cn.Cfg.Data, "index.md"), filepath.Join(cn.Cfg.Data, "made.md")
	storeLand(t, cn, "alice", "Change the home, make a page", map[string]string{storeRel(cn, home): "# Home\n\nChanged.\n", storeRel(cn, made): "# Made\n"})
	sha := storeHead(t, cn)

	asked, err := cn.UndoAsked(alice, []string{sha, " " + strings.ToUpper(sha[:min(12, len(sha))])})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(asked.Files)
	if len(asked.Commits) != 1 || !slices.Equal(asked.Files, []string{"index.md", "made.md"}) ||
		asked.How["index.md"][sha] != 'M' || asked.How["made.md"][sha] != 'A' || len(asked.Tasks) != 0 {
		t.Fatalf("asked: %+v", asked)
	}
	plan, err := cn.PlanUndo(asked)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 2 || plan.Grows != 0 || len(plan.Tasks) != 0 {
		t.Fatalf("the plan: %+v", plan)
	}
	for _, s := range plan.Steps {
		switch {
		case s.Slug == "made" && s.Path == made && s.Text == nil:
		case s.Slug == "index" && s.Path == home && s.Text != nil && *s.Text == "# Home\n\nWelcome.\n":
		default:
			t.Errorf("a step: %+v", s)
		}
	}
	if !slices.Equal(plan.Done.Back, []string{"index"}) || !slices.Equal(plan.Done.Gone, []string{"made"}) {
		t.Errorf("what it will say: %+v", plan.Done)
	}
	if want := "Undo " + sha[:min(7, len(sha))] + ": Change the home, make a page"; plan.Message() != want {
		t.Errorf("message %q, want %q", plan.Message(), want)
	}
	// Nothing is written yet.
	if got, _ := moveDataFile(t, cn, "index.md"); got != "# Home\n\nChanged.\n" {
		t.Errorf("the home after planning: %q", got)
	}
	if _, there := moveDataFile(t, cn, "made.md"); !there || storeHead(t, cn) != sha || must(cn.IsUncommitted(home)) {
		t.Error("planning wrote something")
	}

	done, err := cn.ApplyUndo(alice, plan, " (test)")
	if err != nil {
		t.Fatal(err)
	}
	if done != plan.Done {
		t.Error("the undo says something else than its plan")
	}
	if got, _ := moveDataFile(t, cn, "index.md"); got != "# Home\n\nWelcome.\n" {
		t.Errorf("the home after the undo: %q", got)
	}
	if _, there := moveDataFile(t, cn, "made.md"); there {
		t.Error("the page the change made is still there")
	}
	if subject, files := moveHeadCommit(t, cn); subject != plan.Message()+" (test)" || !slices.Equal(files, []string{"index.md", "made.md"}) {
		t.Errorf("the undo's commit: %q %v", subject, files)
	}
	// Asked again, the change is still the user's to undo, and has no plan:
	// its pages were changed since.
	asked, err = cn.UndoAsked(alice, []string{sha})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cn.PlanUndo(asked); !moveRefusedWith(err, refusal.RefusedConflict) {
		t.Errorf("a plan for what was changed again: %v", err)
	}
	// What isn't the user's to undo is refused when asked, before any plan.
	if _, err := cn.UndoAsked(access.AsUser("vera"), []string{sha}); !moveRefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer asked: %v", err)
	}
}

// A move of a page that holds another user's draft commits the draft
// first, in its writer's name, and says so (kept), as for a text not in
// git yet: a rename, a folder's move and a note appended to the page.
func TestAMoveSaysAnotherUsersDraftWasKeptFirst(t *testing.T) {
	t.Parallel()
	for name, move := range map[string]func(cn *Content) (bool, error){
		"a rename": func(cn *Content) (bool, error) {
			_, kept, err := cn.RenamePageOp(access.AsUser("owner"), "notes/a", "notes/b", "", "")
			return kept, err
		},
		"a folder's move": func(cn *Content) (bool, error) {
			_, _, kept, err := cn.MoveFolderOp(access.AsUser("owner"), "notes", "kept", "", "")
			return kept == 1, err
		},
		"a note appended": func(cn *Content) (bool, error) {
			text := "An idea.\n"
			note, err := cn.CreateQuicknote(access.AsUser("owner"), "idea", &text, "")
			if err != nil {
				return false, err
			}
			_, _, keptPage, err := cn.AppendQuicknote(access.AsUser("owner"), note, "notes/a", "Idea", "")
			return keptPage, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := pullsWiki(t, true, map[string]string{"notes/a.md": "# A\n"})
			x2OffDisk(t, cn, "notes/a.md", "diary.md")
			writeSpace(t, cn, place.MainSpaceFile, "members = owner:owns, dana:writes\n")
			if err := cn.WriteDraft(access.AsUser("dana"), draftSaveRead(cn, "notes/a"), "# A\n\nDana's draft.\n", false); err != nil {
				t.Fatal(err)
			}
			kept, err := move(cn)
			if err != nil {
				t.Fatal(err)
			}
			log := x2Log(t, cn)
			if !kept || !strings.Contains(log, "dana Save notes/") {
				t.Errorf("kept %v; log:\n%s", kept, log)
			}
		})
	}
}

// Where git can't say whether a file holds uncommitted text (its index
// broken), an undo's plan is refused: one file asked file by file
// (IsUncommitted), more than undoBatch asked at once (Unversioned).
// Never read as "nothing uncommitted", which would write over that text.
func TestAnUndoIsRefusedWhereGitCantSayWhatIsUncommitted(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index")
	t.Parallel()
	for _, n := range []int{1, pagespkg.UndoBatch + 1} {
		cn := importOpContent(t)
		var paths []string
		for i := range n {
			p := filepath.Join(cn.Cfg.Data, fmt.Sprintf("p%d.md", i))
			if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, p)
		}
		if err := cn.GitCommit("alice", "Make pages", paths...); err != nil {
			t.Fatal(err)
		}
		asked, err := cn.UndoAsked(access.AsUser("alice"), []string{storeHead(t, cn)})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths[0], []byte("# P\n\nunsaved\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, ".git", "index"), []byte("not an index"), 0o666); err != nil {
			t.Fatal(err)
		}
		if plan, err := cn.PlanUndo(asked); err == nil {
			t.Errorf("%d files: git failed, and the undo was planned: %d steps", n, len(plan.Steps))
		} else if strings.Contains(err.Error(), "fatal") {
			t.Errorf("%d files: git's words said to the user: %v", n, err) // they may name any file
		}
	}
}

// ApplyUndo checks the uploads once more under their lock: where git
// can't say then whether one holds uncommitted bytes (its index broken
// between the plan and the write), the undo is refused, the upload left.
func TestAnUndoOfAnUploadIsRefusedWhereGitCantSayAtTheWrite(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index")
	t.Parallel()
	cn := importOpContent(t)
	up := filepath.Join(cn.Cfg.Data, "_assets", "pic.png")
	if err := os.MkdirAll(filepath.Dir(up), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(up, []byte("png"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit("alice", "Upload pic", up); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	asked, err := cn.UndoAsked(alice, []string{storeHead(t, cn)})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := cn.PlanUndo(asked)
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Upload == "" {
		t.Fatalf("the plan: %+v %v", plan, err)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, ".git", "index"), []byte("not an index"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.ApplyUndo(alice, plan, " (test)"); err == nil {
		t.Error("git failed, and the upload's undo was written")
	} else if strings.Contains(err.Error(), "fatal") {
		t.Errorf("git's words said to the user: %v", err) // they may name any file
	}
	if !pagefiles.Exists(up) {
		t.Error("the upload was taken away")
	}
}
