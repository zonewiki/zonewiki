package spaces

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// endKeepsUploadsGarden: gitOpsWiki with garden's beds showing a.png, an
// upload no page shows (b.pdf), a page on disk the index may not hold
// (stray.md) and another file (notes.txt), committed.
func endKeepsUploadsGarden(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesGitOpsWiki(t)
	spacesPutTestFile(t, wk, layouttest.Space("garden", "beds.md"), "# Beds\n\n![a](/spaces/garden/_assets/a.png)\n")
	if err := spacesCommitAs(t, wk, "alice", "Save", filepath.Join(wk.Cfg.Data, layouttest.Space("garden", "beds.md"))); err != nil {
		t.Fatal(err)
	}
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "a.png"), "png")
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "b.pdf"), "pdf")
	spacesPutTestFile(t, wk, layouttest.Space("garden", "stray.md"), "# Stray\n")
	spacesPutTestFile(t, wk, layouttest.Space("garden", "notes.txt"), "notes")
	if err := spacesCommitAs(t, wk, "alice", "Save", filepath.Join(wk.Cfg.Data, layouttest.Space("garden", "notes.txt"))); err != nil {
		t.Fatal(err) // in git, so a delete loses it not (endUnkeptRefused)
	}
	return wk
}

// endKeepsUploadsCheck: each of rels is there, or (there false) isn't.
func endKeepsUploadsCheck(t *testing.T, wk *spacesTestWiki, there bool, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		if spacesExists(t, wk, filepath.Join(wk.Cfg.Data, rel)) != there {
			t.Errorf("%s there: %v, want %v", rel, !there, there)
		}
	}
}

// End, by Delete and by Move, deletes the space's pages, on disk too where
// the index may not hold one, and its other files, but keeps its uploads,
// shown or not, closed: served to no one while it is ended, not under a
// new space of its name either, which can't be made; Restore serves them
// again, and a page deleted by the end and restored from its Deleted
// Pages shows its image again. A Move copies what its pages show along,
// the original staying with the space.
func TestAnEndKeepsItsSpacesUploadsForRestore(t *testing.T) {
	t.Parallel()
	for _, pages := range []string{SpacePagesDelete, SpacePagesMove} {
		t.Run(pages, func(t *testing.T) {
			t.Parallel()
			wk := endKeepsUploadsGarden(t)
			alice, garden := access.AsUser("alice"), access.SpacePlace("garden")
			to, folder := "", ""
			if pages == SpacePagesMove {
				spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
				to, folder = "shed", "old-garden"
			}
			if _, err := spacesEndIt(t, wk, alice, "garden", pages, to, folder); err != nil {
				t.Fatal(err)
			}
			wk.TakeSpacesNow()
			endKeepsUploadsCheck(t, wk, true, layouttest.Uploads(layouttest.Space("garden"), "a.png"), layouttest.Uploads(layouttest.Space("garden"), "b.pdf"))
			endKeepsUploadsCheck(t, wk, false, layouttest.Space("garden", "beds.md"), layouttest.Space("garden", "stray.md"), layouttest.Space("garden", "notes.txt"))
			if pages == SpacePagesMove {
				endKeepsUploadsCheck(t, wk, true, layouttest.Space("shed", "old-garden/beds.md"), layouttest.Uploads(layouttest.Space("shed"), "a.png"))
				endKeepsUploadsCheck(t, wk, false, layouttest.Uploads(layouttest.Space("shed"), "b.pdf"))
			}
			if path, ok := wk.UploadPath(garden, "a.png"); ok {
				t.Errorf("an ended space's kept upload is served: %s", path)
			}
			if _, err := wk.MakeSpaceOp(access.AsUser("bob"), "garden", "", nil); !spacesRefusedWith(err, refusal.RefusedExists) {
				t.Errorf("a new space took the ended one's name: %v", err)
			}
			if _, err := wk.MakeSpaceOnHost("garden", entries(t, wk, "bob:owns"), true); err == nil {
				t.Error("the host made a new space on the ended one's folder")
			}
			if err := wk.RestoreSpaceOp(alice, "garden", spacesRestoreSpaceYes(wk, alice, "garden")); err != nil {
				t.Fatal(err)
			}
			wk.TakeSpacesNow()
			if _, err := wk.StatUpload(garden, "b.pdf"); err != nil {
				t.Errorf("a restored space's upload isn't served: %v", err)
			}
			if pages == SpacePagesMove {
				return // beds is in shed, not deleted
			}
			sha, _, _, ok := wk.LastDeletion(alice, layouttest.Space("garden", "beds"))
			if !ok {
				t.Fatal("beds isn't in the Deleted Pages")
			}
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := wk.RestoreDeletedOp(ph, alice, layouttest.Space("garden", "beds"), sha, ""); err != nil {
					t.Fatal(err)
				}
			})
			if text := spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("garden", "beds.md"))); !strings.Contains(text, "/spaces/garden/_assets/a.png") {
				t.Errorf("beds restored reads %q", text)
			}
			if path, ok := wk.UploadPath(wk.PlaceOf(layouttest.Space("garden", "beds")), "a.png"); !ok || spacesFileText(t, wk, filepath.Join(wk.Cfg.Data, path)) != "png" {
				t.Errorf("the image of beds restored isn't served: %q %v", path, ok)
			}
		})
	}
}

// A space that holds files and no page asks the question that says they
// stay closed with it, not that it holds nothing, so does one whose
// uploads can't be read; Restore's says they come back with it. The end
// keeps them.
func TestAnEndOfASpaceWithFilesOnlySaysTheyStay(t *testing.T) {
	spacesOnDiskOnly(t, "an upload in a folder of _assets, which the store's rules refuse")
	t.Parallel()
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("shed"), "a.png"), "png")
	endFilesCommitted(t, wk) // so Make private is done, and offered
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.EndSpaceOp(ph, alice, "shed", "", "", "", "", false)
	})
	var ask *shared.AskError
	if !errors.As(err, &ask) || ask.Text() != msgSpaceEndAloneFilesMakePrivate.With(msgSpaceEndFilesAsk.With("The shed")).String() {
		t.Fatalf("asked %v", err)
	}
	if _, err := spacesEndIt(t, wk, alice, "shed", "", "", ""); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	endKeepsUploadsCheck(t, wk, true, layouttest.Uploads(layouttest.Space("shed"), "a.png"))
	err = wk.RestoreSpaceOp(alice, "shed", "")
	if !errors.As(err, &ask) || !strings.HasSuffix(ask.Text(), ". Its files come back with it.") {
		t.Errorf("Restore asked %v", err)
	}

	dir := filepath.Join(wk.Cfg.Data, layouttest.Uploads(layouttest.Space("garden")))
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "x/a.png"), "png")
	if err := os.Chmod(filepath.Join(dir, "x"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "x"), 0o755) })
	if _, err := os.ReadDir(filepath.Join(dir, "x")); err == nil {
		t.Skip("the folder is read anyway (root with DAC_OVERRIDE)")
	}
	if !wk.UploadsKept(layouttest.Space("garden")) || wk.UploadsKept(layouttest.Space("none")) {
		t.Error("uploads that can't be read are taken for none, or a missing folder for some")
	}
}

// The yes to ending a space with files and no pages is to that question:
// its last file gone before the yes, or a first one come to a space asked
// as empty, asks again and ends nothing.
func TestAYesToEndingASpaceWithFilesIsNoYesWithoutThem(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	alice := access.AsUser("alice")
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	file := filepath.Join(wk.Cfg.Data, layouttest.Uploads(layouttest.Space("shed"), "a.png"))
	asked := func(yes string, want said) {
		t.Helper()
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.EndSpaceOp(ph, alice, "shed", "", "", "", yes, false)
		})
		var ask *shared.AskError
		if !errors.As(err, &ask) || ask.Text() != want.String() {
			t.Fatalf("asked %v", err)
		}
		wk.TakeSpacesNow()
		if sp, ok := wk.Space("shed"); !ok || sp.Ended {
			t.Fatalf("the shed is ended: %+v", sp)
		}
	}
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("shed"), "a.png"), "png")
	endFilesCommitted(t, wk) // so Make private is done, and offered
	withFile := spacesEndSpaceYes(wk, alice, "shed", "", "", "")
	spacesGoneByHand(t, wk, spacesRelOf(t, wk, file))
	asked(withFile, msgSpaceEndEmptyAsk.With("The shed"))
	empty := spacesEndSpaceYes(wk, alice, "shed", "", "", "")
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("shed"), "a.png"), "png")
	asked(empty, msgSpaceEndAloneFilesMakePrivate.With(msgSpaceEndFilesAsk.With("The shed")))
}

// Make private's end deletes what no page took along, its uploads too,
// only once its checks pass (planSpaceEnd): refused (frank doesn't manage
// garden), it deletes nothing. The upload is in git, as Make private
// asks (makePrivateUnkept).
func TestMakePrivatesEndSweepsOnlyAfterItsChecks(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("garden"), "a.png"), "png")
	endFilesCommitted(t, wk)
	sp, _ := wk.Space("garden")
	mk := makePrivate{space: sp, from: layouttest.Space("garden"), to: layouttest.Private("frank", "garden")}
	end := func(user access.Asker) (err error) {
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			path, unlock, lockErr := wk.LockSpaceFile("garden")
			if lockErr != nil {
				t.Fatal(lockErr)
			}
			defer unlock()
			err = wk.endMadePrivate(ph, user, mk, path, nil, false)
		})
		return err
	}
	if err := end(access.AsUser("frank")); err == nil {
		t.Fatal("ended by frank")
	}
	endKeepsUploadsCheck(t, wk, true, layouttest.Uploads(layouttest.Space("garden"), "a.png"), layouttest.Space("garden", "beds.md"))
	mk.to = layouttest.Private("alice", "garden")
	if err := end(access.AsUser("alice")); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	endKeepsUploadsCheck(t, wk, false, layouttest.Uploads(layouttest.Space("garden")), layouttest.Space("garden", "beds.md"))
	if sp, _ := wk.Space("garden"); !sp.EndedPrivate {
		t.Errorf("not ended for good: %+v", sp)
	}
}

// endFilesWordsAsked: End's question of the shed to alice, under the page
// lock as the route holds it.
func endFilesWordsAsked(t *testing.T, wk *spacesTestWiki, pages string, sharing bool) string {
	t.Helper()
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.EndSpaceOp(ph, access.AsUser("alice"), "shed", pages, place.MainSpaceFile, "old-shed", "", sharing); !errors.As(err, &ask) {
			t.Fatalf("%s: not asked: %v", pages, err)
		}
	})
	return ask.Text()
}

// End's question says that a space's files stay closed with it and come
// back with Restore, whether its pages are deleted or moved or it holds
// none; to one alone in it, that members an admin adds open its files
// too, and Make private, where offered, not as taking the files along.
// Without files it is as it was.
func TestEndSaysItsFilesStayAndComeBack(t *testing.T) {
	t.Parallel()
	const (
		deleteAsk = "Remove The shed and delete its 2 pages? Who loses them: %s. The space is kept, closed: its members still read its history and Deleted Pages, nothing in it changes, and its name stays taken."
		moveAsk   = "Remove The shed and move its 2 pages to main/old-shed/ in Wiki, where %s them and the folder's name? Its name stays taken."
		filesAsk  = "Remove The shed? It holds no pages; its files stay closed with it: no one opens them while it is removed, and Restore brings them back. Its name stays taken."
		stay      = " Its files stay closed with it: no one opens them while it is removed, and Restore brings them back."
		alone     = " You alone are in it, but an admin can restore it later and add members, who then read its pages' past."
		aloneMP   = " You alone are in it, but an admin can restore it later and add members, who then read its pages' past: to take its pages along for good, choose Make private instead."
		aloneF    = " You alone are in it, but an admin can restore it later and add members, who then read its pages' past and open its files."
		aloneFMP  = " You alone are in it, but an admin can restore it later and add members, who then read its pages' past and open its files: to close it for good instead, choose Make private, which takes its pages along and deletes the files they don't show."
	)
	for _, c := range []struct {
		name, pages    string
		pagesThere     bool
		files, sharing bool
		notAlone       bool
		want           string
	}{
		{"delete, no files", SpacePagesDelete, true, false, false, false, fmt.Sprintf(deleteAsk, "alice") + aloneMP},
		{"move, no files", SpacePagesMove, true, false, false, false, fmt.Sprintf(moveAsk, "alice, bob, dana, frank and vera see") + aloneMP},
		{"delete, no files, not alone", SpacePagesDelete, true, false, false, true, fmt.Sprintf(deleteAsk, "alice, bob")},
		{"delete", SpacePagesDelete, true, true, false, false, fmt.Sprintf(deleteAsk, "alice") + stay + aloneFMP},
		{"delete, sharing", SpacePagesDelete, true, true, true, false, fmt.Sprintf(deleteAsk, "alice") + stay + aloneF},
		{"delete, not alone", SpacePagesDelete, true, true, false, true, fmt.Sprintf(deleteAsk, "alice, bob") + stay},
		{"move", SpacePagesMove, true, true, false, false, fmt.Sprintf(moveAsk, "alice, bob, dana, frank and vera see") + stay + aloneFMP},
		{"move, not alone", SpacePagesMove, true, true, false, true, fmt.Sprintf(moveAsk, "alice, bob, dana, frank and vera see") + stay},
		{"files only", "", false, true, false, false, filesAsk + aloneFMP},
		{"files only, sharing", "", false, true, true, false, filesAsk + aloneF},
		{"files only, not alone", "", false, true, false, true, filesAsk},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wk := spacesSpacesWiki(t)
			members := "alice:owns"
			if c.notAlone {
				members += ", bob:writes"
			}
			spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = "+members+"\n")
			if c.pagesThere {
				spacesWriteTestPage(t, wk, layouttest.Space("shed", "beds.md"))
				spacesWriteTestPage(t, wk, layouttest.Space("shed", "plan.md"))
			}
			if c.files {
				spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("shed"), "a.pdf"), "pdf")
				endFilesCommitted(t, wk) // so Make private is done, and offered
			}
			if got := endFilesWordsAsked(t, wk, c.pages, c.sharing); got != c.want {
				t.Errorf("asked\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

// A yes to deleting a space's pages, said where it held no files, is no
// yes once a file is there: the question then says it stays, and nothing
// ends.
func TestAYesToEndingWithoutFilesIsNoYesOnceOneIsThere(t *testing.T) {
	t.Parallel()
	wk := makePrivateWiki(t)
	alice := access.AsUser("alice")
	yes := spacesEndSpaceYes(wk, alice, "shed", SpacePagesDelete, "", "")
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("shed"), "a.pdf"), "pdf")
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.EndSpaceOp(ph, alice, "shed", SpacePagesDelete, "", "", yes, false)
	})
	var ask *shared.AskError
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "Its files stay closed with it") {
		t.Fatalf("asked %v", err)
	}
	wk.TakeSpacesNow()
	if sp, ok := wk.Space("shed"); !ok || sp.Ended {
		t.Fatalf("the shed is ended: %+v", sp)
	}
}

// endFilesCommitted: git turned on in wk and what is there committed, so
// Make private, whose end deletes the uploads, is done, and offered
// (makePrivateUnkept); skips the test where there is no git.
func endFilesCommitted(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	storetest.GitOn(t, wk.Store)
	if store.OpenerInUse() != nil {
		return // what it holds is in its history
	}
	repos, err := wk.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range repos { // a repository there already is left as it is by GitOn
		spacesGitIn(t, wk, string(r.Key), "add", "-A")
		if spacesGitIn(t, wk, string(r.Key), "status", "--porcelain") != "" {
			spacesGitIn(t, wk, string(r.Key), "commit", "-q", "-m", "By hand")
		}
	}
}
