package content

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// moveLandingFile: the file rel of cn's wiki as it is ("" where it isn't
// there).
func moveLandingFile(cn *Content, rel string) string {
	if store.OpenStore != nil {
		return storePage(cn, rel)
	}
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(b)
}

// moveLandingPage: movePage of the page slug to newSlug by alice, then
// done once the move may be made.
func moveLandingPage(cn *Content, slug, newSlug string, then func()) error {
	return moveLandingPageAs(cn, "alice", slug, newSlug, then)
}

// moveLandingPageAs: moveLandingPage by user.
func moveLandingPageAs(cn *Content, user, slug, newSlug string, then func()) error {
	from := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))
	to := filepath.Join(cn.Cfg.Data, filepath.FromSlash(newSlug+".md"))
	_, err := cn.movePage(access.AsUser(user), from, to, slug, newSlug, "Move", func() error { then(); return nil })
	return err
}

// A page made by hand where a page moves to, after the move's checks, is
// not written over: the move is refused, both pages as they were.
func TestAMovesDestinationMadeMeanwhileIsNotOverwritten(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "x.md", []byte("# X\n"))
	err := moveLandingPage(cn, "x", "y", func() { putFile(t, cn, "y.md", []byte("by hand\n")) })
	if err == nil || moveLandingFile(cn, "y.md") != "by hand\n" || moveLandingFile(cn, "x.md") != "# X\n" {
		t.Errorf("moved onto a page made meanwhile: %v; y %q, x %q", err, moveLandingFile(cn, "y.md"), moveLandingFile(cn, "x.md"))
	}
}

// A file that comes where a copy goes after the move planned it stops
// the move, nothing moved, that file as it came: the page would show it
// in place of its own.
func TestAFileThatComesWhereACopyGoesAfterThePlanStopsTheMove(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	err := moveLandingPage(cn, "x", "spaces/dev/x2", func() { putFile(t, cn, "spaces/dev/_assets/a.png", []byte("bob's")) })
	if err == nil || moveLandingFile(cn, "spaces/dev/_assets/a.png") != "bob's" || moveLandingFile(cn, "x.md") == "" || moveLandingFile(cn, "spaces/dev/x2.md") != "" {
		t.Errorf("moved past a file that came where its copy goes: %v; the file %q", err, moveLandingFile(cn, "spaces/dev/_assets/a.png"))
	}
}

// An upload a moved page takes along that can't be opened when it is
// copied is no "nothing to copy": the move is refused, nothing moved.
func TestAnUploadThatCantBeOpenedStopsTheMove(t *testing.T) {
	storeOnDiskOnly(t, "an upload its mode makes unreadable")
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	src := filepath.Join(cn.Cfg.Data, "_assets", "a.png")
	t.Cleanup(func() { _ = os.Chmod(src, 0o644) })
	err := moveLandingPage(cn, "x", "spaces/dev/x2", func() { _ = os.Chmod(src, 0) })
	if err == nil || moveLandingFile(cn, "x.md") == "" || moveLandingFile(cn, "spaces/dev/x2.md") != "" {
		t.Errorf("moved with an upload it couldn't copy: %v", err)
	}
	if _, serr := os.Lstat(filepath.Join(cn.Cfg.Data, "spaces/dev/_assets/a.png")); serr == nil {
		t.Error("a copy is left")
	}
}

// A folder's move where one page goes where another of the move is (a
// chain: a/b/b/x to a/b/x, a/b/x to a/x) is refused whole as a page
// there already, every page as it was: never one written over by the
// other.
func TestAFolderMoveOntoItsOwnPageIsRefusedWhole(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "a/b/x.md", []byte("# X\n"))
	putFile(t, cn, "a/b/b/x.md", []byte("# BX\n"))
	storeMirror(t, cn, "a/b/x.md", "a/b/b/x.md")
	_, _, err := cn.MoveFolder(access.AsUser("alice"), "a/b", "a", "Move", nil)
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedExists {
		t.Errorf("a chain: %v", err)
	}
	if moveLandingFile(cn, "a/b/x.md") != "# X\n" || moveLandingFile(cn, "a/b/b/x.md") != "# BX\n" || moveLandingFile(cn, "a/x.md") != "" {
		t.Errorf("after a refused chain: a/b/x %q, a/b/b/x %q", moveLandingFile(cn, "a/b/x.md"), moveLandingFile(cn, "a/b/b/x.md"))
	}
}

// The copies a move makes ask for room as every add does: a wiki that
// has no room for them refuses the move, nothing moved.
func TestAMovesCopiesAskForRoom(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	putFile(t, cn, "_assets/big.bin", make([]byte, 4096))
	putFile(t, cn, "x.md", []byte("# X\n\n[b](/_assets/big.bin)\n"))
	if err := storeCommit(t, cn, "alice", "Big", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	freshUsage(t, cn)
	s := *cn.Settings()
	s.StorageMax = usedKnown(t, cn, true) + 100
	cn.Current.Store(&s)
	err := moveLandingPage(cn, "x", "spaces/dev/x2", func() {})
	if err == nil || moveLandingFile(cn, "x.md") == "" || moveLandingFile(cn, "spaces/dev/_assets/big.bin") != "" {
		t.Errorf("copies past the room: %v", err)
	}
}

// The task files whose links a move re-points beside where the page went
// are in the mover's own commit with the page, nothing left uncommitted;
// those of a place the mover doesn't write in a commit of Zonewiki's.
func TestAMovesTaskLinksLandInTheMoversCommit(t *testing.T) {
	storeOnDiskOnly(t, "the commit read with git show")
	cn, _ := gitMoveWiki(t)
	newTestTask(t, cn, "alice", "See [[x]]", false)
	newTestTask(t, cn, "alice", "Mine, see [[x]]", true)
	if err := moveLandingPage(cn, "x", "x2", func() {}); err != nil {
		t.Fatal(err)
	}
	files := func(rev string) string { return gitOf(t, cn, "show", "--format=%s", "--name-only", rev) }
	if got := files("HEAD~1"); !strings.HasPrefix(got, "Move\n") || !strings.Contains(got, "_tasks/lists/team/tasks.json") || strings.Contains(got, "spaces/~/alice") {
		t.Errorf("the mover's commit: %s", got)
	}
	if got := files("HEAD"); !strings.HasPrefix(got, "Re-point links to x2\n") || !strings.Contains(got, "spaces/~/alice/_tasks/lists/own/tasks.json") {
		t.Errorf("Zonewiki's commit: %s", got)
	}
	if !strings.Contains(moveLandingFile(cn, "_tasks/lists/team/tasks.json"), "[[x2]]") || !strings.Contains(moveLandingFile(cn, "spaces/~/alice/_tasks/lists/own/tasks.json"), "[[x2]]") {
		t.Error("a task's link isn't re-pointed")
	}
	if st := gitOf(t, cn, "status", "--porcelain"); strings.TrimSpace(st) != "" {
		t.Errorf("left uncommitted: %s", st)
	}
}

// moveLandingDevTask: a dev list of alice's with a task linking the page
// spaces/dev/x, and a task "Other" in the main space's team list, all
// committed; the team list's open file.
func moveLandingDevTask(t *testing.T, cn *Content) string {
	t.Helper()
	ref, err := cn.CreateListOp(access.AsUser("alice"), "devboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "See [[spaces/dev/x]]")
	data.Set("list", ref)
	if _, err := cn.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, cn, "alice", "Other", false)
	return filepath.Join(cn.Cfg.Data, "_tasks/lists/team/tasks.json")
}

// A move within dev re-points dev's task links in the mover's commit, and
// that commit holds no other place's task files: the main space's closed
// task of a past month, waiting to be filed, stays where it is, and bob,
// outside dev, is told of nothing.
func TestAMovesCommitHoldsNoOtherPlacesTaskFiles(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	team := moveLandingDevTask(t, cn)
	raw := storeFile(t, cn, team)
	var tasks []map[string]any
	if err := json.Unmarshal([]byte(raw), &tasks); err != nil {
		t.Fatal(err)
	}
	keep, shut := []map[string]any{}, []map[string]any{}
	for _, x := range tasks {
		if x["title"] == "Other" {
			x["closed_at"] = "2025-01-15T10:00:00"
			shut = append(shut, x)
		} else {
			keep = append(keep, x)
		}
	}
	for f, v := range map[string]any{team: keep, filepath.Join(filepath.Dir(team), "closed.json"): shut} {
		b, _ := json.MarshalIndent(v, "", "  ")
		storeByHandAt(t, cn, f, string(b)+"\n")
	}
	if err := storeCommit(t, cn, "carol", "Hand edit", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	before := pastContentChangesSay(cn, "bob")
	if err := moveLandingPage(cn, "spaces/dev/x", "spaces/dev/x9", func() {}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(storeHeadFiles(t, cn), "\n"); strings.Contains(got, "_tasks/lists/team/") || !strings.Contains(got, "spaces/dev/_tasks/") {
		t.Errorf("the mover's version:\n%s", got)
	}
	if store.OpenStore == nil {
		if got := gitOf(t, cn, "show", "--format=%s", "--name-only", "HEAD"); strings.Contains(got, "_tasks/lists/team/") || !strings.Contains(got, "spaces/dev/_tasks/") {
			t.Errorf("the mover's commit:\n%s", got)
		}
	}
	if after := pastContentChangesSay(cn, "bob"); after != before {
		t.Errorf("bob, outside dev, is told:\n%s", strings.TrimPrefix(after, before))
	}
	if !strings.Contains(moveLandingDevList(t, cn), "[[spaces/dev/x9]]") {
		t.Error("dev's task link isn't re-pointed")
	}
}

// moveLandingDevList: the text of dev's task files (its lists' open
// files), joined.
func moveLandingDevList(t *testing.T, cn *Content) string {
	t.Helper()
	files := x2Glob(t, cn, filepath.Join(cn.Cfg.Data, "spaces/dev/_tasks/lists/*/tasks.json"))
	var out string
	for _, f := range files {
		out += moveLandingFile(cn, strings.TrimPrefix(f, cn.Cfg.Data+"/"))
	}
	return out
}

// A task file of another place that can't be read doesn't keep a move's
// own task links from being re-pointed: the mover's read is of the
// places where the pages went alone (the bad file's own links left,
// said). One of those that can't be read leaves their links, said
// (never read as "no tasks").
func TestAMovesTaskLinksAreRepointedPastAnotherPlacesBadFile(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	team := moveLandingDevTask(t, cn)
	storeByHandAt(t, cn, team, "{not json\n")
	if err := storeCommit(t, cn, "carol", "Break", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	// The bad file's own links can't be looked at: said (linkErrors), the
	// move made.
	if err := moveLandingPage(cn, "spaces/dev/x", "spaces/dev/x9", func() {}); moveLandingFile(cn, "spaces/dev/x9.md") == "" || (err != nil && !strings.Contains(err.Error(), "re-pointed")) {
		t.Fatalf("moved past another place's bad file: %v", err)
	}
	if got := moveLandingDevList(t, cn); !strings.Contains(got, "[[spaces/dev/x9]]") {
		t.Errorf("dev's task link isn't re-pointed: %s", got)
	}
	if moveLandingFile(cn, "_tasks/lists/team/tasks.json") != "{not json\n" {
		t.Error("the bad file is changed")
	}
	devs := x2Glob(t, cn, filepath.Join(cn.Cfg.Data, "spaces/dev/_tasks/lists/*/tasks.json"))
	if len(devs) != 1 {
		t.Fatalf("dev's files: %v", devs)
	}
	storeByHandAt(t, cn, devs[0], "{not json\n")
	if err := storeCommit(t, cn, "carol", "Break dev", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if err := moveLandingPage(cn, "spaces/dev/x9", "spaces/dev/x8", func() {}); err == nil || moveLandingFile(cn, "spaces/dev/x8.md") == "" {
		t.Errorf("a bad file where the pages went: %v, page moved %v", err, moveLandingFile(cn, "spaces/dev/x8.md") != "")
	}
	if got := moveLandingFile(cn, strings.TrimPrefix(devs[0], cn.Cfg.Data+"/")); got != "{not json\n" {
		t.Errorf("dev's bad file: %q", got)
	}
}

// A folder's move onto a page there already that links to a moved page
// is refused, both pages as they were: the destination is expected
// absent.
func TestAMoveOntoALinkingPageLosesNothing(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"# X\n", "# X\n\n[[a/y]]\n"} {
		cn := moveWiki(t)
		putFile(t, cn, "a/x.md", []byte(text))
		putFile(t, cn, "a/y.md", []byte("# Y\n"))
		putFile(t, cn, "b/x.md", []byte("# BX\n\nsee [[a/x]]\n"))
		storeMirror(t, cn, "a/x.md", "a/y.md", "b/x.md")
		_, _, err := cn.MoveFolder(access.AsUser("alice"), "a", "b", "Move", nil)
		if err == nil || moveLandingFile(cn, "b/x.md") != "# BX\n\nsee [[a/x]]\n" || moveLandingFile(cn, "a/x.md") != text {
			t.Errorf("%q: %v; b/x %q a/x %q", text, err, moveLandingFile(cn, "b/x.md"), moveLandingFile(cn, "a/x.md"))
		}
	}
}

// A hand edit of a linking page in another place (alice's personal
// space), made after the move read it, is not written over: that place's
// landing is refused by its Expect, the move made and committed in the
// mover's place. The mover is told "in part" (links left) only where
// they see the place: alice is, bob, who doesn't see it, is told nothing.
func TestAHandEditInAnotherPlaceAfterTheMovesReadIsKept(t *testing.T) {
	t.Parallel()
	for _, mover := range []string{"alice", "bob"} {
		cn, files := gitMoveWiki(t, "~alice")
		const hand = "by hand [[x]]\n"
		err := moveLandingPageAs(cn, mover, "x", "x2", func() {
			storeByHandAt(t, cn, files["~alice"], hand)
		})
		if got := storeFile(t, cn, files["~alice"]); got != hand {
			t.Errorf("%s's move wrote over the hand edit: %q", mover, got)
		}
		l := (*LinksLeft)(nil)
		if told := errors.As(err, &l); told != (mover == "alice") || err != nil && !told {
			t.Errorf("%s is told: %v", mover, err)
		}
		if e := movesLast(t, cn, "x2.md"); e.Author != mover || !strings.HasPrefix(e.Msg, "Move") || e.Sha != storeHead(t, cn) {
			t.Errorf("%s's move isn't the last version: %s %q", mover, e.Author, e.Msg)
		}
		if store.OpenStore == nil {
			if got := gitOf(t, cn, "log", "-1", "--format=%an|%s", "--name-only"); !strings.HasPrefix(got, mover+"|Move") || !strings.Contains(got, "x2.md") {
				t.Errorf("%s's move isn't the last commit:\n%s", mover, got)
			}
		}
	}
}

// moveLandingEditOnCommit: the file path put with text by hand once,
// when cn's next commit is made (inside an operation, after its reads),
// its folder made where it isn't there.
func moveLandingEditOnCommit(t *testing.T, cn *Content, path, text string) {
	t.Helper()
	was, done := cn.Committed, false
	cn.Committed = func(c store.Commit) {
		was(c)
		if !done {
			done = true
			storeByHandAt(t, cn, path, text)
		}
	}
}

// A failure in another place, after the mover's own landing, is told
// only to a mover who sees that place, as links left: alice, whose
// private space it is, is told; bob, who doesn't see it, is told
// nothing. A task file there that can't be read is left as it is, the
// place's page re-pointed all the same; a commit there that fails is
// said to be uncommitted.
func TestAnotherPlacesFailureIsToldOnlyWhereSeen(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"unread", "uncommitted"} {
		for _, mover := range []string{"alice", "bob"} {
			t.Run(failure+"/"+mover, func(t *testing.T) {
				if failure == "uncommitted" {
					storeOnDiskOnly(t, "a commit failing after its files were written, which only git writes first")
				}
				cn, files := gitMoveWiki(t, "~alice")
				bad := filepath.Join(cn.TaskFiles.Dir(taskmodel.UserOwner("alice")), "tasks.json")
				if failure == "unread" {
					storeByHandAt(t, cn, bad, "{not json [[x]]\n")
					if err := storeCommit(t, cn, "alice", "Break", cn.Cfg.Data); err != nil {
						t.Fatal(err)
					}
				} else {
					gitHook(t, cn, "commit-msg", `grep -q "^Re-point" "$1" && exit 1`)
				}
				err := moveLandingPageAs(cn, mover, "x", "x2", func() {})
				l := (*LinksLeft)(nil)
				if told := errors.As(err, &l); told != (mover == "alice") || err != nil && !told {
					t.Errorf("%s, %s: told %v", failure, mover, err)
				} else if told && l.uncommitted != (failure == "uncommitted") {
					t.Errorf("%s, %s: said uncommitted %v", failure, mover, l.uncommitted)
				}
				if got := storeFile(t, cn, files["~alice"]); !strings.Contains(got, "[[x2]]") {
					t.Errorf("%s, %s: alice's page isn't re-pointed: %q", failure, mover, got)
				}
				if failure == "unread" && storeFile(t, cn, bad) != "{not json [[x]]\n" {
					t.Errorf("%s: the bad file is changed: %q", mover, storeFile(t, cn, bad))
				}
			})
		}
	}
}

// The links a move re-points in another place's task file land after
// that file's earlier uncommitted change is committed in its writer's
// name: alice's leftover in dev's list is never in Zonewiki's commit.
func TestAMoveRepointsAnotherPlacesTaskFileAfterItsLeftover(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	ref, err := cn.CreateListOp(alice, "devboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	create := func(title string) error {
		data := jsonobj.Obj{}
		data.Set("title", title)
		data.Set("list", ref)
		_, err := cn.CreateTask(alice, data, "Create task")
		return err
	}
	if err := create("See [[x]]"); err != nil {
		t.Fatal(err)
	}
	refuseCommits(t, cn)
	if err := create("Leftover of alice's"); !pagefiles.WrittenAnyway(err) {
		t.Fatalf("alice's refused write: %v", err)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, ".git", "hooks", "pre-commit")); err != nil {
		t.Fatal(err)
	}
	if err := moveLandingPage(cn, "x", "x9", func() {}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(gitOf(t, cn, "log", "--format=%an", "-S", "Leftover of alice")); got != "alice" {
		t.Errorf("alice's leftover committed by %q, want alice alone", got)
	}
	if !strings.Contains(moveLandingDevList(t, cn), "[[x9]]") {
		t.Error("dev's task link isn't re-pointed")
	}
}

// A move's landing that failed with nothing moved is told as such even
// where the move named no page (a failed landing of an empty move, as a
// move of pages its store doesn't hold makes on SQLite): no panic on the
// first of no moves.
func TestAMoveNotWrittenOfNoPagesIsToldNotPanicked(t *testing.T) {
	for _, moves := range []map[string]string{nil, {"a": "b/a", "c": "b/c"}} {
		err := moveNotWritten(moves)
		if !pagefiles.WrittenAnyway(err) && (err == nil || !strings.Contains(err.Error(), "nothing was moved")) {
			t.Errorf("%v: %v", moves, err)
		}
		if len(moves) > 0 && !strings.Contains(err.Error(), "“b/a”") {
			t.Errorf("not told by its first page: %v", err)
		}
	}
}
