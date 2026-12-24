package access

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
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
	configAccessTake(t, ac, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", "")+storetest.EntriesUser("carol", "")+storetest.EntriesUser("dana", "role = admin\n"))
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
	if storetest.KeptWhole() {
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
			before, read := guidePartsWrites(ac), ac.SpaceGuidesReading()
			if len(read.steps) != 3 || read.unreadAny() {
				t.Fatalf("all listed: the guides pull in %v, unread %v", read.steps, read.unreadAny())
			}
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
			now := ac.SpaceGuidesReading()
			if now.unlisted != nil || len(now.failedIn) > 0 || !slices.Equal(now.unlistedIn, []string{c.folder}) {
				t.Errorf("unread: %q, in %v, all %v; want %s alone", now.unlistedIn, now.failedIn, now.unlisted, c.folder)
			}
			for file, step := range read.steps {
				if in := strings.HasPrefix(file, filepath.Join(ac.WikiRoot(), filepath.FromSlash(c.folder))+string(filepath.Separator)); !in && now.steps[file] != step {
					t.Errorf("%s, pulled in at step %d before, at %d now", file, step, now.steps[file])
				}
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

// guidePartsUntold: a wiki whose parts can't be told: its folder just
// taken, its stores not scanned yet; in the SQLite store its spaces' files
// not listed.
func guidePartsUntold(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, nil)
	if !storetest.KeptWhole() {
		mustDo(t, ac.TakeFolder(ac.Cfg))
		return ac
	}
	dir := ac.StatePath("spaces")
	mustDo(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	configAccessTake(t, ac, storetest.EntriesUser("alice", "")) // the files read again
	return ac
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
	if g := guidePartsReading(guidePartsUntold(t), map[string]error{"": failed}); !g.unread(dev) || !g.unread(zeta) {
		t.Error("no parts told, yet a place read")
	}
}

// The parts are the same in both stores, each one place's folder, as
// PlaceOf says: the main space, a made space, one ended, one whose file
// can't be read, each personal space, and each private space, one closed
// and one whose file can't be read too. A folder in a user's that has no
// space's file is in no part, and no one's.
func TestEveryPartIsOnePlacesFolder(t *testing.T) {
	ac := guidePartsWiki(t)
	writeSpace(t, ac, "gone", "members = carol:owns\nended = yes\n")
	writeSpace(t, ac, "~alice/shut", "title = Shut\nended = yes\n")
	for _, name := range []string{"torn", "~alice/rent"} {
		writeSpace(t, ac, name, "title = Torn\n")
		file := ac.StatePath("spaces", filepath.FromSlash(name))
		if err := os.Chmod(file, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(file, 0o600) })
	}
	ac.TakeSpacesNow()
	places := map[string]place.Place{
		"main": place.Everyone(), "dev": SpacePlace("dev"), "zeta": SpacePlace("zeta"), "gone": SpacePlace("gone"), "torn": SpacePlace("torn"),
		"~/alice/plans": {Kind: place.OfUser, Name: "alice", Space: "plans"}, "~/alice/shut": {Kind: place.OfNoOne}, "~/alice/rent": {Kind: place.OfNoOne},
	}
	for _, user := range []string{"alice", "bob", "carol", "dana"} {
		places["~/"+user+"/home"] = place.Place{Kind: place.OfUser, Name: user}
	}
	storetest.GitOn(t, ac.Store, "gone", "torn", "~/alice/shut", "~/alice/rent", "~/carol/home", "~/dana/home") // the stores no page is in yet
	parts, err := ac.EveryPart()
	if want := slices.Sorted(maps.Keys(places)); err != nil || !slices.Equal(parts, want) {
		t.Fatalf("the parts: %q, %v; want %q", parts, err, want)
	}
	for _, folder := range parts {
		if got := ac.PlaceOf(folder + "/page"); got != places[folder] {
			t.Errorf("%s is the place %+v; want %+v", folder, got, places[folder])
		}
	}
	if got := ac.PlaceOf("~/alice/trips/page"); got.Kind != place.OfNoOne {
		t.Errorf("~/alice/trips, in no part, is the place %+v; want no one's", got)
	}
}

// Where the parts can't be told it is the error, never fewer: a folder not
// scanned yet, and in the SQLite store the spaces' files not listed, where
// then every place's guides are unread.
func TestEveryPartUntoldIsAnError(t *testing.T) {
	if storetest.KeptWhole() {
		ac := guidePartsWiki(t)
		alices := ac.StatePath("spaces", "~alice")
		if err := os.Chmod(alices, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(alices, 0o700) })
		ac.TakeSpacesNow()
		if parts, err := ac.EveryPart(); err == nil {
			t.Errorf("alice's private spaces' files not listed: %q, no error", parts)
		}
		dir := ac.StatePath("spaces")
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		configAccessTake(t, ac, storetest.EntriesUser("alice", "")) // the files read again
		if parts, err := ac.EveryPart(); err == nil {
			t.Errorf("the spaces' files not listed: %q, no error", parts)
		}
		guidePartsUnlisted(t, ac, "dev")
		if g := ac.spaceGuidesReading(); !g.unread(place.Everyone()) {
			t.Error("the parts can't be told, yet the main space's guides are read")
		}
	}
	if parts, err := guidePartsUntold(t).EveryPart(); err == nil {
		t.Errorf("the parts can't be told: %q, no error", parts)
	}
}

// A part that comes while the parts are listed was listed by nobody: every
// place is unread for that reading, never the new one's guides taken for
// none.
func TestGuidePartsAPartComeMeanwhileLeavesAllUnread(t *testing.T) {
	ac := guidePartsWiki(t)
	come := func() { writeSpace(t, ac, "late", "members = carol:owns\n") }
	if !storetest.KeptWhole() {
		keys := ac.HistoryKeys()
		come = func() { ac.SplitStores(keys) }
		ac.SplitStores(slices.DeleteFunc(slices.Clone(keys), func(k storage.StoreKey) bool { return k == "zeta" }))
	}
	guidePartsUnlisted(t, ac, "dev")
	r, listings := guideReader{ac: ac, placeOf: ac.PlaceOf}, 0
	r.keepListing(func(in storage.Scope) error {
		if listings++; listings == 2 { // the first part
			come()
		}
		return ac.wikiPages().Names(context.Background(), in, func(string) bool { return true })
	}, func(string) bool { return false })
	if g := r.reading(nil, nil, nil); !g.unread(ac.PlaceOf("zeta/x")) || !g.unread(place.Everyone()) {
		t.Error("a part came while the parts were listed, yet a place reads as listed")
	}
}

// Who sees a page they may not change only because a guide couldn't be
// read is told that, by no space's name, an owner of the main space too;
// a guide's own words stay the guide's.
func TestReadOnlyWhySaysAGuideIsUnread(t *testing.T) {
	for _, c := range []struct{ folder, user string }{{"dev", "bob"}, {"main", "carol"}} {
		ac := guidePartsWiki(t)
		if !guidePartsWrites(ac)[c.user+" "+c.folder+"/b"] {
			t.Fatalf("all listed, %s doesn't write %s/b", c.user, c.folder)
		}
		guidePartsUnlisted(t, ac, c.folder)
		guidePartsWrites(ac)
		for _, slug := range []string{c.folder + "/b", c.folder + "/new"} {
			if got := ac.ReadOnlyWhy(AsUser(c.user), slug); !ac.ReadOnly(AsUser(c.user), slug) || got.String() != msgGuideUnreadWhy.With().String() {
				t.Errorf("%s, %s: %s", c.user, slug, got)
			}
		}
	}
	ac := guidePartsWiki(t)
	guidePartsUnlisted(t, ac, "dev")
	guidePartsWrites(ac)
	if got, want := ac.ReadOnlyWhy(AsUser("bob"), "dev/AGENTS"), MsgSpaceGuide.With(ac.SpaceTitle(SpacePlace("dev"))); got.String() != want.String() {
		t.Errorf("dev's guide: %s; want %s", got, want)
	}
}

// Who owns the main space and is no admin writes its guides but while the
// wiki's own can't be read: they are told that, never to ask an owner; a
// member who owns nothing there still is.
func TestReadOnlyWhyTellsAGuidesOwnerItIsUnread(t *testing.T) {
	ac := guidePartsWiki(t)
	writeSpace(t, ac, place.MainSpaceFile, "members = carol:owns, bob\n")
	const guide = "main/notes/AGENTS"
	if guidePartsWrites(ac); !ac.CanWrite(AsUser("carol"), guide) {
		t.Fatalf("all listed, carol, who owns the main space, doesn't write %s", guide)
	}
	guidePartsUnlisted(t, ac, "main")
	guidePartsWrites(ac)
	for user, want := range map[string]string{"carol": msgGuideUnreadWhy.With().String(), "bob": MsgSpaceGuide.With(ac.SpaceTitle(place.Everyone())).String()} {
		if got := ac.ReadOnlyWhy(AsUser(user), guide); !ac.ReadOnly(AsUser(user), guide) || got.String() != want {
			t.Errorf("%s, %s: %s; want %s", user, guide, got, want)
		}
	}
}

// A space that can't be listed is said in the log once, not at each
// reading, another one beside it is said again, and so is the end.
func TestGuidePartsLogsAChangeAlone(t *testing.T) {
	ac := guidePartsWiki(t)
	said := func() []string {
		return slices.DeleteFunc(strings.Split(plaintest.StderrOf(t, func() { guidePartsWrites(ac) }), "\n"), func(line string) bool { return !strings.Contains(line, "the guides ") })
	}
	if got := said(); len(got) != 0 {
		t.Errorf("all listed: %q", got)
	}
	for _, folder := range []string{"zeta", "dev"} {
		guidePartsUnlisted(t, ac, folder)
		if got := said(); len(got) != 1 || !strings.Contains(got[0], "in "+folder+" ") {
			t.Errorf("%s not listed: %q; want one line naming it", folder, got)
		}
		if got := said(); len(got) != 0 {
			t.Errorf("%s not listed, read again: %q; want nothing", folder, got)
		}
	}
	for _, folder := range []string{"zeta", "dev"} {
		if !storetest.KeptWhole() {
			if err := os.Chmod(filepath.Join(ac.Cfg.Data, folder), 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		seenStoresStamp(t, ac, folder+"/b.md", "(SELECT stamp FROM entries WHERE rel = 'main/b.md')")
	}
	if got := said(); len(got) != 1 || !strings.Contains(got[0], "again") {
		t.Errorf("all listed again: %q; want one line", got)
	}
}

// The pages of the parts asked for alone: a part take refuses isn't listed,
// so one that can't be is told of only where take accepts it, the other
// parts' pages handed out all the same.
func TestPartPagesListsThePartsTakenAloneOnSQLiteToo(t *testing.T) {
	ac := guidePartsWiki(t)
	listed := func(take func(place.Place) bool) (slugs, unlisted []string) {
		pages, parts := ac.PartPages(take)
		for _, p := range pages {
			slugs = append(slugs, p.Slug)
		}
		for _, u := range parts {
			unlisted = append(unlisted, u.Folder)
		}
		slices.Sort(slugs)
		return slugs, unlisted
	}
	all := slices.Sorted(maps.Keys(guidePartsPages))
	in := func(folders ...string) []string {
		return slices.DeleteFunc(slices.Clone(all), func(slug string) bool {
			return !slices.ContainsFunc(folders, func(f string) bool { return strings.HasPrefix(slug, f+"/") })
		})
	}
	everything := func(place.Place) bool { return true }
	notDev := func(p place.Place) bool { return p != ac.PlaceIn("dev") }
	if got, unlisted := listed(everything); !slices.Equal(got, all) || unlisted != nil {
		t.Errorf("all taken: %q, unlisted %q; want %q", got, unlisted, all)
	}
	guidePartsUnlisted(t, ac, "dev")
	others := in("main", "zeta", "~")
	if got, unlisted := listed(notDev); !slices.Equal(got, others) || unlisted != nil {
		t.Errorf("all but dev taken: %q, unlisted %q; want %q", got, unlisted, others)
	}
	got, unlisted := listed(everything)
	if got = slices.DeleteFunc(got, func(slug string) bool { return strings.HasPrefix(slug, "dev/") }); !slices.Equal(got, others) || !slices.Equal(unlisted, []string{"dev"}) {
		t.Errorf("all taken, dev broken: %q, unlisted %q; want %q, dev", got, unlisted, others)
	}
	if got, unlisted := listed(func(p place.Place) bool { return p.WikiGuide() }); !slices.Equal(got, in("main")) || unlisted != nil {
		t.Errorf("the wiki's guide's place taken: %q, unlisted %q; want the main space's, a page of which it may pull in", got, unlisted)
	}
}

// Where the parts can't be told the wiki is listed as one, and a listing of
// it that fails is of no part.
func TestSQLitePartPagesListsTheWholeWhereThePartsArentTold(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("on git the table that can't tell the stores can't list them either")
	}
	ac := guidePartsWiki(t)
	alices := ac.StatePath("spaces", "~alice")
	if err := os.Chmod(alices, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(alices, 0o700) })
	ac.TakeSpacesNow()
	none := func(place.Place) bool { return false }
	if pages, unlisted := ac.PartPages(none); len(pages) != len(guidePartsPages) || unlisted != nil {
		t.Errorf("%v, unlisted %v; want every page", pages, unlisted)
	}
	guidePartsUnlisted(t, ac, "dev")
	if _, unlisted := ac.PartPages(none); len(unlisted) != 1 || unlisted[0].Folder != "" || unlisted[0].Err == nil {
		t.Errorf("unlisted %v; want one of no folder", unlisted)
	}
}

// A part that comes while the others are listed is one unlisted of
// no folder: what is in it wasn't looked at.
func TestPartPagesTellsOfPartsChangedMeanwhileOnSQLiteToo(t *testing.T) {
	ac, changed := guidePartsWiki(t), false
	_, unlisted := ac.PartPages(func(p place.Place) bool {
		if !changed {
			changed = true
			writeSpace(t, ac, "late", "members = bob\n")
			ac.TakeSpacesNow()
			if !storetest.KeptWhole() {
				if err := os.MkdirAll(filepath.Join(ac.Cfg.Data, "late"), 0o755); err != nil {
					t.Fatal(err)
				}
				storetest.GitOn(t, ac.Store, "late")
			}
		}
		return p == ac.PlaceIn("dev")
	})
	if len(unlisted) != 1 || unlisted[0].Folder != "" || !errors.Is(unlisted[0], errPartsChanged) {
		t.Errorf("unlisted %v; want the parts changed", unlisted)
	}
}

// A folder the guides' listing skips is in the log once, not at each
// reading, and so is its end.
func TestASkippedGuidesFolderIsLoggedOnce(t *testing.T) {
	accessOnDiskOnly(t, "a folder a listing skips")
	ac := guidePartsWiki(t)
	said := func() int {
		return strings.Count(plaintest.StderrOf(t, func() { guidePartsWrites(ac) }), "the guides ")
	}
	guidePartsUnlisted(t, ac, "main/notes")
	if first, then := said(), said(); first != 1 || then != 0 {
		t.Errorf("main/notes skipped: %d lines, then %d; want 1, then none", first, then)
	}
}
