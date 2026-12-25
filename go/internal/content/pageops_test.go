package content

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	pagespkg "zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// moveHeadCommit: the newest commit's subject and the files it changed
// (wiki rels): git's of the main space's repository, or the store's
// history as alice's Changes list it.
func moveHeadCommit(t *testing.T, cn *Content) (string, []string) {
	t.Helper()
	return moveHeadCommitIn(t, cn, "main")
}

// moveHeadCommitIn: moveHeadCommit of the repository of the store key
// (the SQLite store's one history whatever the key).
func moveHeadCommitIn(t *testing.T, cn *Content, key string) (string, []string) {
	t.Helper()
	if storetest.KeptWhole() {
		e := movesNewest(t, cn, "alice")
		return e.Msg, e.Files
	}
	r := storetest.GitIn(t, cn.Store, key, "show", "--name-only", "--format=%s", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	var files []string
	for _, l := range lines[1:] {
		if l != "" {
			files = append(files, key+"/"+l)
		}
	}
	slices.Sort(files)
	return lines[0], files
}

// WritePagesOp writes new pages and pages there already in one commit;
// what a page there already held that was never in git is committed
// first, by its own commit, and the new pages' bytes are counted in the
// wiki's usage. A user's private page is written so too, in a commit of
// its space's; one among the main space's is another repository's, so
// the list is refused whole, no page written (its callers ask it space by
// space: ReplacePagesOp).
func TestWritePagesOpWritesAMixedList(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	storetest.GitOn(t, cn.Store, "~/alice/home")
	accesstest.CommitPage(t, cn.Access, "main/a.md", "bob", "Update a")
	// An auto-save never committed; on a store that keeps no text outside
	// its versions, an edit by hand: none to keep first.
	accesstest.ByHand(t, cn.Access, "main/a.md", plaintest.TextPtr("# P\n\ntyped, not saved\n"))
	accesstest.CommitPage(t, cn.Access, "main/b.md", "bob", "Update b")
	accesstest.ForgetUsage(t, cn.Access)
	before := accesstest.UsedBytes(t, cn.Access, false)

	ph := sharedtest.HoldPages(t, cn)
	kept, err := cn.WritePagesOp(ph, access.AsUser("alice"), pagespkg.PagesWrite{
		Pages: []pagespkg.PageWrite{
			{Slug: "main/a", Text: "# A\n\nnew a\n"},
			{Slug: "main/new", Text: "# New\n", IsNew: true},
			{Slug: "main/b", Text: "# B\n\nnew b\n"},
		},
		Message: "Import pages (MCP)",
		What:    "pages before the import",
	})
	if wantKept := map[bool]int{true: 1, false: 0}[!storetest.KeptWhole()]; err != nil || kept != wantKept {
		t.Fatalf("kept %d, %v", kept, err)
	}
	mine := pagespkg.PageWrite{Slug: layouttest.Own("alice", "deep/mine"), Text: "# Mine\n", IsNew: true}
	if !storetest.KeptWhole() {
		_, err := cn.WritePagesOp(ph, access.AsUser("alice"), pagespkg.PagesWrite{Message: "Import pages (MCP)", What: "pages before the import",
			Pages: []pagespkg.PageWrite{{Slug: "main/b", Text: "# B\n\nnever\n"}, {Slug: "main/never", Text: "# Never\n", IsNew: true}, mine}})
		if err == nil || !strings.Contains(err.Error(), "reaches two spaces") {
			t.Errorf("a list over two spaces: %v", err)
		}
		for _, slug := range []string{"main/never", mine.Slug} {
			if text, there := accesstest.Read(cn.Access, slug+".md"); there {
				t.Errorf("%s written by a list over two spaces: %q", slug, text)
			}
		}
	}
	msg, files := moveHeadCommit(t, cn)
	if want := []string{"main/a.md", "main/b.md", "main/new.md"}; msg != "Import pages (MCP)" || !slices.Equal(files, want) {
		t.Errorf("the commit: %q %v, want %v", msg, files, want)
	}
	if _, err := cn.WritePagesOp(ph, access.AsUser("alice"), pagespkg.PagesWrite{Pages: []pagespkg.PageWrite{mine}, Message: "Import pages (MCP)", What: "pages before the import"}); err != nil {
		t.Fatalf("alice's own page: %v", err)
	}
	msg, files = moveHeadCommitIn(t, cn, layouttest.Own("alice"))
	if want := []string{mine.Slug + ".md"}; msg != "Import pages (MCP)" || !slices.Equal(files, want) {
		t.Errorf("the commit in her space: %q %v, want %v", msg, files, want)
	}
	for rel, want := range map[string]string{
		"main/a.md": "# A\n\nnew a\n", "main/new.md": "# New\n", "main/b.md": "# B\n\nnew b\n", layouttest.Own("alice", "deep/mine.md"): "# Mine\n",
	} {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
	if !storetest.KeptWhole() { // text kept first: only git has text outside its versions
		if r := storetest.GitIn(t, cn.Store, "main", "log", "-1", "--format=%s", "HEAD~1", "--", "a.md"); strings.TrimSpace(r.Stdout) != "Save pages before the import" {
			t.Errorf("text kept first: %q", r.Stdout)
		}
		if r := storetest.GitIn(t, cn.Store, "main", "show", "HEAD~1:a.md"); !strings.Contains(r.Stdout, "typed, not saved") {
			t.Errorf("the kept text: %q", r.Stdout)
		}
	}
	if got, want := accesstest.UsedBytes(t, cn.Access, false), before+int64(len("# New\n")+len("# Mine\n")); got != want {
		t.Errorf("usage %d, want %d", got, want)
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
	if storetest.KeptWhole() { // git's first commit takes the home; the store's landing here
		accesstest.Land(t, cn.Access, "", "Initial import", map[string]string{"main/index.md": "# Home\n\nWelcome.\n"})
	}
	alice := access.AsUser("alice")
	home, made := filepath.Join(cn.Cfg.Data, "main", "index.md"), filepath.Join(cn.Cfg.Data, "main", "made.md")
	accesstest.Land(t, cn.Access, "alice", "Change the home, make a page", map[string]string{accesstest.Rel(cn.Access, home): "# Home\n\nChanged.\n", accesstest.Rel(cn.Access, made): "# Made\n"})
	sha := accesstest.Head(t, cn.Access)

	versions, err := cn.UndoVersions([]string{versionAtText(t, cn, "main/index.md", sha), " " + versionAtText(t, cn, "main/index.md", strings.ToUpper(sha[:min(12, len(sha))]))}) // the door takes spaces and case off
	if err != nil {
		t.Fatal(err)
	}
	asked, err := cn.UndoAsked(alice, versions)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(asked.Files)
	if len(asked.Commits) != 1 || !slices.Equal(asked.Files, []string{"main/index.md", "main/made.md"}) ||
		asked.How["main/index.md"][sha] != 'M' || asked.How["main/made.md"][sha] != 'A' || len(asked.Tasks) != 0 {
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
		case s.Slug == "main/made" && s.Path == made && s.Text == nil:
		case s.Slug == "main/index" && s.Path == home && s.Text != nil && *s.Text == "# Home\n\nWelcome.\n":
		default:
			t.Errorf("a step: %+v", s)
		}
	}
	if !slices.Equal(plan.Done.Back, []string{"main/index"}) || !slices.Equal(plan.Done.Gone, []string{"main/made"}) {
		t.Errorf("what it will say: %+v", plan.Done)
	}
	if want := "Undo " + sha[:min(7, len(sha))] + ": Change the home, make a page"; string(plan.Message()) != want {
		t.Errorf("message %q, want %q", plan.Message(), want)
	}
	// Nothing is written yet.
	if got, _ := accesstest.DataFile(t, cn.Access, "main/index.md"); got != "# Home\n\nChanged.\n" {
		t.Errorf("the home after planning: %q", got)
	}
	if _, there := accesstest.DataFile(t, cn.Access, "main/made.md"); !there || accesstest.Head(t, cn.Access) != sha || plaintest.Must(cn.IsUncommitted(home)) {
		t.Error("planning wrote something")
	}

	ph := sharedtest.HoldPages(t, cn)
	done, err := cn.ApplyUndo(ph, alice, plan, " (test)")
	if err != nil {
		t.Fatal(err)
	}
	if done != plan.Done {
		t.Error("the undo says something else than its plan")
	}
	if got, _ := accesstest.DataFile(t, cn.Access, "main/index.md"); got != "# Home\n\nWelcome.\n" {
		t.Errorf("the home after the undo: %q", got)
	}
	if _, there := accesstest.DataFile(t, cn.Access, "main/made.md"); there {
		t.Error("the page the change made is still there")
	}
	if subject, files := moveHeadCommit(t, cn); subject != string(plan.Message())+" (test)" || !slices.Equal(files, []string{"main/index.md", "main/made.md"}) {
		t.Errorf("the undo's commit: %q %v", subject, files)
	}
	// Asked again, the change is still the user's to undo, and has no plan:
	// its pages were changed since.
	asked, err = cn.UndoAsked(alice, versionAtMain(t, cn, sha))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cn.PlanUndo(asked); !storetest.RefusedWith(err, refusal.RefusedConflict) {
		t.Errorf("a plan for what was changed again: %v", err)
	}
	// What isn't the user's to undo is refused when asked, before any plan.
	if _, err := cn.UndoAsked(access.AsUser("vera"), versionAtMain(t, cn, sha)); !storetest.RefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("a viewer asked: %v", err)
	}
}

// Where git can't say whether a file holds uncommitted text (its index
// broken), an undo's plan is refused: one file asked file by file
// (IsUncommitted), more than UndoBatch asked at once (Unversioned).
// Never read as "nothing uncommitted", which would write over that text.
func TestAnUndoIsRefusedWhereGitCantSayWhatIsUncommitted(t *testing.T) {
	storeOnDiskOnly(t, "a broken .git/index")
	t.Parallel()
	for _, n := range []int{1, pagespkg.UndoBatch + 1} {
		cn := importOpContent(t)
		var paths []string
		for i := range n {
			p := filepath.Join(cn.Cfg.Data, "main", fmt.Sprintf("p%d.md", i))
			if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, p)
		}
		storetest.Commit(t, cn.Store, "alice", "Make pages", paths...)
		asked, err := cn.UndoAsked(access.AsUser("alice"), versionAtMain(t, cn, accesstest.Head(t, cn.Access)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths[0], []byte("# P\n\nunsaved\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", ".git", "index"), []byte("not an index"), 0o666); err != nil {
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
	up := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main), "pic.png")
	if err := os.MkdirAll(filepath.Dir(up), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(up, []byte("png"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.Commit(t, cn.Store, "alice", "Upload pic", up)
	alice := access.AsUser("alice")
	asked, err := cn.UndoAsked(alice, versionAtMain(t, cn, accesstest.Head(t, cn.Access)))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := cn.PlanUndo(asked)
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Upload == "" {
		t.Fatalf("the plan: %+v %v", plan, err)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", ".git", "index"), []byte("not an index"), 0o666); err != nil {
		t.Fatal(err)
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.ApplyUndo(ph, alice, plan, " (test)"); err == nil {
		t.Error("git failed, and the upload's undo was written")
	} else if strings.Contains(err.Error(), "fatal") {
		t.Errorf("git's words said to the user: %v", err) // they may name any file
	}
	if !pagefiles.Exists(up) {
		t.Error("the upload was taken away")
	}
}
