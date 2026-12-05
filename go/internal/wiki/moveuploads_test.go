package wiki

// What a page that moves to another space takes along of the uploads it
// shows (docs/spec/users.md, Private uploads): copies of the files of the
// space it leaves, each once, under names free in the space it enters,
// streamed; a move whose files can't go along refused before anything is
// written, through every door.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// putFile writes data at rel in the wiki, its folders made.
func putFile(t *testing.T, wk *Wiki, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
}

// copiesSaid: a plan's copies, each as the space it goes to names it and
// whether it was there already.
func copiesSaid(plan uploadPlan) []string {
	var out []string
	for _, c := range plan.copies {
		out = append(out, fmt.Sprintf("%s:%v", c.rel, c.there))
	}
	return out
}

// A page moving out of the main space takes its files along once each: a
// file linked twice is one copy, one already there with the same bytes is
// no new one, a name taken by a different file (or by another of the
// page's copies) gets a number, and a link in code stays as written.
func TestAMovingPagesFilesGoAlongOnceEachUnderNamesFreeThere(t *testing.T) {
	wk := moveWiki(t)
	for rel, data := range map[string]string{"_assets/a.png": "a", "_assets/b.png": "b", "_assets/b-2.png": "b2",
		"spaces/dev/_assets/a.png": "a", "spaces/dev/_assets/b.png": "not b"} {
		putFile(t, wk, rel, []byte(data))
	}
	text := "![a](/_assets/a.png) ![again](/_assets/a.png) ![b](/_assets/b.png) ![b2](/_assets/b-2.png) `/_assets/a.png`\n"
	putFile(t, wk, "x.md", []byte(text))
	plan, err := wk.planUploads(map[string]string{"x": "spaces/dev/x"})
	if err != nil {
		t.Fatal(err)
	}
	want := "![a](/spaces/dev/_assets/a.png) ![again](/spaces/dev/_assets/a.png) ![b](/spaces/dev/_assets/b-2.png) " +
		"![b2](/spaces/dev/_assets/b-2-2.png) `/_assets/a.png`\n"
	if out := takenText(plan, "x", wk.PlaceOf("x"), wk.PlaceOf("spaces/dev/x"), text); out != want {
		t.Errorf("the text: %q, want %q", out, want)
	}
	if got, w := copiesSaid(plan), []string{"spaces/dev/_assets/a.png:true", "spaces/dev/_assets/b-2.png:false",
		"spaces/dev/_assets/b-2-2.png:false"}; !slices.Equal(got, w) {
		t.Errorf("the copies: %q, want %q", got, w)
	}
	// Within one space, nothing goes anywhere.
	if plan, err := wk.planUploads(map[string]string{"x": "y"}); err != nil || len(plan.copies) != 0 {
		t.Errorf("a rename in the main space: %q %v", copiesSaid(plan), err)
	}
}

// Another site's /_assets/, after '=', ']' or '#' in its address, is no
// upload of the wiki's: its link stays as written and nothing is copied.
func TestAnotherSitesAssetsStayAsWritten(t *testing.T) {
	wk := moveWiki(t)
	putFile(t, wk, "_assets/a.png", []byte("a"))
	for _, text := range []string{
		"[r](https://example.com/go?to=/_assets/a.png)\n",
		"[v6](http://[::1]/_assets/a.png)\n",
		"[h](https://example.com/app#/_assets/a.png)\n",
	} {
		putFile(t, wk, "x.md", []byte(text))
		plan, err := wk.planUploads(map[string]string{"x": "spaces/dev/x"})
		if out := takenText(plan, "x", wk.PlaceOf("x"), wk.PlaceOf("spaces/dev/x"), text); err != nil || out != text || len(plan.copies) != 0 {
			t.Errorf("%q became %q, copies %q (%v)", text, out, copiesSaid(plan), err)
		}
	}
}

// A page that shows no upload has nothing to take along: what lies where
// the new space's uploads would be is no reason to refuse its move.
func TestAPageShowingNoFileMovesWhateverLiesWhereUploadsGo(t *testing.T) {
	wk := moveWiki(t)
	putFile(t, wk, "spaces/dev/_assets", []byte("not a folder"))
	if err := wk.uploadsRefused(map[string]string{"x": "spaces/dev/y"}); err != nil {
		t.Errorf("a page showing no file refused: %v", err)
	}
}

// A page showing many large uploads is moved without their bytes held:
// the check reads none of them but where a file of the same name and size
// is there (compared a piece at a time), and the copies stream file by
// file.
func TestAMovesCopiesAreStreamedNotHeld(t *testing.T) {
	wk := moveWiki(t)
	big := bytes.Repeat([]byte("x"), 1<<20)
	var text strings.Builder
	for i := range 64 {
		name := fmt.Sprintf("f%02d.bin", i)
		putFile(t, wk, "_assets/"+name, append([]byte(name), big...))
		text.WriteString("[f](/_assets/" + name + ")\n")
	}
	putFile(t, wk, "spaces/dev/_assets/f00.bin", append([]byte("f00.bin"), big...)) // the same bytes, there already
	putFile(t, wk, "x.md", []byte(text.String()))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	plan, err := wk.planUploads(map[string]string{"x": "spaces/dev/x"})
	if err != nil {
		t.Fatal(err)
	}
	written, err := shareUploads(plan)
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 8<<20 {
		t.Errorf("%d MiB taken for %d files", got>>20, len(written))
	}
	if len(written) != 63 || !plan.copies[0].there {
		t.Errorf("%d copies written, the first there already: %v", len(written), plan.copies[0].there)
	}
	if got, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "spaces/dev/_assets/f63.bin")); !bytes.Equal(got, append([]byte("f63.bin"), big...)) {
		t.Errorf("the last copy holds %d bytes", len(got))
	}
}

// A space ended into another whose uploads' folder is in the way is
// refused before the end's question, as a move is.
func TestAnEndWhoseFilesCantGoIsRefusedBeforeItsQuestion(t *testing.T) {
	wk := opsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns\n")
	putFile(t, wk, "spaces/garden/_assets/a.png", []byte("a"))
	putFile(t, wk, "spaces/garden/beds.md", []byte("# Beds\n\n![a](/spaces/garden/_assets/a.png)\n"))
	putFile(t, wk, "spaces/shed/_assets", []byte("not a folder"))
	wk.PagesMu.Lock()
	defer wk.PagesMu.Unlock()
	_, err := wk.EndSpaceOp(AsUser("alice"), "garden", SpacePagesMove, "shed", "beds", "")
	var ask *AskError
	if errors.As(err, &ask) {
		t.Errorf("asked first, refused only after the yes: %s", ask.Text())
	}
	if pe, ok := RefusalOf(err); !ok || !strings.Contains(pe.Error(), "spaces/shed/_assets is in the way") {
		t.Errorf("refused with %v", err)
	}
}
