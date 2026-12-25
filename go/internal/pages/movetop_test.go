package pages

// Move folder… of a private space's own folder (docs/spec/spaces.md,
// Moving all of a private space's pages): its user's pages go, its home
// stays where Zonewiki wrote it, and every other space's own folder is
// refused as before.

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

const moveTopFrom = "~/alice/journal"

// moveTopOnEveryStore: run on git, a repository a space, and on the
// SQLite store where the build has it (the subtest "sqlite", which
// ./run.sh asks of the OnEveryStore tests alone). wiki makes the wiki of
// pages with a page x in main, dev and alice's home: alice in dev, bob in
// main alone, journal a private space of alice's. Not parallel:
// storetest.OpenerInUse() is the process's.
func moveTopOnEveryStore(t *testing.T, run func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages)) {
	t.Helper()
	t.Run("git", func(t *testing.T) { run(t, moveTopOnGit) })
	t.Run("sqlite", func(t *testing.T) {
		run(t, func(t *testing.T, pages map[string]string) *Pages {
			storetest.WrapStores(t, writersSQLiteOpen, "the SQLite store is in the build with the tag sqlitestore alone", func(s storage.Store) storage.Store { return s })
			pg := testPages(t, nil)
			pg.Cfg.Caps = storetest.OpenerInUse().Caps
			accesstest.Groups(t, pg.Access, nil, "alice:dev", "bob")
			accesstest.WriteSpace(t, pg.Access, "~alice/journal", "title = Journal\n")
			for slug, text := range moveTopPages(pages) {
				accesstest.ByHand(t, pg.Access, slug+".md", &text)
			}
			return pg
		})
	})
}

// moveTopOnGit: moveTopOnEveryStore's wiki on git.
func moveTopOnGit(t *testing.T, pages map[string]string) *Pages {
	t.Helper()
	return movedLinksSaidWiki(t, moveTopPages(pages))
}

// moveTopPages: pages, and a page x in main, dev and alice's home.
func moveTopPages(pages map[string]string) map[string]string {
	all := map[string]string{"main/x": "# X\n", "dev/x": "# X\n", "~/alice/home/x": "# X\n"}
	maps.Copy(all, pages)
	return all
}

// moveTopMove: alice's move of her journal's folder to to, asked and said
// yes to as the door does; the slugs that moved.
func moveTopMove(t *testing.T, pg *Pages, to string) (map[string]string, error) {
	t.Helper()
	alice := access.AsUser("alice")
	moves, _, _, err := pg.MoveFolderOp(sharedtest.HoldPages(t, pg), alice, moveTopFrom, to, "", folderYes(pg, alice, moveTopFrom, to))
	moved := map[string]string{}
	for _, m := range moves {
		moved[m[0]] = m[1]
	}
	return moved, err
}

// moveTopHolds: whether each page is there, as want says.
func moveTopHolds(t *testing.T, pg *Pages, want map[string]bool) {
	t.Helper()
	for slug, there := range want {
		if got := accesstest.Text(pg.Access, slug+".md") != ""; got != there {
			t.Errorf("%s there: %v, want %v", slug, got, there)
		}
	}
}

// Every page of alice's private space goes, into a folder of dev or into
// its top, asked first with who will see them, nothing moved before.
func TestMoveTopTakesEveryPageOfOnesOwnPrivateSpaceOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		for to, landed := range map[string]string{"dev/journal": "dev/journal/", "dev": "dev/"} {
			t.Run(strings.ReplaceAll(to, "/", "-"), func(t *testing.T) {
				pg := wiki(t, map[string]string{moveTopFrom + "/a": "# A\n", moveTopFrom + "/trips/b": "# B\n"})
				_, err := pg.CheckFolderMove(access.AsUser("alice"), moveTopFrom, to, "")
				var ask *shared.AskError
				if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "2 pages") || !strings.Contains(ask.Text(), "@dev") {
					t.Fatalf("the move asks %v, want its 2 pages and who will see them (@dev)", err)
				}
				moveTopHolds(t, pg, map[string]bool{moveTopFrom + "/a": true, moveTopFrom + "/trips/b": true, landed + "a": false})
				if _, err := moveTopMove(t, pg, to); err != nil {
					t.Fatal(err)
				}
				moveTopHolds(t, pg, map[string]bool{moveTopFrom + "/a": false, moveTopFrom + "/trips/b": false, landed + "a": true, landed + "trips/b": true})
				if pg.PrivateSpaceTitle(access.AsUser("alice"), "journal") != "Journal" {
					t.Error("the emptied space is gone")
				}
			})
		}
	})
}

// The space's home stays where it is as Zonewiki wrote it, under
// today's title or an earlier one, and is in no target's way; one its
// user changed goes along, and is refused where the target has one.
func TestMoveTopLeavesTheHomeZonewikiWroteOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		written, changed := access.PrivateSpaceHomeText("Journal"), access.PrivateSpaceHomeText("Journal")+"- [[a]]\n"
		for name, c := range map[string]struct {
			home, to string
			stays    bool
			inTheWay string // the page the refusal names; "" where the move goes
		}{
			"as written":                 {written, "dev/journal", true, ""},
			"as written, to a top":       {written, "dev", true, ""},
			"written with another title": {access.PrivateSpaceHomeText("My old title"), "dev", true, ""},
			"changed":                    {changed, "dev/journal", false, ""},
			"changed, to a top":          {changed, "dev", false, "dev/index"},
		} {
			t.Run(name, func(t *testing.T) {
				pg := wiki(t, map[string]string{moveTopFrom + "/index": c.home, moveTopFrom + "/a": "# A\n", "dev/index": "# Dev\n"})
				moved, err := moveTopMove(t, pg, c.to)
				if c.inTheWay != "" {
					if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedExists || !strings.Contains(err.Error(), c.inTheWay) {
						t.Errorf("the move: %v, want refused naming %s", err, c.inTheWay)
					}
					moveTopHolds(t, pg, map[string]bool{moveTopFrom + "/index": true, moveTopFrom + "/a": true})
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if home := moved[moveTopFrom+"/index"]; (home == "") != c.stays || moved[moveTopFrom+"/a"] != c.to+"/a" {
					t.Errorf("moved %v, the home stays %v", moved, c.stays)
				}
				moveTopHolds(t, pg, map[string]bool{moveTopFrom + "/index": c.stays, moveTopFrom + "/a": false, c.to + "/a": true})
			})
		}
	})
}

// A private space with no page but the home Zonewiki wrote has nothing
// to move, and says so by its title.
func TestMoveTopRefusesASpaceOfItsHomeAloneOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		pg := wiki(t, map[string]string{moveTopFrom + "/index": access.PrivateSpaceHomeText("Journal")})
		_, err := pg.CheckFolderMove(access.AsUser("alice"), moveTopFrom, "dev/journal", "")
		if want := "Nothing was moved: Journal holds no page but its home"; err == nil || err.Error() != want {
			t.Errorf("the move: %v, want %q", err, want)
		}
	})
}

// A guide in it goes where alice may write a guide, dev when she owns
// it; where she only writes, the whole move is refused.
func TestMoveTopTakesAGuideWhereItsMoverWritesGuidesOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		for role, goes := range map[string]bool{"owns": true, "writes": false} {
			t.Run(role, func(t *testing.T) {
				pg := wiki(t, map[string]string{moveTopFrom + "/AGENTS": "# Guide\n", moveTopFrom + "/a": "# A\n"})
				accesstest.WriteSpace(t, pg.Access, "dev", "members = alice:"+role+", bob:owns\n")
				_, err := moveTopMove(t, pg, "dev")
				if (err == nil) != goes {
					t.Errorf("the move with a guide: %v, want it to go: %v", err, goes)
				}
				moveTopHolds(t, pg, map[string]bool{"dev/AGENTS": goes, "dev/a": goes, moveTopFrom + "/a": !goes})
			})
		}
	})
}

// What no page shows stays in the space, its user's alone: an upload and
// the space's task lists.
func TestMoveTopLeavesFilesNoPageShowsAndTheListsOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		pg := wiki(t, map[string]string{moveTopFrom + "/a": "# A\n"})
		for _, rel := range []string{"_assets/kept.png", "_tasks/lists.json"} {
			accesstest.PutFile(t, pg.Access, moveTopFrom+"/"+rel, []byte("{}"))
		}
		if _, err := moveTopMove(t, pg, "dev"); err != nil {
			t.Fatal(err)
		}
		for _, rel := range []string{"_assets/kept.png", "_tasks/lists.json"} {
			if _, err := os.Stat(filepath.Join(pg.Cfg.Data, filepath.FromSlash(moveTopFrom), rel)); err != nil {
				t.Errorf("%s in the space: %v", rel, err)
			}
			if _, err := os.Stat(filepath.Join(pg.Cfg.Data, "dev", rel)); err == nil {
				t.Errorf("%s went to dev", rel)
			}
		}
	})
}

// A move stopped between the two stores (git) is finished by the next
// start: the pages gone from the space, its untouched home still there.
func TestMoveTopStoppedBetweenTheStoresIsFinished(t *testing.T) {
	pg := moveTopOnGit(t, map[string]string{
		moveTopFrom + "/index": access.PrivateSpaceHomeText("Journal"), moveTopFrom + "/a": "# A\n"})
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if _, err := moveTopMove(t, pg, "dev"); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	moveTopHolds(t, pg, map[string]bool{moveTopFrom + "/a": true, "dev/a": true})
	pg.Steps = nil
	if err := pg.FinishSequences(context.Background()); err != nil {
		t.Fatal(err)
	}
	moveTopHolds(t, pg, map[string]bool{moveTopFrom + "/a": false, "dev/a": true, moveTopFrom + "/index": true, "dev/index": false})
}

// Every other space's own folder is refused as before, in the same words
// whether it is there or not: a made space's, the personal space's, a
// user's, another user's private space's, a closed one's, and one's own
// to a connection without one's Private.
func TestMoveTopRefusesEveryOtherSpacesFolderOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		pg := wiki(t, map[string]string{moveTopFrom + "/a": "# A\n"})
		refused := func(who access.Asker, folder string) {
			t.Helper()
			_, err := pg.CheckFolderMove(who, folder, "main/out", "")
			if want := msgFolderSpaceTop.With(folder).String(); err == nil || err.Error() != want {
				t.Errorf("%+v moves %s: %v, want %q", who, folder, err, want)
			}
		}
		alice, bob := access.AsUser("alice"), access.AsUser("bob")
		for _, folder := range []string{"dev", "main", "~/alice", "~/alice/home", "~/alice/nope", "~/bob/journal"} {
			refused(alice, folder)
		}
		refused(bob, moveTopFrom)
		refused(bob, "~/alice/nope")
		refused(access.Asker{Name: "alice", NoPrivate: true}, moveTopFrom)
		accesstest.WriteSpace(t, pg.Access, "~alice/journal", "title = Journal\nended = yes\n")
		refused(alice, moveTopFrom)
	})
}

// A home that can't be read refuses the move, nothing moved: whether it
// is the one Zonewiki wrote, which stays, can't be told.
func TestMoveTopRefusesAHomeItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "a file without permission")
	pg := moveTopOnGit(t, map[string]string{moveTopFrom + "/index": access.PrivateSpaceHomeText("Journal"), moveTopFrom + "/a": "# A\n"})
	if err := os.Chmod(filepath.Join(pg.Cfg.Data, filepath.FromSlash(moveTopFrom), "index.md"), 0); err != nil {
		t.Fatal(err)
	}
	pages, err := pg.movingPages(t.Context(), access.AsUser("alice"), moveTopFrom)
	if want := msgFolderMoveUnread.With(moveTopFrom).String(); err == nil || err.Error() != want || pages != nil {
		t.Errorf("the pages that go: %v, %v; want refused: %q", pages, err, want)
	}
	if _, err := moveTopMove(t, pg, "dev"); err == nil {
		t.Error("the move goes ahead")
	}
	moveTopHolds(t, pg, map[string]bool{moveTopFrom + "/a": true, "dev/a": false})
}

// Where whether the home stayed can't be told, it is said to have stayed.
func TestEmptiedSpaceSaysTheHomeStayedWhereItCantTell(t *testing.T) {
	storeOnDiskOnly(t, "a folder without permission")
	pg := moveTopOnGit(t, map[string]string{moveTopFrom + "/a": "# A\n"})
	alice, folder := access.AsUser("alice"), filepath.Join(pg.Cfg.Data, filepath.FromSlash(moveTopFrom))
	if got := pg.EmptiedSpace(alice, moveTopFrom, nil); got != "space" {
		t.Errorf("without a home: %q, want space", got)
	}
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(folder, 0o777) }()
	if got := pg.EmptiedSpace(alice, moveTopFrom, nil); got != "home" {
		t.Errorf("in a folder that can't be looked into: %q, want home", got)
	}
}

// Only a private space's home stays: another folder's index goes with it,
// whatever it says.
func TestMoveFolderTakesAnIndexWithAPrivateHomesText(t *testing.T) {
	pg := moveTopOnGit(t, map[string]string{moveTopFrom + "/trips/index": access.PrivateSpaceHomeText("Trips"), moveTopFrom + "/trips/a": "# A\n"})
	pages, err := pg.movingPages(t.Context(), access.AsUser("alice"), moveTopFrom+"/trips")
	if err != nil || len(pages) != 2 {
		t.Errorf("the pages that go: %v, %v; want the index and a", pages, err)
	}
}

// Text not in the history yet, of a page in the space or of one of dev that
// links there, is committed first; where that commit fails, the move into
// a space's top or a folder of it is refused with nothing written.
func TestMoveTopRefusesWhereADraftCantBeCommittedFirst(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		for _, draft := range []struct{ slug, by, text string }{
			{moveTopFrom + "/a", "alice", "# A\n\ntyped\n"},
			{"dev/x", "bob", "# X\n\n[[/~/alice/journal/a]] bob's\n"},
		} {
			for _, to := range []string{"dev", "dev/journal"} {
				pg := wiki(t, map[string]string{moveTopFrom + "/a": "# A\n", moveTopFrom + "/b": "# B\n"})
				accesstest.LandDraft(t, pg.Access, draft.by, draft.slug+".md", draft.text)
				was := map[string]string{moveTopFrom + "/a": accesstest.Text(pg.Access, moveTopFrom+"/a.md"), moveTopFrom + "/b": "# B\n", "dev/x": accesstest.Text(pg.Access, "dev/x.md")}
				commits := 0
				pg.Steps = func(step store.Step, _ store.Landing) error {
					if step != store.StepCommit {
						return nil
					}
					if commits++; commits == 1 {
						return errors.New("the commit failed")
					}
					return nil
				}
				if _, err := moveTopMove(t, pg, to); err == nil || pagefiles.WrittenAnyway(err) || commits == 0 {
					t.Errorf("%s to %s: %v after %d commits, want refused at the first", draft.slug, to, err, commits)
				}
				if was[draft.slug] != draft.text {
					t.Fatalf("%s isn't a draft: %q", draft.slug, was[draft.slug])
				}
				for slug, text := range was {
					if got := accesstest.Text(pg.Access, slug+".md"); got != text {
						t.Errorf("%s to %s: %s holds %q, want %q", draft.slug, to, slug, got, text)
					}
				}
				moveTopHolds(t, pg, map[string]bool{to + "/a": false, to + "/b": false})
			}
		}
	})
}

// No folder's name given is refused saying that one is wanted.
func TestMoveFolderToNoNameAsksForOne(t *testing.T) {
	pg := moveTopOnGit(t, map[string]string{"main/f/a": "# A\n", moveTopFrom + "/a": "# A\n"})
	for _, folder := range []string{"main/f", moveTopFrom} {
		if _, err := pg.CheckFolderMove(access.AsUser("alice"), folder, "", ""); err == nil || err.Error() != "Nothing was moved: give the name of the folder the pages are to go to" {
			t.Errorf("%s to no folder: %v", folder, err)
		}
	}
}
