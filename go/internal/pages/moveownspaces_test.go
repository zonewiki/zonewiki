package pages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// moveOwnFiles: pages put into wiki's stores as they are, by their rels.
func moveOwnFiles(t *testing.T, pg *Pages, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		accesstest.ByHand(t, pg.Access, rel, &text)
	}
}

// moveOwnPage: alice's move of the page from to to, which asks nothing.
func moveOwnPage(t *testing.T, pg *Pages, ph shared.PagesHeld, from, to string) {
	t.Helper()
	if _, _, err := pg.RenamePageOp(ph, access.AsUser("alice"), from, to, "", ""); err != nil {
		t.Fatalf("%s to %s: %v", from, to, err)
	}
}

// moveOwnHolds: each file, by its rel, reads as want says ("" for none).
func moveOwnHolds(t *testing.T, pg *Pages, want map[string]string) {
	t.Helper()
	for rel, text := range want {
		if got := accesstest.Text(pg.Access, rel); got != text {
			t.Errorf("%s: %q, want %q", rel, got, text)
		}
	}
}

// A page moved between two private spaces of one user, the personal space
// among them, takes copies of the files it shows along, either way, asking
// nothing; its links, relative or an address, name the copies, and the
// files stay where they were.
func TestAMoveBetweenOnesOwnSpacesCopiesTheFilesOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		pg := wiki(t, map[string]string{
			moveTopFrom + "/a": "![a](_assets/a.png) ![b](/uploads/~alice/journal/b.png) ![gone](_assets/gone.png)\n",
			"~/alice/home/h":   "![h](/spaces/~alice/_assets/h.png)\n",
		})
		moveOwnFiles(t, pg, map[string]string{
			"~/alice/journal/_assets/a.png": "journal's a", "~/alice/journal/_assets/b.png": "journal's b",
			"~/alice/home/_assets/a.png": "home's a", "~/alice/home/_assets/h.png": "home's h",
		})
		ph := sharedtest.HoldPages(t, pg)
		moveOwnPage(t, pg, ph, moveTopFrom+"/a", "~/alice/home/sub/a")
		moveOwnPage(t, pg, ph, "~/alice/home/h", moveTopFrom+"/h")
		moveOwnHolds(t, pg, map[string]string{
			"~/alice/home/sub/a.md":           "![a](../_assets/a-2.png) ![b](/uploads/~alice/b.png) ![gone](/uploads/~alice/journal/gone.png)\n",
			"~/alice/home/_assets/a.png":      "home's a",
			"~/alice/home/_assets/a-2.png":    "journal's a",
			"~/alice/home/_assets/b.png":      "journal's b",
			"~/alice/journal/h.md":            "![h](/spaces/~alice/journal/_assets/h.png)\n",
			"~/alice/journal/_assets/h.png":   "home's h",
			"~/alice/journal/_assets/a.png":   "journal's a",
			"~/alice/home/_assets/h.png":      "home's h",
			"~/alice/home/_assets/gone.png":   "",
			"~/alice/journal/_assets/a-2.png": "",
		})
	})
}

// All pages of a private space, moved into the personal space, take the
// files they show along, each once; one no page shows stays.
func TestAMoveOfAllOfAnOwnSpacesPagesCopiesTheirFilesOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		pg := wiki(t, map[string]string{moveTopFrom + "/a": "![a](_assets/a.png)\n", moveTopFrom + "/f/b": "![a](../_assets/a.png)\n"})
		moveOwnFiles(t, pg, map[string]string{"~/alice/journal/_assets/a.png": "a", "~/alice/journal/_assets/none.png": "shown by none"})
		if _, err := moveTopMove(t, pg, "~/alice/home/old"); err != nil {
			t.Fatal(err)
		}
		moveOwnHolds(t, pg, map[string]string{
			"~/alice/home/old/a.md":         "![a](../_assets/a.png)\n",
			"~/alice/home/old/f/b.md":       "![a](../../_assets/a.png)\n",
			"~/alice/home/_assets/a.png":    "a",
			"~/alice/home/_assets/a-2.png":  "",
			"~/alice/home/_assets/none.png": "",
		})
	})
}

// A file the space a page enters holds already stays as the page links it,
// neither copied nor numbered, also where another file the page takes
// along has its name and bytes.
func TestAMoveLeavesTheFilesOfTheSpaceItEntersOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		text := "![j](/uploads/~alice/journal/a.png) ![h](/uploads/~alice/a.png?v=1) ![b](/spaces/~alice/_assets/b.png)\n"
		pg := wiki(t, map[string]string{moveTopFrom + "/a": text})
		moveOwnFiles(t, pg, map[string]string{
			"~/alice/journal/_assets/a.png": "same", "~/alice/home/_assets/a.png": "same", "~/alice/home/_assets/b.png": "b",
		})
		plan, err := pg.PlanUploads(map[string]string{moveTopFrom + "/a": "~/alice/home/a"})
		if want := []string{"~/alice/home/_assets/a.png:true"}; err != nil || !slices.Equal(copiesSaid(plan), want) {
			t.Errorf("copies %q, %v, want %q", copiesSaid(plan), err, want)
		}
		moveOwnPage(t, pg, sharedtest.HoldPages(t, pg), moveTopFrom+"/a", "~/alice/home/a")
		moveOwnHolds(t, pg, map[string]string{
			"~/alice/home/a.md":            "![j](/uploads/~alice/a.png) ![h](/uploads/~alice/a.png?v=1) ![b](/spaces/~alice/_assets/b.png)\n",
			"~/alice/home/_assets/a-2.png": "",
			"~/alice/home/_assets/b-2.png": "",
		})
	})
}

// Two files with the same name and bytes, of two spaces of alice's, are both
// the one there already in the space the page enters.
func TestAMoveReusesOneFileThereForTwoOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		pg := wiki(t, map[string]string{moveTopFrom + "/a": "![j](_assets/a.png) ![h](/uploads/~alice/a.png)\n"})
		moveOwnFiles(t, pg, map[string]string{
			"~/alice/journal/_assets/a.png": "same", "~/alice/home/_assets/a.png": "same", "dev/_assets/a.png": "same",
		})
		from, to := moveTopFrom+"/a", "dev/a"
		if _, _, err := pg.RenamePageOp(sharedtest.HoldPages(t, pg), access.AsUser("alice"), from, to, "", yesTo(pg, access.AsUser("alice"), from, to)); err != nil {
			t.Fatal(err)
		}
		moveOwnHolds(t, pg, map[string]string{"dev/a.md": "![j](_assets/a.png) ![h](/uploads/dev/a.png)\n", "dev/_assets/a-2.png": ""})
	})
}

// A move between alice's own spaces copies nothing of a space that isn't
// hers alone: those links stay as written.
func TestAMoveBetweenOnesOwnSpacesCopiesNothingOfOthersOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		text := "![d](/uploads/dev/s.png) ![m](/_assets/s.png)\n"
		pg := wiki(t, map[string]string{moveTopFrom + "/a": text})
		moveOwnFiles(t, pg, map[string]string{"dev/_assets/s.png": "dev's", "main/_assets/s.png": "main's"})
		moveOwnPage(t, pg, sharedtest.HoldPages(t, pg), moveTopFrom+"/a", "~/alice/home/a")
		moveOwnHolds(t, pg, map[string]string{"~/alice/home/a.md": text, "~/alice/home/_assets/s.png": ""})
	})
}

// A file of the personal space whose deletion for good is certain, which
// its user reads no more, is copied nowhere, neither into another own space
// nor to other people's.
func TestAMoveCopiesNothingOfAHomeBeingDeleted(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	accesstest.WriteSpace(t, cn.Access, "~alice/atlas", "title = Atlas\n")
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Own("alice"), "h.png"), []byte("h"))
	from := layouttest.Private("alice", "journal", "x")
	movesPutFile(t, cn, from+".md", []byte("![h](/uploads/~alice/h.png)\n"))
	movesStoresRead(t, cn)
	targets := []string{layouttest.Private("alice", "atlas", "x"), layouttest.Space("dev", "x")}
	for _, to := range targets {
		if plan, err := cn.PlanUploads(map[string]string{from: to}); err != nil || len(plan.Copies) != 1 {
			t.Fatalf("before, to %s: %q, %v", to, copiesSaid(plan), err)
		}
	}
	s := cn.Settings()
	cn.Current.Store(s.WithSpaceBook(s.Spaces().WithGoing(map[place.Place]string{{Kind: place.OfUser, Name: "alice"}: "1"})))
	for _, to := range targets {
		if plan, err := cn.PlanUploads(map[string]string{from: to}); err != nil || len(plan.Copies) != 0 {
			t.Errorf("to %s: %q, %v", to, copiesSaid(plan), err)
		}
	}
}

// A move between alice's own spaces that can't take a file along is
// refused, naming what stops it, and leaves everything as it was: a file
// where the uploads' folder goes, a wiki that is full.
func TestAMoveBetweenOnesOwnSpacesThatCantCopyIsRefusedOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		for _, c := range []struct {
			name string
			stop func(pg *Pages)
			said string
		}{
			{"in the way", func(pg *Pages) { moveOwnFiles(t, pg, map[string]string{"~/alice/home/_assets": "raw"}) }, "is in the way there"},
			{"full", func(pg *Pages) {
				s := *pg.Settings()
				s.StorageMax = accesstest.UsedBytes(t, pg.Access, true) + 1
				pg.Current.Store(&s)
			}, "full"},
		} {
			pg := wiki(t, map[string]string{moveTopFrom + "/a": "![a](_assets/a.png)\n"})
			moveOwnFiles(t, pg, map[string]string{"~/alice/journal/_assets/a.png": "a file"})
			c.stop(pg)
			_, _, err := pg.RenamePageOp(sharedtest.HoldPages(t, pg), access.AsUser("alice"), moveTopFrom+"/a", "~/alice/home/a", "", "")
			if _, ok := refusal.RefusalOf(err); !ok || pagefiles.WrittenAnyway(err) || !strings.Contains(err.Error(), c.said) {
				t.Errorf("%s: %v", c.name, err)
			}
			moveOwnHolds(t, pg, map[string]string{
				"~/alice/journal/a.md": "![a](_assets/a.png)\n", "~/alice/journal/_assets/a.png": "a file",
				"~/alice/home/a.md": "", "~/alice/home/_assets/a.png": "",
			})
		}
	})
}

// A file, or the uploads' folder, that can't be read refuses a move between
// alice's own spaces, never moving the page with a link that shows nothing:
// everything is as it was, and once it can be read the move is made.
func TestAMoveBetweenOnesOwnSpacesOfAnUnreadableFileIsRefused(t *testing.T) {
	storeOnDiskOnly(t, "an upload its mode makes unreadable")
	t.Parallel()
	const from, to, kept = moveTopFrom + "/a", "~/alice/home/a", "~/alice/journal/_assets/a.png"
	for _, c := range []struct{ name, locked, there string }{
		{"the file", kept, ""},
		{"the file, one of its size there", kept, "a FILE"},
		{"the folder", "~/alice/journal/_assets", ""},
	} {
		pg := moveTopOnGit(t, map[string]string{from: "![a](_assets/a.png)\n"})
		moveOwnFiles(t, pg, map[string]string{kept: "a file"})
		if c.there != "" {
			moveOwnFiles(t, pg, map[string]string{"~/alice/home/_assets/a.png": c.there})
		}
		ph, locked := sharedtest.HoldPages(t, pg), filepath.Join(pg.Cfg.Data, filepath.FromSlash(c.locked))
		info, err := os.Stat(locked)
		if err != nil {
			t.Fatal(err)
		}
		unlock := func() { _ = os.Chmod(locked, info.Mode()) }
		t.Cleanup(unlock)
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		_, _, err = pg.RenamePageOp(ph, access.AsUser("alice"), from, to, "", "")
		unlock()
		if err == nil || pagefiles.WrittenAnyway(err) {
			t.Errorf("%s: %v", c.name, err)
		}
		moveOwnHolds(t, pg, map[string]string{from + ".md": "![a](_assets/a.png)\n", kept: "a file", to + ".md": "", "~/alice/home/_assets/a.png": c.there})
		moveOwnPage(t, pg, ph, from, to)
	}
}

// A move between alice's own spaces stopped once the copy and the page are
// in, the old page still there, is finished by the next start.
func TestAMoveBetweenOnesOwnSpacesStoppedHalfwayIsFinished(t *testing.T) {
	const from, to = moveTopFrom + "/a", "~/alice/home/a"
	pg := moveTopOnGit(t, map[string]string{from: "![a](_assets/a.png)\n"})
	moveOwnFiles(t, pg, map[string]string{"~/alice/journal/_assets/a.png": "a file"})
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if _, _, err := pg.RenamePageOp(sharedtest.HoldPages(t, pg), access.AsUser("alice"), from, to, "", ""); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	pg.Steps = nil
	moveOwnHolds(t, pg, map[string]string{from + ".md": "![a](_assets/a.png)\n", to + ".md": "![a](_assets/a.png)\n", "~/alice/home/_assets/a.png": "a file"})
	if err := pg.FinishSequences(context.Background()); err != nil {
		t.Fatal(err)
	}
	moveOwnHolds(t, pg, map[string]string{
		from + ".md": "", to + ".md": "![a](_assets/a.png)\n",
		"~/alice/home/_assets/a.png": "a file", "~/alice/journal/_assets/a.png": "a file",
	})
}

// A note of alice's appended to a page of another own space takes the files
// it shows along, as its move there does.
func TestANoteAppendedInAnotherOwnSpaceCopiesItsFilesOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		pg := wiki(t, map[string]string{moveTopFrom + "/a": "# A\n"})
		moveOwnFiles(t, pg, map[string]string{"~/alice/home/_assets/n.png": "note's", "~/alice/journal/_assets/n.png": "another"})
		ph, alice, text := sharedtest.HoldPages(t, pg), access.AsUser("alice"), "![n](/uploads/~alice/n.png)\n"
		note, err := pg.CreateQuicknote(ph, alice, "Idea", &text, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := pg.AppendQuicknote(ph, alice, note, moveTopFrom+"/a", "Idea", "", ""); err != nil {
			t.Fatal(err)
		}
		if got := accesstest.Text(pg.Access, moveTopFrom+"/a.md"); !strings.Contains(got, "![n](/uploads/~alice/journal/n-2.png)") {
			t.Errorf("the page reads %q", got)
		}
		moveOwnHolds(t, pg, map[string]string{"~/alice/journal/_assets/n-2.png": "note's", "~/alice/home/_assets/n.png": "note's", note + ".md": ""})
	})
}
