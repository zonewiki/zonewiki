package pages

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// A page moved from dev to ops with relative links to two of dev's files,
// one whose name ops has for other bytes: the move's question lists both,
// the second under the name its copy gets (MoveAsk), as the door says it
// (CheckRename's question).
func TestMoveAskCopiesListsTheFilesItCopies(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("a"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "b.png"), []byte("b"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("ops"), "b.png"), []byte("other"))
	from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "x2")
	movesPutFile(t, cn, from+".md", []byte("![a](_assets/a.png) [b](_assets/b.png)\n"))
	movesHistoryOn(t, cn)
	want := "The files it shows are copied to ops: “a.png”, “b.png” as “b-2.png”."
	ask, err := cn.MoveAsk(access.AsUser("alice"), map[string]string{from: to})
	if err != nil || ask == nil || !strings.HasSuffix(ask.Text(), want) {
		t.Fatalf("the question: %v, %v; want it to end %q", ask, err, want)
	}
	_, _, err = cn.CheckRename(access.AsUser("alice"), from, to, "")
	if asked, ok := errors.AsType[*shared.AskError](err); !ok || asked.Text() != ask.Text() {
		t.Errorf("the door's question: %v, want %q", err, ask.Text())
	}
}

// A file uploaded between the question and the yes that the page links
// to: the old yes is refused, asked again naming the file, nothing moved
// and nothing copied; the new yes moves the page and copies it.
func TestMoveAskCopiesAFileUploadedSinceAsksAgain(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "x2")
	movesPutFile(t, cn, from+".md", []byte("![l](_assets/late.png)\n"))
	yes := yesTo(cn, alice, from, to)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "late.png"), []byte("late"))
	movesHistoryOn(t, cn)
	_, _, err := cn.RenamePageOp(ph, alice, from, to, "", yes)
	asked, ok := errors.AsType[*shared.AskError](err)
	if !ok || !strings.Contains(asked.Text(), "copied to ops: “late.png”.") {
		t.Fatalf("the old yes: %v, want the question again, naming late.png", err)
	}
	if !x3PageThere(t, cn, from) || x3PageThere(t, cn, to) {
		t.Errorf("moved on the old yes")
	}
	if _, err := cn.FileStore().Stat(t.Context(), layouttest.Uploads(layouttest.Space("ops"), "late.png")); err == nil {
		t.Errorf("copied on the old yes")
	}
	if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", asked.Digest()); err != nil {
		t.Fatalf("the new yes: %v", err)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), "late.png"))); got != "late" {
		t.Errorf("the copy holds %q", got)
	}
}

// A page moved within dev, with a link to one of dev's files: no copy, no
// question (MoveAsk nil); nor between dev and ops for a file ops has with
// the same bytes, beyond the people's question: it lists no file.
func TestMoveAskCopiesListsNoneWithinASpace(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("a"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("ops"), "a.png"), []byte("a"))
	from := layouttest.Space("dev", "y")
	movesPutFile(t, cn, from+".md", []byte("![a](_assets/a.png)\n"))
	if ask, err := cn.MoveAsk(access.AsUser("alice"), map[string]string{from: layouttest.Space("dev", "deep/y")}); ask != nil || err != nil {
		t.Errorf("within dev: %v, %v", ask, err)
	}
	ask, err := cn.MoveAsk(access.AsUser("alice"), map[string]string{from: layouttest.Space("ops", "x2")})
	if err != nil || ask == nil || strings.Contains(ask.Text(), "copied") {
		t.Errorf("to ops, a.png there: %v, %v", ask, err)
	}
}
