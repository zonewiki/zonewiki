package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
)

// moveLandingFile: the file rel of cn's wiki as it is ("" where it isn't
// there).
func moveLandingFile(cn *Content, rel string) string {
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(b)
}

// moveLandingPage: movePage of the page slug to newSlug by alice, then
// done once the move may be made.
func moveLandingPage(cn *Content, slug, newSlug string, then func()) error {
	from := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))
	to := filepath.Join(cn.Cfg.Data, filepath.FromSlash(newSlug+".md"))
	_, err := cn.movePage(access.AsUser("alice"), from, to, slug, newSlug, "Move", func() error { then(); return nil })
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
	if err := cn.GitCommit("alice", "Big", cn.Cfg.Data); err != nil {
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
