package spaces

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
)

// endUnkeptWiki: the space solo, alice's alone, holding the page a.md
// and the file rel, which git keeps as it is (kept) or doesn't, or with
// git off (git false); shed, alice's too, for an end that moves the pages.
func endUnkeptWiki(t *testing.T, git, kept bool, rel string) *spacesTestWiki {
	t.Helper()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "solo", "title = Solo\nmembers = alice:owns\n")
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
	spacesWriteTestPage(t, wk, "spaces/solo/a.md")
	if kept {
		spacesPutFile(t, wk, "spaces/solo/"+rel, []byte("kept\n"))
	}
	if git {
		wk.Cfg.GitEnabled = true
		if err := wk.GitSetup(); err != nil { // commits what is there
			t.Fatal(err)
		}
	}
	if !kept {
		spacesPutFile(t, wk, "spaces/solo/"+rel, []byte("not in git\n"))
	}
	wk.TakeSpacesNow()
	return wk
}

// endUnkeptOps: Make private of solo, and its End by Move into shed, each
// said yes to; the folder each moves its pages into.
var endUnkeptOps = []struct {
	name, to string
	do       func(t *testing.T, wk *spacesTestWiki) error
}{
	{"make private", "spaces/~/alice/solo", func(t *testing.T, wk *spacesTestWiki) error {
		return makePrivateNow(t, wk, access.AsUser("alice"), "solo")
	}},
	{"end by move", "spaces/shed/old", func(t *testing.T, wk *spacesTestWiki) error {
		_, err := spacesEndIt(t, wk, access.AsUser("alice"), "solo", SpacePagesMove, "shed", "old")
		return err
	}},
}

// Make private and End by Move, where the space's folder holds a file
// that is no page and git doesn't keep as it is (not committed, or git
// off), are refused before anything moves, in the words that say what to
// do: the page is where it was, the file kept, the space not ended. Kept
// by git as it is, the file goes with the space's folder and each ends
// it (endUnkeptRefused).
func TestAnEndThatMovesRefusesUpFrontWhatItWouldLose(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	want := msgSpaceEndUnkept.With("spaces/solo").String()
	for _, op := range endUnkeptOps {
		for _, c := range []struct {
			rel       string
			git, kept bool
		}{
			{"notes.txt", true, false}, {"_notes/x.md", true, false}, {"notes.txt", false, false}, {"notes.txt", true, true},
		} {
			wk := endUnkeptWiki(t, c.git, c.kept, c.rel)
			err := op.do(t, wk)
			wk.TakeSpacesNow()
			sp, _ := wk.Space("solo")
			_, file := os.Lstat(filepath.Join(wk.Cfg.Data, "spaces", "solo", filepath.FromSlash(c.rel)))
			_, page := os.Lstat(filepath.Join(wk.Cfg.Data, "spaces", "solo", "a.md"))
			_, moved := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(op.to), "a.md"))
			switch {
			case c.kept && (err != nil || !sp.Ended || moved != nil || file == nil):
				t.Errorf("%s, %s kept by git: %v, ended %v, moved %v, file left %v", op.name, c.rel, err, sp.Ended, moved, file)
			case !c.kept && (err == nil || err.Error() != want):
				t.Errorf("%s, %s (git %v): told %v, not %q", op.name, c.rel, c.git, err, want)
			case !c.kept && (file != nil || page != nil || moved == nil || sp.Ended):
				t.Errorf("%s, %s (git %v): file %v, page %v, moved %v, ended %v", op.name, c.rel, c.git, file, page, moved, sp.Ended)
			}
		}
	}
}
