package access

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// guidePartsPages: a page and a guide, which pulls in style, in each place.
var guidePartsPages = map[string]string{
	"main/b": "# B\n", "main/notes/AGENTS": "@style.md\n", "main/notes/style": "# Style\n",
	"dev/AGENTS": "@style.md\n", "dev/b": "# B\n", "dev/style": "# Style\n",
	"zeta/AGENTS": "@style.md\n", "zeta/b": "# B\n", "zeta/style": "# Style\n",
	"~/alice/home/b": "# B\n", "~/alice/plans/b": "# B\n", "~/bob/home/b": "# B\n",
}

// guidePartsWiki: alice edits in zeta, bob in dev and zeta, carol owns
// both, dana is an admin in neither; guidePartsPages in it, with git's
// history where the wiki is kept on it.
func guidePartsWiki(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, guidePartsPages)
	configAccessTake(t, ac, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("carol", "")+entriesUser("dana", "role = admin\n"))
	writeSpace(t, ac, "dev", "members = bob, carol:owns\n")
	writeSpace(t, ac, "zeta", "members = alice, bob, carol:owns\n")
	writeSpace(t, ac, "~alice/plans", "title = Plans\n")
	storetest.GitOn(t, ac.Store)
	return ac
}

// guidePartsWrites: which of guidePartsPages each user writes, the guides
// read anew.
func guidePartsWrites(ac *Access) map[string]bool {
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "AGENTS.md")})
	out := map[string]bool{}
	for _, user := range []string{"alice", "bob", "carol", "dana"} {
		for slug := range guidePartsPages {
			out[user+" "+slug] = ac.CanWrite(AsUser(user), slug)
		}
	}
	return out
}

// guidePartsUnlisted: the folder of a store can't be listed from now on:
// on git it can't be read, in the SQLite store the row of its page b is damaged.
func guidePartsUnlisted(t *testing.T, ac *Access, folder string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		seenStoresDamage(t, ac, folder+"/b.md")
		return
	}
	shut := filepath.Join(ac.Cfg.Data, filepath.FromSlash(folder))
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
}

// A space that can't be listed takes writes only from who sees it and
// doesn't write its guides: every other answer, of who doesn't see it, of
// who does about the other places, of an admin, is the one before.
func TestGuidePartsAnUnlistedSpaceStopsItsOwnAlone(t *testing.T) {
	for _, c := range []struct {
		folder string
		lost   []string // the writes refused now
	}{
		{"dev", []string{"bob dev/b"}},
		{"zeta", []string{"alice zeta/b", "bob zeta/b"}},
		{"main", []string{"alice main/b", "bob main/b", "carol main/b"}},
		{"~/alice/plans", nil}, // hers, whose guides she writes
	} {
		t.Run(strings.ReplaceAll(c.folder, "/", "_"), func(t *testing.T) {
			ac := guidePartsWiki(t)
			before := guidePartsWrites(ac)
			for _, w := range slices.Concat(c.lost, []string{"alice main/b", "alice zeta/b", "bob dev/b", "carol dev/b", "dana main/b", "alice ~/alice/plans/b"}) {
				if !before[w] {
					t.Fatalf("all listed, refused: %s", w)
				}
			}
			for _, w := range []string{"alice zeta/style", "bob dev/style", "alice dev/b", "dana dev/b", "dana zeta/b"} {
				if before[w] {
					t.Fatalf("all listed, written: %s", w)
				}
			}
			guidePartsUnlisted(t, ac, c.folder)
			var lost []string
			for w, now := range guidePartsWrites(ac) {
				switch {
				case now && !before[w]:
					t.Errorf("written only since %s can't be listed: %s", c.folder, w)
				case !now && before[w]:
					lost = append(lost, w)
				}
			}
			slices.Sort(lost)
			if !slices.Equal(lost, c.lost) {
				t.Errorf("refused since %s can't be listed: %q; want %q", c.folder, lost, c.lost)
			}
		})
	}
}

// Broken git objects of a space leave its pages listed and its guides
// read: no one's writes change.
func TestGuidePartsBrokenObjectsStopNoGuide(t *testing.T) {
	accessOnDiskOnly(t, "git's objects")
	ac := guidePartsWiki(t)
	before := guidePartsWrites(ac)
	objects := filepath.Join(ac.Cfg.Data, "dev", ".git", "objects")
	if err := os.Rename(objects, objects+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o777); err != nil {
		t.Fatal(err)
	}
	for w, now := range guidePartsWrites(ac) {
		if now != before[w] {
			t.Errorf("%s: written %v, before %v", w, now, before[w])
		}
	}
}

// guidePartsReading: the reading of a listing that answers each folder's
// error of fails, "" the whole wiki's.
func guidePartsReading(ac *Access, fails map[string]error) GuideReading {
	r := guideReader{ac: ac, placeOf: ac.PlaceOf}
	r.keepListing(func(in storage.Scope) error {
		if in.Covers("main/x") && in.Covers("dev/x") {
			return fails[""]
		}
		for folder, err := range fails {
			if folder != "" && in.Covers(folder+"/x") {
				return err
			}
		}
		return nil
	}, func(string) bool { return false })
	return r.reading(nil, nil, nil)
}

// A part whose listing fails, or skips an entry it doesn't name, is unread
// alone; so is a folder it names. Where the parts can't be told every
// place is unread.
func TestGuidePartsKeepsWhatAPartMissed(t *testing.T) {
	ac := guidePartsWiki(t)
	dev, zeta := ac.PlaceOf("dev/x"), ac.PlaceOf("zeta/x")
	failed := errors.New("the listing failed")
	unnamed := fmt.Errorf("dev: %w", &storage.Skipped{Entries: []string{"x: denied"}})
	folder := &storage.Skipped{Entries: []string{"dev/a: denied"}, Folders: []string{"dev/a"}}
	for _, whole := range []error{failed, unnamed} {
		for _, part := range []error{failed, unnamed, folder} {
			if g := guidePartsReading(ac, map[string]error{"": whole, "dev": part}); !g.unread(dev) || g.unread(zeta) {
				t.Errorf("the whole: %v; dev: %v: dev unread %v, zeta %v", whole, part, g.unread(dev), g.unread(zeta))
			}
		}
		if g := guidePartsReading(ac, map[string]error{"": whole}); g.unreadAny() {
			t.Errorf("the whole: %v; every part listed, yet some unread", whole)
		}
	}
	none := testAccess(t, nil)
	none.SplitStores(place.OneStore, nil)
	if g := guidePartsReading(none, map[string]error{"": failed}); !g.unread(dev) || !g.unread(zeta) {
		t.Error("no parts told, yet a place read")
	}
}

// Every place a page may be in lies in one part: the main space, a made
// space, one ended, one whose file can't be read, a personal space and a
// private one, closed too.
func TestEveryPartHoldsEveryPlaceOnce(t *testing.T) {
	ac := guidePartsWiki(t)
	writeSpace(t, ac, "gone", "members = carol:owns\nended = yes\n")
	writeSpace(t, ac, "torn", "members = carol:owns\n")
	writeSpace(t, ac, "~alice/shut", "title = Shut\nended = yes\n")
	torn := ac.StatePath("spaces", "torn")
	if err := os.Chmod(torn, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(torn, 0o600) })
	ac.TakeSpacesNow()
	storetest.GitOn(t, ac.Store, "gone", "torn", "~/alice/shut", "~/dana/home") // a store no page is in yet
	parts, err := ac.EveryPart()
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"main", "dev", "gone", "torn", "~/alice/home", "~/alice/plans", "~/alice/shut", "~/dana/home"} {
		var in []string
		for _, p := range parts {
			if storage.Under(p).Covers(folder + "/x") {
				in = append(in, p)
			}
		}
		if len(in) != 1 {
			t.Errorf("%s lies in the parts %q of %q; want one", folder, in, parts)
		}
	}
}

// Where the parts can't be told it is the error, never fewer: another
// layout's, and in the SQLite store the spaces' files not listed, where
// then every place's guides are unread.
func TestEveryPartUntoldIsAnError(t *testing.T) {
	if store.OpenerInUse() != nil {
		ac := guidePartsWiki(t)
		dir := ac.StatePath("spaces")
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		configAccessTake(t, ac, entriesUser("alice", "")) // the files read again
		if parts, err := ac.EveryPart(); err == nil {
			t.Errorf("the spaces' files not listed: %q, no error", parts)
		}
		guidePartsUnlisted(t, ac, "dev")
		if g := ac.spaceGuidesReading(); !g.unread(place.Everyone()) {
			t.Error("the parts can't be told, yet the main space's guides are read")
		}
	}
	none := testAccess(t, nil)
	none.SplitStores(place.OneStore, nil)
	if parts, err := none.EveryPart(); err == nil {
		t.Errorf("the layout before: %q, no error", parts)
	}
}
