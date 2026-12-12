package content

// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/users.md, Private uploads): copies of the files of the
// space it leaves, each once, under names free in the space it enters,
// streamed, served only once the move is made; and the temp files a start
// takes away (SweepAtStart): only those git doesn't track, however
// many.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
)

// A start that finds more temp-like files in the uploads folders than fit
// on git's command line still asks git which of them it tracks (in
// shares): before, ls-files failed ("argument list too long") and none
// was taken away.
func TestUntrackedOfMoreFilesThanACommandLineHolds(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	cn.Cfg.GitEnabled = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	tracked := filepath.Join(cn.Cfg.Data, "_assets", "kept.png")
	if err := os.MkdirAll(filepath.Dir(tracked), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracked, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit("", "Tracked", tracked); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := range 30000 {
		paths = append(paths, filepath.Join(cn.Cfg.Data, "_assets", "."+strings.Repeat("u", 90)+".tmp-"+strconv.Itoa(i)))
	}
	left := cn.untracked(append(paths, tracked))
	if len(left) != len(paths) || left[0] != paths[0] || left[len(left)-1] != paths[len(paths)-1] {
		t.Errorf("%d of %d untracked left", len(left), len(paths))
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
	cn := moveWiki(t)
	for rel, data := range map[string]string{"_assets/a.png": "a", "_assets/b.png": "b", "_assets/b-2.png": "b2",
		"spaces/dev/_assets/a.png": "a", "spaces/dev/_assets/b.png": "not b"} {
		putFile(t, cn, rel, []byte(data))
	}
	text := "![a](/_assets/a.png) ![again](/_assets/a.png) ![b](/_assets/b.png) ![b2](/_assets/b-2.png) `/_assets/a.png`\n"
	putFile(t, cn, "x.md", []byte(text))
	plan, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"})
	if err != nil {
		t.Fatal(err)
	}
	want := "![a](/spaces/dev/_assets/a.png) ![again](/spaces/dev/_assets/a.png) ![b](/spaces/dev/_assets/b-2.png) " +
		"![b2](/spaces/dev/_assets/b-2-2.png) `/_assets/a.png`\n"
	if out := TakenText(plan, "x", cn.PlaceOf("spaces/dev/x"), text); out != want {
		t.Errorf("the text: %q, want %q", out, want)
	}
	if got, w := copiesSaid(plan), []string{"spaces/dev/_assets/a.png:true", "spaces/dev/_assets/b-2.png:false",
		"spaces/dev/_assets/b-2-2.png:false"}; !slices.Equal(got, w) {
		t.Errorf("the copies: %q, want %q", got, w)
	}
	// Within one space, nothing goes anywhere.
	if plan, err := cn.PlanUploads(map[string]string{"x": "y"}); err != nil || len(plan.Copies) != 0 {
		t.Errorf("a rename in the main space: %q %v", copiesSaid(plan), err)
	}
}

// Another site's /_assets/, after '=', ']' or '#' in its address, is no
// upload of the wiki's: its link stays as written and nothing is copied.
func TestAnotherSitesAssetsStayAsWritten(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("a"))
	for _, text := range []string{
		"[r](https://example.com/go?to=/_assets/a.png)\n",
		"[v6](http://[::1]/_assets/a.png)\n",
		"[h](https://example.com/app#/_assets/a.png)\n",
	} {
		putFile(t, cn, "x.md", []byte(text))
		plan, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"})
		if out := TakenText(plan, "x", cn.PlaceOf("spaces/dev/x"), text); err != nil || out != text || len(plan.Copies) != 0 {
			t.Errorf("%q became %q, copies %q (%v)", text, out, copiesSaid(plan), err)
		}
	}
}

// A page that shows no upload has nothing to take along: what lies where
// the new space's uploads would be is no reason to refuse its move.
func TestAPageShowingNoFileMovesWhateverLiesWhereUploadsGo(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "spaces/dev/_assets", []byte("not a folder"))
	if err := cn.UploadsRefused(map[string]string{"x": "spaces/dev/y"}); err != nil {
		t.Errorf("a page showing no file refused: %v", err)
	}
}

// A page showing many large uploads is moved without their bytes held:
// the check reads none of them but where a file of the same name and size
// is there (compared a piece at a time), and the copies stream file by
// file.
func TestAMovesCopiesAreStreamedNotHeld(t *testing.T) {
	cn := moveWiki(t)
	big := bytes.Repeat([]byte("x"), 1<<20)
	var text strings.Builder
	for i := range 64 {
		name := fmt.Sprintf("f%02d.bin", i)
		putFile(t, cn, "_assets/"+name, append([]byte(name), big...))
		text.WriteString("[f](/_assets/" + name + ")\n")
	}
	// A file of 16 MiB there already with the same bytes: compared, not read whole.
	huge := append([]byte("f00.bin"), bytes.Repeat(big, 16)...)
	putFile(t, cn, "_assets/f00.bin", huge)
	putFile(t, cn, "spaces/dev/_assets/f00.bin", huge)
	putFile(t, cn, "x.md", []byte(text.String()))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	plan, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"})
	if err != nil {
		t.Fatal(err)
	}
	staged, err := ShareUploads(plan)
	if err != nil {
		t.Fatal(err)
	}
	written := staged.Place()
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 8<<20 {
		t.Errorf("%d MiB taken for %d files", got>>20, len(written))
	}
	if len(written) != 63 || !plan.Copies[0].There {
		t.Errorf("%d copies written, the first there already: %v", len(written), plan.Copies[0].There)
	}
	if got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "spaces/dev/_assets/f63.bin")); !bytes.Equal(got, append([]byte("f63.bin"), big...)) {
		t.Errorf("the last copy holds %d bytes", len(got))
	}
}

// Every form the wiki serves as a link to an upload of the space a page
// leaves is pointed at its copy, what follows the name kept: markdown's
// links and images (with a title, in angle brackets, with spaces in the
// name), a reference, HTML attributes quoted or not and each address of a
// srcset, a ?query or a #fragment after the name, and the wiki's own
// address before it (base-url); another site's stays as written.
func TestEveryFormOfAnUploadsLinkIsPointedAtItsCopy(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	cn.Settings().BaseURL = "https://wiki.example.org"
	for _, f := range []string{"a.png", "b.png", "doc.pdf", "My Deck.pdf"} {
		putFile(t, cn, "_assets/"+f, []byte(f))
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
	} {
		putFile(t, cn, "x.md", []byte(text))
		plan, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"})
		if out := TakenText(plan, "x", cn.PlaceOf("spaces/dev/x"), text); err != nil || out != want {
			t.Errorf("%q became %q, want %q (copies %q, %v)", text, out, want, copiesSaid(plan), err)
		}
	}
}

// A move stopped after its copies were written (its write refused, or
// what is done first failing) takes away what it made for them, the
// folder too.
func TestAMoveStoppedAfterItsCopiesLeavesNoFolder(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	from := filepath.Join(cn.Cfg.Data, "x.md")
	to := filepath.Join(cn.Cfg.Data, "spaces/dev/x2.md")
	_, _, _, err := cn.MoveWithLinks(access.AsUser("alice"), [][2]string{{from, to}}, map[string]string{"x": "spaces/dev/x2"},
		map[string]string{"spaces/dev/x2": to}, func() error { return errors.New("stop") })
	if err == nil {
		t.Fatal("not stopped")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "spaces/dev/_assets")) {
		t.Error("the folder made for the copies is left")
	}
}

// A copy is served only once its move is made: written under a name no
// upload has (a dot file), put in place after; and what a move cut off
// left so is taken away at a start, nothing else.
func TestACopyIsServedOnlyOnceItsMoveIsMade(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "x.md", []byte("![a](/_assets/a.png)\n"))
	plan, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"})
	if err != nil {
		t.Fatal(err)
	}
	staged, err := ShareUploads(plan)
	if err != nil {
		t.Fatal(err)
	}
	dev := cn.PlaceOf("spaces/dev/x")
	if _, err := cn.StatUpload(dev, "a.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the copy is there before the move is made")
	}
	if _, ok := cn.UploadPath(dev, StagingPrefix+"a.png"); ok {
		t.Error("the staged copy is an upload's name")
	}
	if placed := staged.Place(); len(placed) != 1 || pagefiles.Exists(filepath.Join(filepath.Dir(placed[0]), StagingPrefix+"a.png")) {
		t.Errorf("placed %q", placed)
	}
	putFile(t, cn, "spaces/dev/_assets/"+StagingPrefix+"b.png", []byte("b"))
	putFile(t, cn, "_assets/"+StagingPrefix+"c.png", []byte("c"))
	cn.DropStagedCopies()
	for rel, want := range map[string]bool{"spaces/dev/_assets/" + StagingPrefix + "b.png": false,
		"_assets/" + StagingPrefix + "c.png": false, "spaces/dev/_assets/a.png": true, "_assets/a.png": true} {
		if pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))) != want {
			t.Errorf("%s there: %v", rel, !want)
		}
	}
}

// A file that comes where a copy goes after the move worked out its name
// stops the move with nothing written, that file as it came: the page
// would show it in place of its own. And no upload is written while the
// move writes, until its copies are in place.
func TestAFileThatComesWhereACopyGoesStopsTheMove(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	putFile(t, cn, "_assets/a.png", []byte("a"))
	putFile(t, cn, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	plan, err := cn.PlanUploads(map[string]string{"x": "spaces/dev/x"})
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, cn, "spaces/dev/_assets/a.png", []byte("bob's"))
	if _, err := ShareUploads(plan); err == nil || !strings.Contains(err.Error(), "spaces/dev/_assets/a.png is in the way") {
		t.Errorf("the copies written all the same: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "spaces/dev/_assets/a.png")); string(got) != "bob's" {
		t.Errorf("the file that came now holds %q", got)
	}
	_ = os.Remove(filepath.Join(cn.Cfg.Data, "spaces/dev/_assets/a.png"))
	from := filepath.Join(cn.Cfg.Data, "x.md")
	to := filepath.Join(cn.Cfg.Data, "spaces/dev/x2.md")
	uploading := false
	_, taken, _, err := cn.MoveWithLinks(access.AsUser("alice"), [][2]string{{from, to}}, map[string]string{"x": "spaces/dev/x2"},
		map[string]string{"spaces/dev/x2": to}, func() error {
			if cn.UploadMu.TryLock() {
				uploading = true
				cn.UploadMu.Unlock()
			}
			return nil
		})
	if err != nil || len(taken) != 1 {
		t.Fatalf("moved %q: %v", taken, err)
	}
	if uploading {
		t.Error("an upload could be written while the move wrote")
	}
	if !cn.UploadMu.TryLock() {
		t.Error("uploads are still held after the move")
	} else {
		cn.UploadMu.Unlock()
	}
}
