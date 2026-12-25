package content

// Who may move a page to another space, and what the move asks first
// (docs/spec/users.md, Who may move a page to another space): whoever
// writes in the space the page leaves and in the one it enters, moveAsked
// first whenever the two differ; no further rule for a move to fewer
// people, an admin's too.

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/embeds"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// A task's [[page]] follows a move into ops in ops: a task of far, which
// alice isn't in, and one of dev, whose members don't all see ops, keep
// the old address.
func TestATasksLinkFollowsAMoveOnlyInTheSpaceThePageEnters(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between two spaces is a sequence, which needs their histories
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	tasks := map[string]*access.Task{}
	ph := sharedtest.HoldPages(t, cn)
	for _, c := range []struct {
		user  access.Asker
		space string
	}{{alice, "ops"}, {bob, "far"}, {alice, "dev"}} {
		list, err := cn.CreateListOp(ph, c.user, c.space+"work", false, false, c.space, "")
		if err != nil {
			t.Fatal(err)
		}
		tasks[c.space] = newTestTask(t, ph, cn, c.user.Name, "See [[/dev/x]]", false, "list", list)
	}
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Space("dev", "x"), layouttest.Space("ops", "y"), "", yesTo(cn, alice, layouttest.Space("dev", "x"), layouttest.Space("ops", "y"))); err != nil {
		t.Fatal(err)
	}
	for space, task := range tasks {
		got := cn.TaskFiles.Find(task.ID)
		title := ""
		if got != nil {
			title = got.Title
		}
		if want := map[bool]string{true: "See [[/ops/y]]", false: "See [[/dev/x]]"}[space == "ops"]; title != want {
			t.Errorf("the task of %s: %q, not %q", space, title, want)
		}
	}
}

// The mover's own notes, pages and tasks keep their links alive: filing a
// note (Append to page, Move to wiki) re-points the link to it on
// another of her notes, and a rename in the main space the link on her
// personal page and in her own task.
func TestAMoveRepointsTheMoversOwnLinks(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"append", "move to wiki"} {
		cn := movesWiki(t)
		storetest.GitOn(t, cn.Store, "~/alice/home") // a note filed in another space needs both histories
		ph := sharedtest.HoldPages(t, cn)
		alice := access.AsUser("alice")
		note, err := cn.CreateQuicknote(ph, alice, "idea", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		text := "See [[/" + note + "]].\n"
		other, err := cn.CreateQuicknote(ph, alice, "other", &text, "")
		if err != nil {
			t.Fatal(err)
		}
		if how == "append" {
			_, _, _, err = cn.AppendQuicknote(ph, alice, note, "main/x", "Idea", "", appendYesTo(cn, alice, note, "main/x", "Idea"))
		} else {
			_, _, err = cn.MoveQuicknote(ph, alice, note, "main/notes", "idea", false, "", sharedtest.DigestOf(cn.CheckQuicknoteMove(alice, note, "main/notes/idea", "")))
		}
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := accesstest.DataFile(t, cn.Access, other+".md"); strings.Contains(got, "[[/"+note+"]]") {
			t.Errorf("%s: her other note still links the note's old name: %q", how, got)
		}
	}
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	mine := filepath.Join(cn.Cfg.Data, layouttest.Own("alice", "mine.md"))
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, mine), plaintest.TextPtr("See [[/main/x]].\n"))
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "See [[/main/x]]", true)
	if _, _, err := cn.RenamePageOp(ph, alice, "main/x", "main/y", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, mine); !strings.Contains(got, "[[/main/y]]") {
		t.Errorf("her personal page: %q", got)
	}
	if got := cn.TaskFiles.Find(task.ID); got == nil || got.Title != "See [[/main/y]]" {
		t.Errorf("her own task: %+v", got)
	}
}

// moveFollowedTo: the places of files whose page now links to target.
func moveFollowedTo(t *testing.T, cn *Content, files map[string]string, target string) []string {
	t.Helper()
	var out []string
	for f, p := range files {
		if strings.Contains(accesstest.File(t, cn.Access, p), "[["+target+"]]") {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

// A rename inside the main space takes the links to the page along
// wherever every reader sees the main space: on another user's personal
// page and in her private task too, though bob renames it and doesn't
// read there, and in a space whose members all see the main space.
func TestAMainSpaceRenameRepointsHerPrivateLink(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	files := placeLinks(t, cn, "/main/x", "~alice", "dev", "")
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "See [[/main/x]]", true)
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowedTo(t, cn, files, "/main/x2"); !slices.Equal(got, []string{"", "dev", "~alice"}) {
		t.Errorf("followed in %q: the main space, dev and ~alice", got)
	}
	if got := cn.TaskFiles.Find(task.ID); got == nil || got.Title != "See [[/main/x2]]" {
		t.Errorf("her private task: %+v", got)
	}
}

// A rename commits others' drafts first only in the files it writes: bob's
// main-space rename re-points the link on alice's page and in her task, so
// her draft of the page (an auto-save) and her task file's uncommitted
// change are committed first, in her name, then the links re-pointed in
// Zonewiki's commit (bob writes neither); her other draft, and a file of
// no known author in dev, whose links the rename doesn't change, stay as
// they lay, in no commit, though links follow in both places.
func TestARenameCommitsOthersDraftsOnlyOfWhatItWrites(t *testing.T) {
	storeOnDiskOnly(t, "text left uncommitted on disk and git's status of it; SQLite's case: TestOnSQLiteARenameCommitsOthersDraftsOnlyOfWhatItWrites")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store)
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "alice", "See [[/main/x]]", true)
	for _, key := range []string{"main", "~/alice/home"} {
		if r := storetest.GitIn(t, cn.Store, key, "status", "--porcelain"); r.Stdout != "" {
			t.Fatalf("not all committed in %s: %s", key, r.Stdout)
		}
	}
	files := placeLinks(t, cn, "/main/x", "~alice")
	other := filepath.Join(cn.Cfg.Data, layouttest.Own("alice", "other.md"))
	movesPage(t, cn, layouttest.Own("alice", "other.md"))
	movesPage(t, cn, layouttest.Space("dev", "loose.md"))
	for _, p := range []string{files["~alice"], other} {
		cn.NoteDraft(p, "alice")
	}
	t.Cleanup(func() { cn.ForgetDrafts(layouttest.Own("alice", "links.md"), layouttest.Own("alice", "other.md")) })
	var taskFile string
	for _, f := range moveTaskFilesOf(t, cn, cn.TaskFiles.EveryOwner()) {
		if strings.Contains(accesstest.File(t, cn.Access, f.Path), "See [[/main/x]]") {
			taskFile = f.Path
		}
	}
	if err := os.WriteFile(taskFile, []byte(strings.Replace(accesstest.File(t, cn.Access, taskFile), "See [[/main/x]]", "See [[/main/x]] soon", 1)), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, files["~alice"]); !strings.Contains(got, "[[/main/x2]]") {
		t.Fatalf("her page's link didn't follow: %q", got)
	}
	log := storetest.GitIn(t, cn.Store, "~/alice/home", "log", "--format=%an: %s", "--name-only").Stdout
	if !strings.Contains(log, "alice: Save ~/alice/home/links\n\nlinks.md") {
		t.Errorf("her draft of the page whose link follows isn't committed first, as hers:\n%s", log)
	}
	if got := strings.TrimSpace(storetest.GitIn(t, cn.Store, "~/alice/home", "log", "--format=%an", "--", taskFile).Stdout); got != "Zonewiki\nalice\nalice" {
		t.Errorf("her task file: by %q, not Zonewiki's re-pointing after her change, committed first, after her task's creation", got)
	}
	left := map[string]bool{}
	for _, f := range plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})) {
		left[f.Rel] = true
	}
	if !left[layouttest.Own("alice", "other.md")] || !left[layouttest.Space("dev", "loose.md")] || len(left) != 2 {
		t.Errorf("left uncommitted: %v; want her other draft and dev's loose file alone", left)
	}
}

// Bob's undo of his own rename answers alike whether a page he doesn't see
// (alice's personal one) linked to the renamed page or not: her link is
// re-pointed in Zonewiki's commit, not his, which holds nothing hidden
// from him; Zonewiki's he can't undo, as a commit that isn't there.
func TestUndoOfARenameTellsNothingOfHiddenLinks(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t, "~alice")
	bob := access.AsUser("bob")
	ph := sharedtest.HoldPages(t, cn)
	undo := func(sha, key string) string {
		short := sha[:min(7, len(sha))]
		_, err := cn.UndoChangesOp(ph, bob, undoVersionsAt(t, short+"@"+key), "", nil)
		if err == nil {
			t.Fatalf("the undo of %s went through", sha)
		}
		return strings.ReplaceAll(err.Error(), short, "SHA")
	}
	var said []string
	for _, slug := range []string{"main/y", "main/x"} {
		if _, _, err := cn.RenamePageOp(ph, bob, slug, slug+"2", "", ""); err != nil {
			t.Fatal(err)
		}
		said = append(said, undo(string(movesLast(t, cn, slug+"2.md").Sha.ID), "main"))
	}
	if said[0] != said[1] {
		t.Errorf("undo says %q where nothing hidden links, %q where alice's private page does", said[0], said[1])
	}
	theirs := movesLast(t, cn, layouttest.Own("alice", "links.md"))
	if theirs.Author == "" {
		theirs.Author = "Zonewiki" // the history names no author of Zonewiki's own
	}
	if mine := movesLast(t, cn, "main/x2.md"); theirs.Author+"|"+theirs.Msg != "Zonewiki|Re-point the links to a moved page" || mine.Author+"|"+mine.Msg != "bob|Rename main/x to main/x2" {
		t.Fatalf("the two commits: %s|%s, %s|%s", theirs.Author, theirs.Msg, mine.Author, mine.Msg)
	}
	if !storetest.KeptWhole() {
		if got := storetest.GitIn(t, cn.Store, "~/alice/home", "log", "-1", "--format=%an|%s", "--name-only").Stdout; !strings.Contains(got, "Zonewiki|Re-point the links to a moved page\n\nlinks.md\n") {
			t.Fatalf("the two commits:\n%s", got)
		}
	}
	if got, none := undo(string(theirs.Sha.ID), "~/alice/home"), undo("0123456789abcdef", "main"); !strings.HasPrefix(got, "No change") || !strings.HasPrefix(none, "No change") {
		t.Errorf("an undo of Zonewiki's commit says %q, of one that isn't there %q", got, none)
	}
}

// In bob's Changes his rename is listed, in sharing mode too, whether or
// not a page he doesn't see linked to it, and Zonewiki's commit that
// re-points alice's link isn't (he sees none of its files); alice sees it,
// with her page alone.
func TestChangesTellNothingOfHiddenLinks(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t, "~alice")
	ph := sharedtest.HoldPages(t, cn)
	for _, s := range []string{"main/y", "main/x"} {
		if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), s, s+"2", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	msgs := func(user string, sharing bool) string {
		var out []string
		for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser(user), history.ChangesOf{Sharing: sharing}, 10)) {
			out = append(out, e.Msg+" "+strings.Join(e.Files, ","))
		}
		return strings.Join(out, " | ")
	}
	for _, sharing := range []bool{false, true} {
		got := msgs("bob", sharing)
		if !strings.Contains(got, "Rename main/y to main/y2") || !strings.Contains(got, "Rename main/x to main/x2") || strings.Contains(got, "Re-point") {
			t.Errorf("bob's Changes (sharing %v): %q", sharing, got)
		}
	}
	if got := msgs("alice", false); !strings.Contains(got, "Re-point the links to a moved page ~/alice/home/links.md") {
		t.Errorf("alice's Changes: %q", got)
	}
}

// A main space narrowed to @dev: alice's rename re-points no link in the
// personal space of erin (outside the main space), nor in a removed
// user's leftover folder, nor in a task of erin's; it does in carol's.
func TestANarrowedMainSpaceKeepsOutsidersLinks(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "main", "members = @dev:writes\n")
	files := placeLinks(t, cn, "/main/x", "~erin", "~carol", "~ghost", "far")
	ph := sharedtest.HoldPages(t, cn)
	newTestTask(t, ph, cn, "erin", "See [[/main/x]]", true)
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("alice"), "main/x", "main/x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowedTo(t, cn, files, "/main/x2"); !slices.Equal(got, []string{"~carol"}) {
		t.Errorf("followed in %q: ~carol alone", got)
	}
	for _, f := range moveTaskFilesOf(t, cn, cn.TaskFiles.EveryOwner()) {
		if strings.Contains(accesstest.File(t, cn.Access, f.Path), "[[/main/x2]]") {
			t.Errorf("task file %s re-pointed", f.Path)
		}
	}
}

// alice (in dev and ops) renames two main-space pages: y is linked from a
// dev page and her own, x from those and an ops page too. Her commit
// holds the move alone, and every link is re-pointed in Zonewiki's
// commits, one per place, though she writes them all: so carol (dev, not
// ops) is told the same of both renames, by undo and by Changes in
// sharing mode, and nothing of the ops page.
func TestAMoversCommitHoldsOnlyTheLinksWhereThePageWent(t *testing.T) {
	t.Parallel()
	cn, files := gitMoveWiki(t, "~alice")
	dev := filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "links.md"))
	ops := filepath.Join(cn.Cfg.Data, layouttest.Space("ops", "links.md"))
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, dev), plaintest.TextPtr("See [[/main/y]] and [[/main/x]].\n"))
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, ops), plaintest.TextPtr("See [[/main/x]].\n"))
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, files["~alice"]), plaintest.TextPtr("See [[/main/y]] and [[/main/x]].\n"))
	if storetest.KeptWhole() {
		accesstest.Land(t, cn.Access, "alice", "More links", map[string]string{accesstest.Rel(cn.Access, dev): "See [[/main/y]] and [[/main/x]].\n", accesstest.Rel(cn.Access, ops): "See [[/main/x]].\n", accesstest.Rel(cn.Access, files["~alice"]): "See [[/main/y]] and [[/main/x]].\n"})
	} else {
		for _, p := range []string{dev, ops, files["~alice"]} { // a commit per space
			storetest.Commit(t, cn.Store, "alice", "More links", p)
		}
	}
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	var said []string
	ph := sharedtest.HoldPages(t, cn)
	for _, s := range []string{"main/y", "main/x"} {
		if _, _, err := cn.RenamePageOp(ph, alice, s, s+"2", "", ""); err != nil {
			t.Fatal(err)
		}
		sha, got := movesCommitOf(t, cn, "alice", "main")
		if !slices.Equal(got, []string{s + ".md", s + "2.md"}) {
			t.Errorf("alice's rename of %s holds %q", s, got)
		}
		said = append(said, strings.ReplaceAll(cn.CheckUndo(carol, undoVersionsAt(t, sha[:min(7, len(sha))]+"@main")).Error(), sha[:min(7, len(sha))], "SHA"))
	}
	if said[0] != said[1] {
		t.Errorf("carol's undo of alice's rename says %q (dev's link) and %q (ops's too)", said[0], said[1])
	}
	if n := movesRepoints(t, cn); n != 5 {
		t.Errorf("y's links and x's, a commit per place: %d of Zonewiki's, not 2 and 3", n)
	}
	var got []string
	for _, e := range plaintest.Must(cn.WikiChanges(carol, history.ChangesOf{Sharing: true}, 20)) {
		got = append(got, e.Msg)
	}
	if j := strings.Join(got, " | "); !strings.Contains(j, "Rename main/y to main/y2") || !strings.Contains(j, "Rename main/x to main/x2") || strings.Count(j, "Re-point") != 2 {
		t.Errorf("carol's sharing-mode Changes: %q", j)
	}
}

// What does go into the mover's commit: the links beside the page where
// it went that they write, for a rename, a folder move and an append
// alike (the note's going is a commit of hers too, in her personal
// space's own repository; on the SQLite store, one history, the same
// one); the links in her personal space and in dev are Zonewiki's.
func TestAMoversCommitHoldsTheLinksBesideThePage(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	note, err := cn.CreateQuicknote(ph, alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	movesPage(t, cn, "main/f/p.md")
	links := "See [[/main/x]], [[/main/f/p]] and [[/" + note + "]].\n"
	for _, rel := range []string{"main/links.md", "main/f/p.md", layouttest.Own("alice", "links.md"), layouttest.Space("dev", "links.md")} {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(path), 0o777)
		if rel != "main/f/p.md" {
			accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, path), plaintest.TextPtr(links))
		}
		if !storetest.KeptWhole() {
			storetest.Commit(t, cn.Store, "alice", "More links", path) // a commit per space
		}
	}
	notePath, _ := cn.WikiRel(cn.SafePath(note))
	if storetest.KeptWhole() {
		notePath = note + ".md" // no path on disk for SafePath to give
	}
	steps := []struct {
		name string
		do   func() error
		want []string
		home []string // in her personal space's repository, where it has one (nil: nothing)
	}{
		{"rename", func() error { _, _, err := cn.RenamePageOp(ph, alice, "main/x", "main/x2", "", ""); return err },
			[]string{"main/links.md", "main/x.md", "main/x2.md"}, nil},
		{"folder move", func() error { _, _, _, err := cn.MoveFolderOp(ph, alice, "main/f", "main/g", "", ""); return err },
			[]string{"main/f/p.md", "main/g/p.md", "main/links.md"}, nil},
		{"append", func() error {
			_, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/y", "Idea", "", appendYesTo(cn, alice, note, "main/y", "Idea"))
			return err
		},
			[]string{"main/links.md", "main/y.md"}, []string{notePath}},
	}
	for i, s := range steps {
		if storetest.KeptWhole() {
			s.want, s.home = append(s.want, s.home...), nil
		}
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		_, got := movesCommitOf(t, cn, "alice", "main")
		want := slices.Sorted(slices.Values(s.want))
		if !slices.Equal(got, want) {
			t.Errorf("alice's %s holds %q, not %q", s.name, got, want)
		}
		if s.home != nil {
			if _, got := movesCommitOf(t, cn, "alice", layouttest.Own("alice")); !slices.Equal(got, s.home) {
				t.Errorf("alice's %s holds %q in her space, not %q", s.name, got, s.home)
			}
		}
		if n := movesRepoints(t, cn); n != 2*(i+1) {
			t.Errorf("after alice's %s, %d Re-point commits of Zonewiki's, not 2 more than before", s.name, n)
		}
	}
}

// A page or a task file whose links can't be re-pointed (a folder that
// can't be written, a task file that can't be read) is told to bob only in
// a place he sees, his own personal space, never in alice's, where being
// told would say that a page or a task of hers linked: for a rename, a
// folder move and an append alike, as for nothing failing at all.
func TestALinkThatCantBeRepointedIsToldOnlyWhereTheMoverSees(t *testing.T) {
	storeOnDiskOnly(t, "a folder made read-only on disk")
	t.Parallel()
	type door struct {
		name string
		do   func(ph shared.PagesHeld, cn *Content, note string) error
	}
	bob := access.AsUser("bob")
	doors := []door{
		{"rename", func(ph shared.PagesHeld, cn *Content, _ string) error {
			_, _, err := cn.RenamePageOp(ph, bob, "main/x", "main/x2", "", "")
			return err
		}},
		{"folder move", func(ph shared.PagesHeld, cn *Content, _ string) error {
			_, _, _, err := cn.MoveFolderOp(ph, bob, "main/f", "main/g", "", "")
			return err
		}},
		{"append", func(ph shared.PagesHeld, cn *Content, note string) error {
			_, _, _, err := cn.AppendQuicknote(ph, bob, note, "main/y", "Idea", "", appendYesTo(cn, bob, note, "main/y", "Idea"))
			return err
		}},
	}
	for _, kind := range []string{"page", "task"} {
		if kind == "page" && !modetest.FolderModeHolds(t) {
			t.Log("pages not tried: this process writes into a read-only folder")
			continue
		}
		for _, d := range doors {
			said := map[string]string{}
			for _, where := range []string{"", "~alice", "~bob"} {
				cn, _ := gitMoveWiki(t)
				storetest.GitOn(t, cn.Store, "~/alice/home", "~/bob/home") // committed by hand below
				ph := sharedtest.HoldPages(t, cn)
				note, err := cn.CreateQuicknote(ph, bob, "idea", nil, "")
				if err != nil {
					t.Fatal(err)
				}
				movesPage(t, cn, "main/f/p.md")
				newTestTask(t, ph, cn, "bob", "See [[/main/x]], [[/main/f/p]] and [[/"+note+"]]", true)
				var locked string
				commit := []string{filepath.Join(cn.Cfg.Data, "main", "f", "p.md")}
				if where != "" {
					dir := filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Addressed(where)))
					switch kind {
					case "page":
						locked = filepath.Join(dir, "sub")
						_ = os.MkdirAll(locked, 0o777)
						commit = append(commit, filepath.Join(locked, "links.md"))
						accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, filepath.Join(locked, "links.md")), plaintest.TextPtr("See [[/main/x]], [[/main/f/p]] and [[/"+note+"]].\n"))
					case "task":
						tasks := filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.TasksFile(layouttest.Addressed(where))))
						commit = append(commit, tasks)
						_ = os.MkdirAll(filepath.Dir(tasks), 0o777)
						if err := os.WriteFile(tasks, []byte("{not json"), 0o666); err != nil {
							t.Fatal(err)
						}
					}
				}
				for _, p := range commit { // a commit per space
					storetest.Commit(t, cn.Store, "alice", "More", p)
				}
				if locked != "" {
					if err := os.Chmod(locked, 0o555); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
				}
				said[where] = fmt.Sprint(d.do(ph, cn, note))
				old := map[string]string{"rename": "[[/main/x]]", "folder move": "[[/main/f/p]]", "append": "[[/" + note + "]]"}[d.name]
				var tasks string
				_ = filepath.WalkDir(filepath.Join(cn.Cfg.Data, layouttest.Tasks(layouttest.Own("bob"))), func(p string, e fs.DirEntry, err error) error {
					if err == nil && e.Name() == "tasks.json" {
						tasks += accesstest.File(t, cn.Access, p)
					}
					return nil
				})
				if where != "~bob" && (!strings.Contains(tasks, "See [[") || strings.Contains(tasks, old)) {
					t.Errorf("%s, a %s failing in %q: bob's own task kept its link", d.name, kind, where)
				}
			}
			if said[""] != "<nil>" || said["~alice"] != "<nil>" {
				t.Errorf("%s, a %s: bob is told %q where nothing fails, %q where alice's fails", d.name, kind, said[""], said["~alice"])
			}
			if !strings.Contains(said["~bob"], "not every link to it could be re-pointed") {
				t.Errorf("%s, a %s: bob is told of his own: %q", d.name, kind, said["~bob"])
			}
		}
	}
}

// A page that moves to another space shows the lists it showed where
// every reader of its new place sees them: its embeds' plain names that
// named a list of the space it leaves become that list's address (dev/todo
// in alice's own space, main/todo in dev); a name no list had, an address
// with its space, a link and code stay. Moved where some readers don't see
// the space it left (dev's page and alice's own into the main space), a
// plain name stays plain: Zonewiki writes no space's name, nor its list's,
// on a page read by people outside it. One page's move, a folder's and
// one out of a personal space alike.
func TestAMovedPageKeepsItsLists(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "todo", false)
	mustList(t, ph, cn, "alice", "jam", true)
	for _, name := range []string{"todo", "board"} {
		if _, err := cn.CreateListOp(ph, alice, name, false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	}
	plan := "# Plan\n\n[[tasks: list=todo]] [[tasks: list=Board view=open]] [[tasks: list=gone]] [[tasks: list=main/todo]]\n\n" +
		"[go](/tasks?list=todo) `[[tasks: list=todo]]`\n"
	moveWriteFiles(t, cn, "Pages", layouttest.Space("dev", "plan.md"), plan, layouttest.Space("dev", "out.md"), plan, "main/notes/a.md", "# A\n\n[[tasks: list=todo]]\n",
		layouttest.Own("alice", "mine.md"), "# Mine\n\n[[tasks: list=jam]] [[tasks: list=todo]]\n")
	for _, m := range [][2]string{{layouttest.Space("dev", "plan"), layouttest.Own("alice", "plan")}, {layouttest.Space("dev", "out"), "main/out"}, {layouttest.Own("alice", "mine"), "main/mine"}} {
		if _, _, err := cn.RenamePageOp(ph, alice, m[0], m[1], "", yesTo(cn, alice, m[0], m[1])); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := cn.MoveFolderOp(ph, alice, "main/notes", layouttest.Space("dev", "notes"), "", folderYes(cn, alice, "main/notes", layouttest.Space("dev", "notes"))); err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]string{
		layouttest.Own("alice", "plan.md"): "# Plan\n\n[[tasks: list=dev/todo]] [[tasks: list=dev/board view=open]] [[tasks: list=gone]] [[tasks: list=main/todo]]\n\n" +
			"[go](/tasks?list=todo) `[[tasks: list=todo]]`\n",
		"main/out.md":                         plan,
		"main/mine.md":                        "# Mine\n\n[[tasks: list=jam]] [[tasks: list=todo]]\n",
		layouttest.Space("dev", "notes/a.md"): "# A\n\n[[tasks: list=main/todo]]\n",
	} {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, slug)); got != want {
			t.Errorf("%s reads:\n%s", slug, got)
		}
	}
}

// A note's text appended to a page of another space keeps its lists as a
// moved page does: its plain jam, alice's own list, stays plain in the
// main space's page, which others read (private/jam would show each reader
// a list of their own).
func TestAnAppendedNoteKeepsItsLists(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "jam", true)
	content := "[[tasks: list=jam]] [[tasks: list=gone]]\n"
	note, err := cn.CreateQuicknote(ph, alice, "Idea", &content, "")
	if err != nil {
		t.Fatal(err)
	}
	moveWriteFiles(t, cn, "Page", "main/pantry.md", "# Pantry\n")
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/pantry", "Jam", "", appendYesTo(cn, alice, note, "main/pantry", "Jam")); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "pantry.md")); !strings.Contains(got, "[[tasks: list=jam]] [[tasks: list=gone]]") {
		t.Errorf("the page reads:\n%s", got)
	}
}

// A moved page and an appended note keep their lists through the registry
// of kinds New hands the pages (Kinds: the tasks' two, [[tasks: …]] then
// [[task:…]]): movedText and AppendAsked ask the kinds for the text, each
// with the page's old and new slug (a moved page with the move's pages and
// whether its place follows them), and land what they give; a page that
// stays isn't asked. With the tasks' kinds back, the moved page's plain
// list name becomes the list's address, as TestAMovedPageKeepsItsLists says.
func TestAMovedPageAndANoteKeepTheirListsThroughTheKinds(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	if got := cn.Kinds.Has("[[tasks: list=todo]] [[task:abcd1234]]"); !slices.Equal(got, []string{"tasks", "task"}) {
		t.Fatalf("New's kinds: %v", got)
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, alice, "todo", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	text := "# Plan\n\n[[tasks: list=todo]] [Plan](/page/dev/plan)\n"
	moveWriteFiles(t, cn, "Pages", layouttest.Space("dev", "plan.md"), text, layouttest.Space("dev", "other.md"), text, "main/pantry.md", "# Pantry\n")
	tasksKinds := cn.Kinds
	rec := &kindsRecorder{}
	cn.Kinds = embeds.Of(rec)
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Space("dev", "plan"), layouttest.Own("alice", "plan"), "", yesTo(cn, alice, layouttest.Space("dev", "plan"), layouttest.Own("alice", "plan"))); err != nil {
		t.Fatal(err)
	}
	content := "[[tasks: list=jam]]\n"
	note, err := cn.CreateQuicknote(ph, alice, "Idea", &content, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/pantry", "Jam", "", appendYesTo(cn, alice, note, "main/pantry", "Jam")); err != nil {
		t.Fatal(err)
	}
	want := []embeds.Move{{Slug: layouttest.Space("dev", "plan"), NewSlug: layouttest.Own("alice", "plan"), Moves: map[string]string{layouttest.Space("dev", "plan"): layouttest.Own("alice", "plan")}, Follows: true},
		{Slug: note, NewSlug: "main/pantry"}, // the note's move to another space, its question weighing the section as written
		{Slug: note, NewSlug: "main/pantry"}} // and the section written
	if !reflect.DeepEqual(rec.moves, want) {
		t.Errorf("the kinds were asked for %+v, want %+v", rec.moves, want)
	}
	for slug, want := range map[string]string{layouttest.Own("alice", "plan.md"): "[[tasks: list=todo]] [Plan](/page/~/alice/home/plan)" + kindsRecorderMark,
		"main/pantry.md": "[[tasks: list=jam]]" + kindsRecorderMark} {
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, slug)); !strings.Contains(got, want) {
			t.Errorf("%s reads:\n%s", slug, got)
		}
	}
	cn.Kinds = tasksKinds
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Space("dev", "other"), layouttest.Own("alice", "other"), "", yesTo(cn, alice, layouttest.Space("dev", "other"), layouttest.Own("alice", "other"))); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Own("alice", "other.md"))); !strings.Contains(got, "[[tasks: list=dev/todo]]") || strings.Contains(got, kindsRecorderMark) {
		t.Errorf("moved with the tasks' kinds, the page reads:\n%s", got)
	}
}

// kindsRecorder: a kind of embed for TestAMovedPageAndANoteKeepTheirListsThroughTheKinds
// that records each move it is asked to rewrite a text for, and marks the
// text it gives back (kindsRecorderMark).
type kindsRecorder struct{ moves []embeds.Move }

const kindsRecorderMark = "<!-- rewritten by the kinds -->"

func (*kindsRecorder) Name() string { return "recorded" }
func (*kindsRecorder) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`\[\[recorded:([^\]]*)\]\]`)
}
func (*kindsRecorder) Refs(string) []embeds.Ref                { return nil }
func (*kindsRecorder) Words(_ embeds.Site, text string) string { return text }
func (*kindsRecorder) ForReaders() bool                        { return false }
func (*kindsRecorder) Inline() bool                            { return false }
func (k *kindsRecorder) Rewrite(text string, m embeds.Move) string {
	k.moves = append(k.moves, m)
	return strings.TrimRight(text, "\n") + kindsRecorderMark + "\n"
}

// The helpers of the wiki's other test files the moved tests call, copied
// with a *Content: opsWiki and gitOpsWiki (spaceops_test.go), taskFilesOf
// (unlistedlists_test.go), writeWikiFiles (wikifiles_test.go).

// moveGitOpsContent: membersWiki (alice in dev and ops, bob in design,
// carol in dev and disabled, dana an admin in no group, vera a viewer in
// ops) with frank, an editor in no group, and the space garden that alice
// owns and bob writes in, with a page; with git, garden's page committed.
func moveGitOpsContent(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := membersWiki(t)
	cn.Settings().Users["frank"] = &people.User{Name: "frank"}
	accesstest.WriteSpace(t, cn.Access, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	cn.Cfg.Caps.History = true
	if storetest.KeptWhole() {
		accesstest.Land(t, cn.Access, "alice", "Save", map[string]string{layouttest.Space("garden", "beds.md"): "# P\n"})
		return cn
	}
	storetest.GitOn(t, cn.Store, "garden")
	movesPage(t, cn, layouttest.Space("garden", "beds.md"))
	storetest.Commit(t, cn.Store, "alice", "Save", filepath.Join(cn.Cfg.Data, layouttest.Space("garden", "beds.md")))
	return cn
}

// moveTaskFilesOf: TaskFiles.Files of owners, every folder listed.
func moveTaskFilesOf(t *testing.T, cn *Content, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := cn.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// moveWriteFiles writes each path's text (path, text, path, text …) into
// the wiki, and commits them when message is given.
func moveWriteFiles(t *testing.T, cn *Content, message string, files ...string) {
	t.Helper()
	if message != "" && storetest.KeptWhole() { // landed through the store, which can't commit files on disk
		texts := map[string]string{}
		for i := 0; i+1 < len(files); i += 2 {
			texts[files[i]] = files[i+1]
		}
		accesstest.Land(t, cn.Access, "", message, texts)
		return
	}
	var paths []string
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, p), plaintest.TextPtr(files[i+1]))
		paths = append(paths, p)
	}
	for _, p := range paths { // a commit per page: the pages may lie in several spaces, each its repository
		if message == "" {
			break
		}
		storetest.Commit(t, cn.Store, "", message, p)
	}
}

// movesLast: the newest version of rel, a file of cn's wiki, as its
// store's history lists it.
func movesLast(t *testing.T, cn *Content, rel string) history.GitEntry {
	t.Helper()
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), 1)
	if err != nil || len(log) == 0 {
		t.Fatalf("%s's history: %v, %d versions", rel, err, len(log))
	}
	return log[0]
}

// movesNewest: the newest change of cn's wiki as user's Changes list it
// (its files those user sees), from the store's history.
func movesNewest(t *testing.T, cn *Content, user string) history.LogEntry {
	t.Helper()
	entries, err := cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 1)
	if err != nil || len(entries) == 0 {
		t.Fatalf("%s's newest change: %v, %d listed", user, err, len(entries))
	}
	return entries[0]
}

// movesCommitOf: the newest version user made in the store key, and its
// files (sorted, wiki rels): git's show of it in key's repository, or
// the store's history as user's Changes list it.
func movesCommitOf(t *testing.T, cn *Content, user, key string) (string, []string) {
	t.Helper()
	if !storetest.KeptWhole() {
		sha := strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "log", "-1", "--author="+user, "--format=%H").Stdout)
		var got []string
		for _, f := range strings.Fields(storetest.GitIn(t, cn.Store, key, "show", "--no-renames", "--name-only", "--format=", sha).Stdout) {
			got = append(got, key+"/"+f)
		}
		slices.Sort(got)
		return sha, got
	}
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 20)) {
		if e.Author == user {
			return string(e.Sha.ID), slices.Sorted(slices.Values(e.Files))
		}
	}
	t.Fatalf("no version of %s's", user)
	return "", nil
}

// movesRepoints: how many versions are Zonewiki's re-pointing of links
// (in the stores' history, as alice's Changes list them: Zonewiki's, or
// no user's where the store names no author).
func movesRepoints(t *testing.T, cn *Content) int {
	t.Helper()
	count := 0
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 100)) {
		if (e.Author == "" || e.Author == "Zonewiki") && strings.HasPrefix(e.Msg, "Re-point") {
			count++
		}
	}
	return count
}

// movesPage: a page "# P" at rel in cn's wiki, put there by hand
// (accesstest.ByHand: on disk, or through the SQLite store's own handle).
func movesPage(t *testing.T, cn *Content, rel string) {
	t.Helper()
	accesstest.ByHand(t, cn.Access, rel, plaintest.TextPtr("# P\n"))
}

// movesWiki: moveWiki, its pages x put by hand in the wiki's store too
// where that isn't the files on disk (the SQLite store).
func movesWiki(t *testing.T) *Content {
	t.Helper()
	cn := moveWiki(t)
	if storetest.KeptWhole() {
		for _, f := range []string{"main/", "~/alice/home/", "dev/", "ops/", "far/", "owned/",
			"written/", "twin/", "nobody/"} {
			movesPage(t, cn, f+"x.md")
		}
	}
	return cn
}
