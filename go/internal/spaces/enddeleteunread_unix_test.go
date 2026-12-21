//go:build unix

package spaces

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// An end that deletes the pages, where the space's listing skipped an
// entry (a socket named as a page, a folder below that can't be listed),
// is refused before its question, which would count the pages it could
// list (none, past a listing error) and go ahead past the rest: nothing
// is deleted, an edit not yet committed stays on disk, the space isn't
// ended, and the refusal names the space's folder, not the entry nor the
// wiki's folder on the host (planSpaceEnd).
func TestAnEndThatDeletesStopsWhereAPageCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a folder that can't be listed)")
	privateChecksEach(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := spacesOpsWiki(t)
		edited := []byte("# Beds\n\nedited, not committed\n")
		spacesPutFile(t, wk, layouttest.Space("garden", "beds.md"), edited)
		skip(t, wk, layouttest.Space("garden", "deep/odd.md"))
		alice := access.AsUser("alice")
		want := pages.MsgFolderDeleteUnread.With(layouttest.Space("garden")).String()
		var asked error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, asked = wk.EndSpaceOp(ph, alice, "garden", SpacePagesDelete, "", "", "", false)
		})
		var ask *shared.AskError
		if errors.As(asked, &ask) || asked == nil || asked.Error() != want {
			t.Errorf("the question: %v, not the refusal %q", asked, want)
		}
		_, err := spacesEndIt(t, wk, alice, "garden", SpacePagesDelete, "", "")
		spacesS3Refused(t, "End", err)
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedInvalid || err.Error() != want {
			t.Errorf("End: told %v, not the refusal %q", err, want)
		}
		if err != nil && (strings.Contains(err.Error(), wk.Cfg.Data) || strings.Contains(err.Error(), "odd")) {
			t.Errorf("End: the answer names the host's folder or the entry: %v", err)
		}
		if got, err := spacesReadFile(t, wk, filepath.Join(wk.Cfg.Data, "garden", "beds.md")); string(got) != string(edited) {
			t.Errorf("beds.md: %q, %v; the edit not kept", got, err)
		}
		if sp, _ := wk.Space("garden"); sp.Ended {
			t.Error("the garden ended")
		}
	})
}

// An end that deletes the pages, where the space's folder holds what the
// page listing never looks at (a folder named _x or .x, a file that is no
// page) and git doesn't keep as it is, is refused, in words saying what to do: the
// question counted only the pages, and the delete would lose the rest.
// Kept by git as it is, it goes with the pages (endUnkeptRefused).
func TestAnEndThatDeletesStopsWhereItWouldLoseWhatIsNoPage(t *testing.T) {
	spacesOnDiskOnly(t, "a file the space's folder holds that the history doesn't keep as it is (not committed, git off): the SQLite store keeps every file it holds in its history")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, rel := range []string{"_notes/x.md", ".hidden/x.md", "notes.txt"} {
		for _, committed := range []bool{false, true} {
			wk := spacesOpsWiki(t)
			storetest.GitOn(t, wk.Store)
			spacesPutFile(t, wk, layouttest.Space("garden", rel), []byte("not yet in git\n"))
			if committed {
				storetest.GitIn(t, wk.Store, "garden", "add", "-A")
				if r := storetest.GitIn(t, wk.Store, "garden", "commit", "-q", "-m", "x"); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			}
			_, err := spacesEndIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", "")
			_, kept := os.Lstat(filepath.Join(wk.Cfg.Data, "garden", filepath.FromSlash(rel)))
			sp, _ := wk.Space("garden")
			want := msgSpaceEndUnkept.With(layouttest.Space("garden")).String()
			switch {
			case committed && (err != nil || !sp.Ended):
				t.Errorf("%s committed: %v, ended %v", rel, err, sp.Ended)
			case !committed && (err == nil || err.Error() != want || kept != nil || sp.Ended):
				t.Errorf("%s not in git: told %v, kept %v, ended %v", rel, err, kept, sp.Ended)
			}
		}
	}
}

// An end that deletes the pages, where a folder the page listing never
// enters (_notes) can't be looked into, is refused: what it holds isn't
// known, nor kept by git (FolderHolds' others).
func TestAnEndThatDeletesStopsAtAFolderOfNoPagesItCantLookInto(t *testing.T) {
	spacesOnDiskOnly(t, "a folder whose mode keeps it from being read")
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	wk := spacesOpsWiki(t)
	spacesPutFile(t, wk, layouttest.Space("garden", "_notes/x.md"), []byte("# X\n"))
	spacesS3Lock(t, wk, layouttest.Space("garden", "_notes"))
	_, err := spacesEndIt(t, wk, access.AsUser("alice"), "garden", SpacePagesDelete, "", "")
	if want := msgSpaceEndUnkept.With(layouttest.Space("garden")).String(); err == nil || err.Error() != want {
		t.Errorf("End: %v, not %q", err, want)
	}
	spacesS3Still(t, wk, layouttest.Space("garden", "beds.md"))
	if sp, _ := wk.Space("garden"); sp.Ended {
		t.Error("the garden ended")
	}
}
