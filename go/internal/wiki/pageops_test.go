package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
)

// headCommit: the newest commit's subject and the files it changed.
func headCommit(t *testing.T, wk *Wiki) (string, []string) {
	t.Helper()
	r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD")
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

// writePagesOp writes new pages and pages there already in one commit,
// a user's private one among them; what a page there already held that
// was never in git is committed first, by its own commit, and the new
// pages' bytes are counted in the wiki's usage.
func TestWritePagesOpWritesAMixedList(t *testing.T) {
	t.Parallel()
	wk := lastCommitsWiki(t, true)
	commitPage(t, wk, "a.md", "bob", "Update a")
	writePageSaying(t, wk, "a.md", "typed, not saved") // an auto-save never committed
	commitPage(t, wk, "b.md", "bob", "Update b")
	freshUsage(t, wk)
	before := wk.UsedBytes(false)

	kept, err := wk.writePagesOp(access.AsUser("alice"), pagesWrite{
		pages: []pageWrite{
			{slug: "a", text: "# A\n\nnew a\n"},
			{slug: "new", text: "# New\n", isNew: true},
			{slug: "b", text: "# B\n\nnew b\n"},
			{slug: "spaces/~/alice/deep/mine", text: "# Mine\n", isNew: true},
		},
		message: "Import pages (MCP)",
		what:    "pages before the import",
	})
	if err != nil || kept != 1 {
		t.Fatalf("kept %d, %v", kept, err)
	}
	for rel, want := range map[string]string{
		"a.md": "# A\n\nnew a\n", "new.md": "# New\n", "b.md": "# B\n\nnew b\n", "spaces/~/alice/deep/mine.md": "# Mine\n",
	} {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
	msg, files := headCommit(t, wk)
	if want := []string{"a.md", "b.md", "new.md", "spaces/~/alice/deep/mine.md"}; msg != "Import pages (MCP)" || !slices.Equal(files, want) {
		t.Errorf("the commit: %q %v, want %v", msg, files, want)
	}
	if r := wk.RunGit("log", "-1", "--format=%s", "HEAD~1", "--", "a.md"); strings.TrimSpace(r.Stdout) != "Save pages before the import" {
		t.Errorf("text kept first: %q", r.Stdout)
	}
	if r := wk.RunGit("show", "HEAD~1:a.md"); !strings.Contains(r.Stdout, "typed, not saved") {
		t.Errorf("the kept text: %q", r.Stdout)
	}
	if got, want := wk.UsedBytes(false), before+int64(len("# New\n")+len("# Mine\n")); got != want {
		t.Errorf("usage %d, want %d", got, want)
	}
}

// One page that isn't as it was said to be, or not the asker's to write,
// refuses the whole write: no page written, no commit, not even of the
// text kept first; so does a wiki without room for the new pages, which a
// replacement alone never asks.
func TestWritePagesOpIsRefusedWhole(t *testing.T) {
	t.Parallel()
	wk := lastCommitsWiki(t, true)
	commitPage(t, wk, "a.md", "bob", "Update a")
	commitPage(t, wk, "spaces/~/bob/b.md", "bob", "Update b")
	writePageSaying(t, wk, "a.md", "typed, not saved")
	head := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	ok := []pageWrite{{slug: "a", text: "# A\n\nnew\n"}, {slug: "fresh", text: "# Fresh\n", isNew: true}}
	for _, c := range []struct {
		name string
		bad  pageWrite
		kind Refusal
	}{
		{"a new page that is there", pageWrite{slug: "a", text: "x", isNew: true}, refusal.RefusedExists},
		{"a page that isn't there", pageWrite{slug: "missing", text: "x"}, refusal.RefusedNotFound},
		{"another user's private page", pageWrite{slug: "spaces/~/bob/b", text: "x"}, refusal.RefusedNotFound},
		{"a new page in another user's folder", pageWrite{slug: "spaces/~/bob/c", text: "x", isNew: true}, refusal.RefusedNotFound},
		{"a new page in a hidden folder", pageWrite{slug: "_assets/c", text: "x", isNew: true}, refusal.RefusedInvalid},
		{"a page named twice", pageWrite{slug: "fresh", text: "again", isNew: true}, refusal.RefusedInvalid},
	} {
		pages := append(slices.Clone(ok), c.bad)
		_, err := wk.writePagesOp(access.AsUser("alice"), pagesWrite{pages: pages, message: "Write", what: "pages"})
		if pe, isRefusal := refusal.RefusalOf(err); !isRefusal || pe.Kind != c.kind {
			t.Errorf("%s: %v, want a refusal of kind %v", c.name, err, c.kind)
		}
		if pagefiles.Exists(filepath.Join(wk.Cfg.Data, "fresh.md")) || !strings.Contains(fileText(t, filepath.Join(wk.Cfg.Data, "a.md")), "typed, not saved") {
			t.Errorf("%s: written", c.name)
		}
		if now := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout); now != head {
			t.Errorf("%s: committed", c.name)
		}
	}

	freshUsage(t, wk)
	s := *wk.Settings()
	s.StorageMax = wk.UsedBytes(true) + 5
	wk.Current.Store(&s)
	_, err := wk.writePagesOp(access.AsUser("alice"), pagesWrite{pages: ok, message: "Write", what: "pages"})
	if pe, isRefusal := refusal.RefusalOf(err); !isRefusal || pe.Kind != refusal.RefusedFull {
		t.Errorf("no room: %v", err)
	}
	if pagefiles.Exists(filepath.Join(wk.Cfg.Data, "fresh.md")) || !strings.Contains(fileText(t, filepath.Join(wk.Cfg.Data, "a.md")), "typed, not saved") {
		t.Error("no room: written")
	}
	// Replacing a page's text adds nothing new: it is never refused for room.
	if kept, err := wk.writePagesOp(access.AsUser("alice"), pagesWrite{pages: ok[:1], message: "Write", what: "pages"}); err != nil || kept != 1 {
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
	wk := importOpWiki(t)
	alice := access.AsUser("alice")
	home, made := filepath.Join(wk.Cfg.Data, "index.md"), filepath.Join(wk.Cfg.Data, "made.md")
	for path, text := range map[string]string{home: "# Home\n\nChanged.\n", made: "# Made\n"} {
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := wk.GitCommit("alice", "Change the home, make a page", home, made); err != nil {
		t.Fatal(err)
	}
	sha := headSHA(t, wk)

	asked, err := wk.undoAsked(alice, []string{sha, " " + strings.ToUpper(sha[:12])})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(asked.files)
	if len(asked.commits) != 1 || !slices.Equal(asked.files, []string{"index.md", "made.md"}) ||
		asked.how["index.md"][sha] != 'M' || asked.how["made.md"][sha] != 'A' || len(asked.tasks) != 0 {
		t.Fatalf("asked: %+v", asked)
	}
	plan, err := wk.planUndo(asked)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.steps) != 2 || plan.grows != 0 || len(plan.tasks) != 0 {
		t.Fatalf("the plan: %+v", plan)
	}
	for _, s := range plan.steps {
		switch {
		case s.slug == "made" && s.path == made && s.text == nil:
		case s.slug == "index" && s.path == home && s.text != nil && *s.text == "# Home\n\nWelcome.\n":
		default:
			t.Errorf("a step: %+v", s)
		}
	}
	if !slices.Equal(plan.done.Back, []string{"index"}) || !slices.Equal(plan.done.Gone, []string{"made"}) {
		t.Errorf("what it will say: %+v", plan.done)
	}
	if want := "Undo " + sha[:7] + ": Change the home, make a page"; plan.message() != want {
		t.Errorf("message %q, want %q", plan.message(), want)
	}
	// Nothing is written yet.
	if got, _ := dataFile(t, wk, "index.md"); got != "# Home\n\nChanged.\n" {
		t.Errorf("the home after planning: %q", got)
	}
	if _, there := dataFile(t, wk, "made.md"); !there || headSHA(t, wk) != sha || wk.IsUncommitted(home) {
		t.Error("planning wrote something")
	}

	done, err := wk.applyUndo(alice, plan, " (test)")
	if err != nil {
		t.Fatal(err)
	}
	if done != plan.done {
		t.Error("the undo says something else than its plan")
	}
	if got, _ := dataFile(t, wk, "index.md"); got != "# Home\n\nWelcome.\n" {
		t.Errorf("the home after the undo: %q", got)
	}
	if _, there := dataFile(t, wk, "made.md"); there {
		t.Error("the page the change made is still there")
	}
	if subject, files := headCommit(t, wk); subject != plan.message()+" (test)" || !slices.Equal(files, []string{"index.md", "made.md"}) {
		t.Errorf("the undo's commit: %q %v", subject, files)
	}
	// Asked again, the change is still the user's to undo, and has no plan:
	// its pages were changed since.
	asked, err = wk.undoAsked(alice, []string{sha})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wk.planUndo(asked); !refusedWith(err, refusal.RefusedConflict) {
		t.Errorf("a plan for what was changed again: %v", err)
	}
	// What isn't the user's to undo is refused when asked, before any plan.
	if _, err := wk.undoAsked(access.AsUser("vera"), []string{sha}); !refusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer asked: %v", err)
	}
}

// A move of a page that holds another user's draft commits the draft
// first, in its writer's name, and says so (kept), as for a text not in
// git yet: a rename, a folder's move and a note appended to the page.
func TestAMoveSaysAnotherUsersDraftWasKeptFirst(t *testing.T) {
	t.Parallel()
	for name, move := range map[string]func(wk *Wiki) (bool, error){
		"a rename": func(wk *Wiki) (bool, error) {
			_, kept, err := wk.RenamePageOp(access.AsUser("owner"), "notes/a", "notes/b", "", "")
			return kept, err
		},
		"a folder's move": func(wk *Wiki) (bool, error) {
			_, _, kept, err := wk.MoveFolderOp(access.AsUser("owner"), "notes", "kept", "", "")
			return kept == 1, err
		},
		"a note appended": func(wk *Wiki) (bool, error) {
			text := "An idea.\n"
			note, err := wk.CreateQuicknote(access.AsUser("owner"), "idea", &text, "")
			if err != nil {
				return false, err
			}
			_, _, keptPage, err := wk.AppendQuicknote(access.AsUser("owner"), note, "notes/a", "Idea", "")
			return keptPage, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk := pullsWiki(t, true, map[string]string{"notes/a.md": "# A\n"})
			writeSpace(t, wk, place.MainSpaceFile, "members = owner:owns, dana:writes\n")
			cur := "# A\n"
			if err := wk.WriteDraft(access.AsUser("dana"), "notes/a", wk.SafePath("notes/a"), &cur, "# A\n\nDana's draft.\n", false); err != nil {
				t.Fatal(err)
			}
			kept, err := move(wk)
			if err != nil {
				t.Fatal(err)
			}
			log := wk.RunGit("log", "--format=%an %s").Stdout
			if !kept || !strings.Contains(log, "dana Save notes/") {
				t.Errorf("kept %v; log:\n%s", kept, log)
			}
		})
	}
}
