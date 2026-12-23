package pages

// The writes' targets through the name gate (nameRefusal, design
// 6e-probe) on the probe's places (probetest): one who doesn't see a
// place is refused alike whether it is made, listed or absent, and the
// store isn't asked of it.

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/probetest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// nameRefusalPages: a test's Pages holding the probe's places
// (probetest.Lay) on SpaceStores with git, a folder main/sub with a page
// to move, and the probe's look set as its store's.
func nameRefusalPages(t *testing.T) (*Pages, *probetest.Probe) {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store is never split")
	}
	pg := testPages(t, nil)
	s := pg.Settings()
	s.Users = map[string]*people.User{}
	for _, name := range probetest.Users() {
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
	}
	s.JoinGroups()
	var keys []storage.StoreKey
	for _, k := range probetest.Lay(t, pg.Cfg.Data, func(name, text string) { writeSpace(t, pg, name, text) }) {
		keys = append(keys, storage.StoreKey(k))
	}
	sub := filepath.Join(pg.Cfg.Data, "main", "sub", "p.md")
	if err := os.MkdirAll(filepath.Dir(sub), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sub, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	pg.SplitStores(place.SpaceStores, keys)
	pg.Cfg.Caps.History = true
	if err := pg.GitSetup(); err != nil {
		t.Fatal(err)
	}
	pr := probetest.New(t)
	pg.Routed = pr.Routed
	return pg, pr
}

// TestAWriteToAnUnseenPlaceIsRefusedAlike: for bob, in none of the
// probe's places, and alice's connection given the main space alone, each
// write's target in a place of a triple (a page renamed or made there, a
// folder moved there or from there, an import, a note; a home's door is
// spaces' TestAGroupHomeOfAnUnseenSpaceIsRefusedAlike) is refused
// in one kind and one text at the three states once the place's name is
// swapped, the store not asked of any, and nothing appears at the listed
// or absent places; alice, who reads zqread alone, is told why she
// writes nothing there.
//
// So too where the wiki's stores are read from its folders (unmadeDoorsPages),
// its listed places stores a first write makes, whose pages have names
// before any write (6e-unmade, check F1).
func TestAWriteToAnUnseenPlaceIsRefusedAlike(t *testing.T) {
	for what, pages := range map[string]func(*testing.T) (*Pages, *probetest.Probe){"split": nameRefusalPages, "taken": unmadeDoorsPages} {
		t.Run(what, func(t *testing.T) { nameRefusalAlike(t, pages) })
	}
}

// nameRefusalAlike: TestAWriteToAnUnseenPlaceIsRefusedAlike on the Pages
// pages gives.
func nameRefusalAlike(t *testing.T, pages func(*testing.T) (*Pages, *probetest.Probe)) {
	pg, pr := pages(t)
	at := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	writes := map[string]func(who access.Asker, f string) error{
		"rename": func(who access.Asker, f string) error {
			_, _, err := pg.CheckRename(who, "main/sub/p", f+"/x", "")
			return err
		},
		"move a folder there": func(who access.Asker, f string) error {
			_, err := pg.checkFolderPages(who, "main/sub", f+"/moved", "")
			return err
		},
		"move a folder from there": func(who access.Asker, f string) error {
			_, err := pg.checkFolderPages(who, f, "main/moved", "")
			return err
		},
		"new page": func(who access.Asker, f string) error {
			_, err := pg.pageToWrite(who, PageWrite{Slug: f + "/x", Text: "# X\n", IsNew: true})
			return err
		},
		"import": func(who access.Asker, f string) error {
			_, err := pg.checkImportFolder(who, f+"/imported")
			return err
		},
		"note": func(who access.Asker, f string) error {
			_, _, err := pg.freeNoteName(who, f+"/", "n", "N", at)
			return err
		},
		"move a note there by a note's name": func(who access.Asker, f string) error {
			return pg.CheckQuicknoteMove(who, "main/sub/p", f+"/2026-01-01_00-00-00_x", "")
		},
	}
	for what, write := range writes {
		for _, who := range []access.Asker{probetest.Bob, probetest.Narrowed} {
			for _, tr := range probetest.Triples {
				var said [3]string
				pr.Unseen(func() {
					for i, f := range tr.States() {
						err := write(who, f)
						r, ok := refusal.RefusalOf(err)
						if !ok {
							t.Errorf("%s, %v, %s: %v, not a refusal", what, who, f, err)
							continue
						}
						said[i] = fmt.Sprintf("%v %s", r.Kind, probetest.Swap(err.Error()))
					}
				})
				if said[0] != said[1] || said[0] != said[2] {
					t.Errorf("%s, %v: told apart:\n%q", what, who, said)
				}
			}
		}
	}
	for _, f := range []string{probetest.Spaces.Unmade, probetest.Spaces.Absent, probetest.Private.Unmade, probetest.Private.Absent, probetest.Homes.Unmade, probetest.Homes.Absent} {
		if _, err := os.Lstat(filepath.Join(pg.Cfg.Data, filepath.FromSlash(f))); err == nil {
			t.Errorf("%s appeared", f)
		}
	}
	for what, write := range map[string]func() error{
		"rename": func() error { return pg.CheckTarget(probetest.Alice, "main/sub/p", probetest.ReadOnly+"/x", "") },
		"new page": func() error {
			_, err := pg.pageToWrite(probetest.Alice, PageWrite{Slug: probetest.ReadOnly + "/x", IsNew: true})
			return err
		},
	} {
		if r, ok := refusal.RefusalOf(write()); !ok || r.Kind != refusal.RefusedReadOnly {
			t.Errorf("%s into %s, alice reading it: %v", what, probetest.ReadOnly, write())
		}
	}
}

// A folder of a place alice is in but whose store can't be judged
// (NameUnkept: zqlist, listed with no store) is told the same as the
// source of a folder move as it is as the target, the store's answer,
// not "no folder" (review R5).
func TestAnUnjudgedFolderIsToldAlikeAsSourceAndTarget(t *testing.T) {
	pg, _ := nameRefusalPages(t)
	f := probetest.Spaces.Unmade + "/f"
	_, from := pg.checkFolderPages(probetest.Alice, f, "main/moved", "")
	_, to := pg.checkFolderPages(probetest.Alice, "main/sub", f, "")
	rf, okf := refusal.RefusalOf(from)
	rt, okt := refusal.RefusalOf(to)
	if !okf || !okt || rf.Kind != rt.Kind || from.Error() != to.Error() {
		t.Errorf("from %s: %v; to it: %v", f, from, to)
	}
}
