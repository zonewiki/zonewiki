package pages

// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/spaces.md, What a move takes along): copies of the files of the
// space it leaves, each once, under names free in the space it enters,
// streamed, served only once the move is made; and the temp files a start
// takes away (SweepAtStart): only those git doesn't track.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// A start that finds temp-like files in the uploads folders takes for its
// own only what git never took in: each path given back as it was asked,
// in its order, the tracked one left out. Three do: git is asked of one
// file at a time, never of a command line's worth of them.
func TestUntrackedLeavesOutWhatGitTracks(t *testing.T) {
	storeOnDiskOnly(t, "git asked which temp files it tracks")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testPages(t, nil)
	storetest.GitOn(t, cn.Store)
	tracked := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main), "kept.png")
	if err := os.MkdirAll(filepath.Dir(tracked), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracked, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.Commit(t, cn.Store, "", "Tracked", tracked)
	var paths []string
	for i := range 3 {
		paths = append(paths, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main), "."+strings.Repeat("u", 90)+".tmp-"+strconv.Itoa(i)))
	}
	left := cn.untracked([]string{paths[0], tracked, paths[1], paths[2]})
	if !slices.Equal(left, paths) {
		t.Errorf("untracked: %q, want %q", left, paths)
	}
}

// copiesSaid: a plan's copies, each as the space it goes to names it and
// whether it was there already.
func copiesSaid(plan UploadPlan) []string {
	var out []string
	for _, c := range plan.Copies {
		out = append(out, fmt.Sprintf("%s:%v", c.Rel, c.There))
	}
	return out
}

// A page moving out of the main space takes its files along once each: a
// file linked twice is one copy, one already there with the same bytes is
// no new one, a name taken by a different file (or by another of the
// page's copies) gets a number, and a link in code stays as written.
func TestAMovingPagesFilesGoAlongOnceEachUnderNamesFreeThere(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	for rel, data := range map[string]string{layouttest.Uploads(layouttest.Main, "a.png"): "a", layouttest.Uploads(layouttest.Main, "b.png"): "b", layouttest.Uploads(layouttest.Main, "b-2.png"): "b2",
		layouttest.Uploads(layouttest.Space("dev"), "a.png"): "a", layouttest.Uploads(layouttest.Space("dev"), "b.png"): "not b"} {
		movesPutFile(t, cn, rel, []byte(data))
	}
	text := "![a](/_assets/a.png) ![again](/_assets/a.png) ![b](/_assets/b.png) ![b2](/_assets/b-2.png) `/_assets/a.png`\n"
	movesPutFile(t, cn, "main/x.md", []byte(text))
	plan, err := cn.PlanUploads(map[string]string{"main/x": layouttest.Space("dev", "x")})
	if err != nil {
		t.Fatal(err)
	}
	want := "![a](/spaces/dev/_assets/a.png) ![again](/spaces/dev/_assets/a.png) ![b](/spaces/dev/_assets/b-2.png) " +
		"![b2](/spaces/dev/_assets/b-2-2.png) `/_assets/a.png`\n"
	if out := takenTextOf(t, cn, plan, "main/x", layouttest.Space("dev", "x"), text); out != want {
		t.Errorf("the text: %q, want %q", out, want)
	}
	if got, w := copiesSaid(plan), []string{layouttest.Uploads(layouttest.Space("dev"), "a.png") + ":true", layouttest.Uploads(layouttest.Space("dev"), "b-2.png") + ":false",
		layouttest.Uploads(layouttest.Space("dev"), "b-2-2.png") + ":false"}; !slices.Equal(got, w) {
		t.Errorf("the copies: %q, want %q", got, w)
	}
	// Within one space, nothing goes anywhere.
	if plan, err := cn.PlanUploads(map[string]string{"main/x": "main/y"}); err != nil || len(plan.Copies) != 0 {
		t.Errorf("a rename in the main space: %q %v", copiesSaid(plan), err)
	}
}

// Another site's /_assets/, after '=', ']' or '#' in its address, is no
// upload of the wiki's: its link stays as written and nothing is copied.
func TestAnotherSitesAssetsStayAsWritten(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	for _, text := range []string{
		"[r](https://example.com/go?to=/_assets/a.png)\n",
		"[v6](http://[::1]/_assets/a.png)\n",
		"[h](https://example.com/app#/_assets/a.png)\n",
	} {
		movesPutFile(t, cn, "main/x.md", []byte(text))
		plan, err := cn.PlanUploads(map[string]string{"main/x": layouttest.Space("dev", "x")})
		if out := takenTextOf(t, cn, plan, "main/x", layouttest.Space("dev", "x"), text); err != nil || out != text || len(plan.Copies) != 0 {
			t.Errorf("%q became %q, copies %q (%v)", text, out, copiesSaid(plan), err)
		}
	}
}

// A page that shows no upload has nothing to take along: what lies where
// the new space's uploads would be is no reason to refuse its move.
func TestAPageShowingNoFileMovesWhateverLiesWhereUploadsGo(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev")), []byte("not a folder"))
	if err := cn.uploadsRefused(map[string]string{"main/x": layouttest.Space("dev", "y")}); err != nil {
		t.Errorf("a page showing no file refused: %v", err)
	}
}

// A page showing many large uploads is moved without their bytes held:
// the check reads none of them but where a file of the same name and size
// is there (compared a piece at a time), and the copies stream file by
// file. So the move of 80 MiB of files takes what the same move of files
// of a few bytes does: what else a move takes (its page reads, the
// landing's staging, and under the race detector, which empties a
// sync.Pool at random, the regexps' buffers made anew) is in both.
func TestAMovesCopiesAreStreamedNotHeld(t *testing.T) {
	storetest.NotYet(t, "a move's copies of big uploads are measured in the copies' folder on disk, not in the store; owed b6-8b3b")
	small, big := copiesMoveTakes(t, 1), copiesMoveTakes(t, 1<<20)
	// A file held whole would add 16 MiB alone.
	if big-small > 8<<20 {
		t.Errorf("%d KiB taken for files of 1 MiB, %d KiB for files of a byte", big>>10, small>>10)
	}
}

// copiesMoveTakes: the bytes allocated by the move to dev of a page of
// the main space showing 64 uploads of size bytes, one of them, of 16
// times that, there already with the same bytes.
func copiesMoveTakes(t *testing.T, size int) int64 {
	t.Helper()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	bytesOf := bytes.Repeat([]byte("x"), size)
	var text strings.Builder
	for i := range 64 {
		name := fmt.Sprintf("f%02d.bin", i)
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, name), append([]byte(name), bytesOf...))
		text.WriteString("[f](/_assets/" + name + ")\n")
	}
	// The one there already is compared, not read whole.
	there := append([]byte("f00.bin"), bytes.Repeat(bytesOf, 16)...)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "f00.bin"), there)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "f00.bin"), there)
	movesPutFile(t, cn, "main/x.md", []byte(text.String()))
	movesHistoryOn(t, cn)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if err := moveLandingPage(ph, cn, "main/x", layouttest.Space("dev", "x2"), func() {}); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if written, _ := os.ReadDir(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev")))); len(written) != 64 {
		t.Errorf("%d files where the copies go, want 64 (one there already)", len(written))
	}
	if got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), "f63.bin"))); !bytes.Equal(got, append([]byte("f63.bin"), bytesOf...)) {
		t.Errorf("the last copy holds %d bytes", len(got))
	}
	return int64(after.TotalAlloc - before.TotalAlloc)
}

// Every form the wiki serves as a link to an upload of the space a page
// leaves is pointed at its copy, what follows the name kept: markdown's
// links and images (with a title, in angle brackets, with spaces in the
// name), a reference, HTML attributes quoted or not and each address of a
// srcset, a ?query or a #fragment after the name, and the wiki's own
// address before it (base-url); its /uploads/ address too; another
// site's stays as written, as does a link to another space's file.
func TestEveryFormOfAnUploadsLinkIsPointedAtItsCopy(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	cn.Settings().BaseURL = "https://wiki.example.org"
	for _, f := range []string{"a.png", "b.png", "doc.pdf", "My Deck.pdf"} {
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, f), []byte(f))
	}
	for text, want := range map[string]string{
		"![a](/_assets/a.png)\n":                                 "![a](/spaces/dev/_assets/a.png)\n",
		"![a](/_assets/a.png \"t\")\n":                           "![a](/spaces/dev/_assets/a.png \"t\")\n",
		"[a](</_assets/a.png>)\n":                                "[a](</spaces/dev/_assets/a.png>)\n",
		"<img src=\"/_assets/a.png\">\n":                         "<img src=\"/spaces/dev/_assets/a.png\">\n",
		"<a href='/_assets/a.png'>a</a>\n":                       "<a href='/spaces/dev/_assets/a.png'>a</a>\n",
		"[x]: /_assets/a.png\n\n[x]\n":                           "[x]: /spaces/dev/_assets/a.png\n\n[x]\n",
		"| h |\n|---|\n| ![a](/_assets/a.png) |\n":               "| h |\n|---|\n| ![a](/spaces/dev/_assets/a.png) |\n",
		"<img src=/_assets/a.png>\n":                             "<img src=/spaces/dev/_assets/a.png>\n",
		"[p](/_assets/doc.pdf#page=2)\n":                         "[p](/spaces/dev/_assets/doc.pdf#page=2)\n",
		"[v](/_assets/a.png?v=2)\n":                              "[v](/spaces/dev/_assets/a.png?v=2)\n",
		"[Deck](</_assets/My Deck.pdf>)\n":                       "[Deck](</spaces/dev/_assets/My%20Deck.pdf>)\n",
		"[Deck](/_assets/My Deck.pdf)\n":                         "[Deck](/spaces/dev/_assets/My%20Deck.pdf)\n",
		"[Deck](/_assets/My%20Deck.pdf)\n":                       "[Deck](/spaces/dev/_assets/My%20Deck.pdf)\n",
		"<img srcset=\"/_assets/a.png 1x,/_assets/b.png 2x\">\n": "<img srcset=\"/spaces/dev/_assets/a.png 1x,/spaces/dev/_assets/b.png 2x\">\n",
		"[w](https://wiki.example.org/_assets/a.png)\n":          "[w](https://wiki.example.org/spaces/dev/_assets/a.png)\n",
		"[r](https://example.com/go?to=/_assets/a.png)\n":        "[r](https://example.com/go?to=/_assets/a.png)\n",
		"[o](https://example.com/_assets/a.png)\n":               "[o](https://example.com/_assets/a.png)\n",
		"`/_assets/a.png`\n":                                     "`/_assets/a.png`\n",
		"[u](/uploads/main/doc.pdf?v=2#page=3)\n":                "[u](/uploads/dev/doc.pdf?v=2#page=3)\n",
		"[u](https://wiki.example.org/uploads/main/a.png)\n":     "[u](https://wiki.example.org/uploads/dev/a.png)\n",
		"[u](https://example.com/uploads/main/a.png)\n":          "[u](https://example.com/uploads/main/a.png)\n",
		"[u](/uploads/dev/a.png)\n":                              "[u](/uploads/dev/a.png)\n",
	} {
		movesPutFile(t, cn, "main/x.md", []byte(text))
		plan, err := cn.PlanUploads(map[string]string{"main/x": layouttest.Space("dev", "x")})
		if out := takenTextOf(t, cn, plan, "main/x", layouttest.Space("dev", "x"), text); err != nil || out != want {
			t.Errorf("%q became %q, want %q (copies %q, %v)", text, out, want, copiesSaid(plan), err)
		}
	}
}

// A move stopped after its copies were written (its write refused, or
// what is done first failing) takes away what it made for them, the
// folder too.
func TestAMoveStoppedAfterItsCopiesLeavesNoFolder(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	movesPutFile(t, cn, "main/x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	from := filepath.Join(cn.Cfg.Data, "main", "x.md")
	to := filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "x2.md"))
	_, _, err := cn.MoveWithLinks(ph, access.AsUser("alice"), [][2]string{{from, to}}, map[string]string{"main/x": layouttest.Space("dev", "x2")},
		map[string]string{layouttest.Space("dev", "x2"): to}, "Move", layouttest.Space("dev", "x2"), yesTo(cn, access.AsUser("alice"), "main/x", layouttest.Space("dev", "x2")), func() error { return errors.New("stop") }, nil)
	if err == nil {
		t.Fatal("not stopped")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev")))) {
		t.Error("the folder made for the copies is left")
	}
}

// What a move of an older Zonewiki cut off left of its copies (a dot
// file, StagingPrefix) is taken away at a start, nothing else.
func TestAStartTakesAwayTheCopiesAnOlderMoveLeft(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("a"))
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Space("dev"), StagingPrefix+"b.png"), []byte("b"))
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, StagingPrefix+"c.png"), []byte("c"))
	cn.DropStagedCopies()
	for rel, want := range map[string]bool{layouttest.Uploads(layouttest.Space("dev"), StagingPrefix+"b.png"): false,
		layouttest.Uploads(layouttest.Main, StagingPrefix+"c.png"): false, layouttest.Uploads(layouttest.Space("dev"), "a.png"): true, layouttest.Uploads(layouttest.Main, "a.png"): true} {
		if pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))) != want {
			t.Errorf("%s there: %v", rel, !want)
		}
	}
}

// A file where the uploads' folder of the place a page moves into goes
// stops the move, as in the way, nothing moved, the file as it was:
// the store's look at where the copy goes says so, never "not there".
func TestAFileWhereTheUploadsFolderGoesStopsTheMove(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	movesPutFile(t, cn, "main/x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev")), []byte("raw"))
	err := moveLandingPage(ph, cn, "main/x", layouttest.Space("dev", "x2"), func() {})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "is in the way there") {
		t.Errorf("moved past a file where the uploads go: %v", err)
	}
	if moveLandingFile(cn, layouttest.Uploads(layouttest.Space("dev"))) != "raw" || moveLandingFile(cn, "main/x.md") == "" || moveLandingFile(cn, layouttest.Space("dev", "x2.md")) != "" {
		t.Error("something moved")
	}
}

// takenTextOf: TakenText of the page oldSlug moving to newSlug, its
// places and who sees them cn's; a failure fails t.
func takenTextOf(t *testing.T, cn *Pages, plan UploadPlan, oldSlug, newSlug, text string) string {
	t.Helper()
	from, to := cn.PlaceOf(oldSlug), cn.PlaceOf(newSlug)
	out, err := TakenText(plan, oldSlug, newSlug, from, to, cn.Settings().WithinIn(to, uploadsPlace(from)), text)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
