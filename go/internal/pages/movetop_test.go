package pages

// Move folder… of a private space's own folder (docs/spec/spaces.md,
// Moving all of a private space's pages): its user's pages go, its home
// stays where Zonewiki wrote it, and every other space's own folder is
// refused as before.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

const moveTopFrom = "~/alice/journal"

// moveTopOnStores: run on the wiki of pages with a page x in main, dev
// and alice's home, kept in a repository a space on git, and in the
// SQLite store where the build has it: alice in dev, bob in main alone,
// journal a private space of alice's. Not parallel: store.OpenerInUse()
// is the process's.
func moveTopOnStores(t *testing.T, pages map[string]string, run func(t *testing.T, pg *Pages)) {
	t.Helper()
	with := func() map[string]string {
		all := map[string]string{"main/x": "# X\n", "dev/x": "# X\n", "~/alice/home/x": "# X\n"}
		for slug, text := range pages {
			all[slug] = text
		}
		return all
	}
	t.Run("git", func(t *testing.T) { run(t, movedLinksSaidWiki(t, with())) })
	t.Run("sqlite", func(t *testing.T) {
		x4WrapStores(t, "the SQLite store is in the build with the tag sqlitestore alone", func(s storage.Store) storage.Store { return s })
		pg := testPages(t, nil)
		pg.Cfg.Caps = store.OpenerInUse().Caps
		withGroups(t, pg, nil, "alice:dev", "bob")
		writeSpace(t, pg, "~alice/journal", "title = Journal\n")
		for slug, text := range with() {
			storeByHand(t, pg, slug+".md", &text)
		}
		run(t, pg)
	})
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
		if got := storePage(pg, slug+".md") != ""; got != there {
			t.Errorf("%s there: %v, want %v", slug, got, there)
		}
	}
}

// Every page of alice's private space goes, into a folder of dev or into
// its top, asked first with who will see them, nothing moved before.
func TestMoveTopTakesEveryPageOfOnesOwnPrivateSpace(t *testing.T) {
	for to, landed := range map[string]string{"dev/journal": "dev/journal/", "dev": "dev/"} {
		t.Run(strings.ReplaceAll(to, "/", "-"), func(t *testing.T) {
			moveTopOnStores(t, map[string]string{moveTopFrom + "/a": "# A\n", moveTopFrom + "/trips/b": "# B\n"}, func(t *testing.T, pg *Pages) {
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
		})
	}
}

// The space's home stays where it is as Zonewiki wrote it, under
// today's title or an earlier one, and is in no target's way; one its
// user changed goes along, and is refused where the target has one.
func TestMoveTopLeavesTheHomeZonewikiWrote(t *testing.T) {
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
			moveTopOnStores(t, map[string]string{moveTopFrom + "/index": c.home, moveTopFrom + "/a": "# A\n", "dev/index": "# Dev\n"}, func(t *testing.T, pg *Pages) {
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
		})
	}
}

// A private space with no page but the home Zonewiki wrote has nothing
// to move, and says so by its title.
func TestMoveTopRefusesASpaceOfItsHomeAlone(t *testing.T) {
	moveTopOnStores(t, map[string]string{moveTopFrom + "/index": access.PrivateSpaceHomeText("Journal")}, func(t *testing.T, pg *Pages) {
		_, err := pg.CheckFolderMove(access.AsUser("alice"), moveTopFrom, "dev/journal", "")
		if want := "Nothing was moved: Journal holds no page but its home"; err == nil || err.Error() != want {
			t.Errorf("the move: %v, want %q", err, want)
		}
	})
}

// A guide in it goes where alice may write a guide, dev when she owns
// it; where she only writes, the whole move is refused.
func TestMoveTopTakesAGuideWhereItsMoverWritesGuides(t *testing.T) {
	for role, goes := range map[string]bool{"owns": true, "writes": false} {
		t.Run(role, func(t *testing.T) {
			moveTopOnStores(t, map[string]string{moveTopFrom + "/AGENTS": "# Guide\n", moveTopFrom + "/a": "# A\n"}, func(t *testing.T, pg *Pages) {
				writeSpace(t, pg, "dev", "members = alice:"+role+", bob:owns\n")
				_, err := moveTopMove(t, pg, "dev")
				if (err == nil) != goes {
					t.Errorf("the move with a guide: %v, want it to go: %v", err, goes)
				}
				moveTopHolds(t, pg, map[string]bool{"dev/AGENTS": goes, "dev/a": goes, moveTopFrom + "/a": !goes})
			})
		})
	}
}

// What no page shows stays in the space, its user's alone: an upload and
// the space's task lists.
func TestMoveTopLeavesFilesNoPageShowsAndTheLists(t *testing.T) {
	moveTopOnStores(t, map[string]string{moveTopFrom + "/a": "# A\n"}, func(t *testing.T, pg *Pages) {
		for _, rel := range []string{"_assets/kept.png", "_tasks/lists.json"} {
			putFile(t, pg, moveTopFrom+"/"+rel, []byte("{}"))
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
	pg := movedLinksSaidWiki(t, map[string]string{"main/x": "# X\n", "dev/x": "# X\n", "~/alice/home/x": "# X\n",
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
func TestMoveTopRefusesEveryOtherSpacesFolder(t *testing.T) {
	moveTopOnStores(t, map[string]string{moveTopFrom + "/a": "# A\n"}, func(t *testing.T, pg *Pages) {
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
		writeSpace(t, pg, "~alice/journal", "title = Journal\nended = yes\n")
		refused(alice, moveTopFrom)
	})
}
