package access

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), with dana an admin outside it, who owns the space ops (her
// group's),
// and the files given (by their paths from the wiki); with git where git.
// dana writes the wiki's guide, as every admin does, but must never make it
// pull in a page of the main space, diary.md among them.
func pullsWiki(t *testing.T, git bool, files map[string]string) *Access {
	t.Helper()
	ac, _ := configAccess(t, entriesUser("owner", "")+entriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	if git {
		ac.Cfg.Caps.History = true
		if err := ac.GitSetup(); err != nil {
			t.Fatal(err)
		}
	}
	writeSpace(t, ac, place.MainSpaceFile, "members = owner:owns\n")
	writeSpace(t, ac, "ops", "members = dana:owns\n")
	files["diary.md"] = "# Diary\n\nsecret\n"
	for rel, text := range files {
		if !git { // by hand in the wiki's own store, git's or another
			accessByHand(t, ac, rel, &text)
			continue
		}
		p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if git {
		if r := ac.RunGit("add", "-A"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		if r := ac.RunGit("commit", "-q", "-m", "The wiki's files"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	return ac
}

// What the wiki's guide pulls in is read nearest first, so that a file
// taken away, or a line, never makes it pull in more: tried on many
// guides that pull in each other, every file and every line taken away in
// turn.
func TestTakingAFileAwayMakesTheGuidePullInLess(t *testing.T) {
	t.Parallel()
	ac := pullsWiki(t, false, map[string]string{})
	root := ac.WikiRoot()
	names := []string{"wiki-guide.md", "AGENTS.md", "CLAUDE.md", "a.md", "b.md", "notes/c.md", "notes/d.md", "notes/deep/e.md", "f.md"}
	rnd := rand.New(rand.NewPCG(1, 2))
	subset := func(what string, got, of map[string]bool) {
		for slug := range got {
			if !of[slug] {
				t.Fatalf("%s: the guide pulls in %s, which it didn't before (%v, before %v)", what, slug, got, of)
			}
		}
	}
	for range 300 {
		texts := map[string][]string{}
		for _, name := range names {
			if rnd.IntN(5) == 0 {
				continue // not there
			}
			lines := []string{"# " + name}
			for range rnd.IntN(4) {
				to := names[rnd.IntN(len(names))]
				rel, _ := filepath.Rel(filepath.Dir(name), to)
				lines = append(lines, "@"+filepath.ToSlash(rel))
			}
			texts[name] = lines
		}
		over := func(skip string) map[string]*string {
			o := map[string]*string{}
			for _, name := range names {
				var text *string
				if lines, ok := texts[name]; ok && name != skip {
					s := strings.Join(lines, "\n") + "\n"
					text = &s
				}
				o[filepath.Join(root, filepath.FromSlash(name))] = text
			}
			return o
		}
		all := ac.ReadGuidePulls(over(""))
		for _, name := range names {
			subset(name+" taken away", ac.ReadGuidePulls(over(name)), all)
			for i := 1; i < len(texts[name]); i++ {
				o := over("")
				kept := slices.Delete(slices.Clone(texts[name]), i, i+1)
				s := strings.Join(kept, "\n") + "\n"
				o[filepath.Join(root, filepath.FromSlash(name))] = &s
				subset(name+"'s line "+texts[name][i]+" taken away", ac.ReadGuidePulls(o), all)
			}
		}
	}
}

// A line pulls in a file it names plainly: not one whose path holds a ?, #,
// [, ( or %, nor one that leaves the wiki's folder on the way, even when it
// comes back.
func TestAGuidesLinePullsInWhatItNamesPlainly(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	guide := filepath.Join(root, "notes", "AGENTS.md")
	for spec, want := range map[string]string{
		"style.md":                 "notes/style.md",
		"../diary.md":              "diary.md",
		"a/../style.md":            "notes/style.md",
		"./x/./y.md":               "notes/x/y.md",
		"../../wiki/diary.md":      "",
		"a/../../../x/diary.md":    "",
		"[x](a.md)/../../diary.md": "",
		"a?b=1/../diary.md":        "",
		"a#b.md":                   "",
		"a%2F../diary.md":          "",
		"(a)/../diary.md":          "",
	} {
		got, ok := PullTarget(root, guide, spec)
		rel, _ := filepath.Rel(root, got)
		if want == "" && ok || want != "" && (!ok || filepath.ToSlash(rel) != want) {
			t.Errorf("@%s pulls in %q (%v), want %q", spec, rel, ok, want)
		}
	}
}

// A space's guide pulls in p one step away (spaces/dev/AGENTS.md: @p.md)
// and p pulls in q, two steps away: both are the guide's, written only by
// the space's owners. Another guide of the space (spaces/dev/A/AGENTS.md)
// reaches p three steps deep, where its lines aren't read. Read nearest
// first, p is read where it is one step away, and q is the guide's
// whichever guide is read first: bob, who writes in the space but doesn't
// own it, writes neither.
func TestASpacesGuidesPullsAreReadNearestFirst(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", "")+entriesUser("bob", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "dev", "members = alice:owns, bob:writes\n")
	for rel, text := range map[string]string{
		"spaces/dev/AGENTS.md":   "# Guide\n\n@p.md\n",
		"spaces/dev/p.md":        "# P\n\n@q.md\n",
		"spaces/dev/q.md":        "# Q\n",
		"spaces/dev/A/AGENTS.md": "# Guide of A\n\n@x.md\n",
		"spaces/dev/A/x.md":      "# X\n\n@y.md\n",
		"spaces/dev/A/y.md":      "# Y\n\n@../p.md\n",
	} {
		accessByHand(t, ac, rel, &text)
	}
	bob := AsUser("bob")
	for _, slug := range []string{"spaces/dev/p", "spaces/dev/q", "spaces/dev/A/x", "spaces/dev/A/y"} {
		if !ac.GuideRefused(bob, slug) {
			t.Errorf("bob writes %s, which the space's guide pulls in", slug)
		}
	}
	if ac.GuideRefused(bob, "spaces/dev/z") {
		t.Error("a page no guide pulls in is a guide's")
	}
}

// What a space's guides pull in is read nearest first too, so that a file
// taken away, or a line, never makes them pull in more: tried on many
// guides of a space that pull in each other, every file and every line
// taken away in turn.
func TestTakingAFileAwayMakesASpacesGuidePullInLess(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	root := ac.WikiRoot()
	names := []string{"AGENTS.md", "A/AGENTS.md", "A/B/CLAUDE.md", "a.md", "b.md", "A/c.md", "A/d.md", "A/B/e.md", "f.md"}
	rnd := rand.New(rand.NewPCG(3, 4))
	file := func(name string) string {
		return filepath.Join(root, "spaces", "dev", filepath.FromSlash(name))
	}
	there := map[string]bool{} // in another store: the names landed there now
	subset := func(what string, got, of map[string]bool) {
		for f := range got {
			if !of[f] {
				t.Fatalf("%s: the space's guides pull in %s, which they didn't before (%v, before %v)", what, f, got, of)
			}
		}
	}
	pulled := 0    // the tries whose guides pull in something: none would prove nothing
	for range 60 { // each try writes the files by hand
		texts := map[string][]string{}
		for _, name := range names {
			if rnd.IntN(5) == 0 {
				continue // not there
			}
			lines := []string{"# " + name}
			for range rnd.IntN(4) {
				to := names[rnd.IntN(len(names))]
				rel, _ := filepath.Rel(filepath.Dir(name), to)
				lines = append(lines, "@"+filepath.ToSlash(rel))
			}
			texts[name] = lines
		}
		// The files on disk with skip not there and the line cut of the
		// file of that name taken away (none for 0): what the guides pull
		// in then.
		pulls := func(skip, of string, cut int) map[string]bool {
			byHand := map[string]*string{} // another store's: landed in one version
			for _, name := range names {
				lines, ok := texts[name]
				if !ok || name == skip {
					if store.OpenerInUse() == nil {
						_ = os.Remove(file(name))
					} else if there[name] {
						byHand["spaces/dev/"+name], there[name] = nil, false
					}
					continue
				}
				if name == of {
					lines = slices.Delete(slices.Clone(lines), cut, cut+1)
				}
				text := strings.Join(lines, "\n") + "\n"
				if store.OpenerInUse() != nil {
					byHand["spaces/dev/"+name], there[name] = &text, true
					continue
				}
				_ = os.MkdirAll(filepath.Dir(file(name)), 0o777)
				if err := os.WriteFile(file(name), []byte(text), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if len(byHand) > 0 {
				accessByHandAll(t, ac, byHand)
			}
			return ac.readGuideImports()
		}
		all := pulls("", "", 0)
		if len(all) > 0 {
			pulled++
		}
		for _, name := range names {
			subset(name+" taken away", pulls(name, "", 0), all)
			for i := 1; i < len(texts[name]); i++ {
				subset(name+"'s line "+texts[name][i]+" taken away", pulls("", name, i), all)
			}
		}
	}
	if pulled == 0 {
		t.Error("no try's guides pulled anything in: they weren't read")
	}
}

// A page named wiki-guide in another case at the top is the wiki's guide,
// as PlaceOf takes it (where file names don't tell case apart it is the
// one file): what it pulls in is read and asked as wiki-guide's is.
func TestTheWikisGuideInAnotherCasePullsIn(t *testing.T) {
	t.Parallel()
	ac := pullsWiki(t, false, map[string]string{"Wiki-Guide.md": "# Guide\n\n@notes/style.md\n", "notes/style.md": "# Style\n"})
	if !ac.PlaceOf("Wiki-Guide").WikiGuide() || !ac.ReadGuidePulls(nil)["notes/style"] {
		t.Errorf("Wiki-Guide's pull isn't read: %v", ac.ReadGuidePulls(nil))
	}
	text := "# Guide\n\n@notes/style.md\n@diary.md\n"
	if err := ac.GuidePullRefused(AsUser("dana"), ac.PagePathKey("Wiki-Guide"), text); err == nil {
		t.Error("dana makes Wiki-Guide pull in the diary")
	}
}

// guideReadingOf: the reading of what r kept, as spaceGuidesReading makes
// it, with no guide read: its unlisted, failedIn and unlistedIn, under
// the layout of the time.
func guideReadingOf(r guideReader) GuideReading {
	return GuideReading{unlisted: r.unlisted, failedIn: r.failedIn, unlistedIn: r.unlistedIn, layout: r.ac.Layout()}
}

// A guides listing that skipped a user's folder (spelled otherwise on
// disk) leaves that user's place and every private space below it unread,
// and no other place, not a user whose name starts alike; one that failed
// as a whole, or skipped an entry it doesn't name, leaves every place
// unread; a page skipped that is no guide, or none, none.
// keep and unread are asked straight: no file system makes these.
func TestGuideReadingKeepsWhatTheListingMissed(t *testing.T) {
	ac, _ := configAccess(t, entriesUser("bob", "")+entriesUser("bobby", "")+entriesUser("carol", ""))
	writeSpace(t, ac, "garden", "members = carol:owns\n")
	garden := ac.PlaceOf("spaces/garden/x")
	bobs := place.Place{Kind: place.OfUser, Name: "bob", Space: "proj"}
	bobbys := place.Place{Kind: place.OfUser, Name: "bobby", Space: "proj"}

	noGuide := func(string) bool { return false }
	r := guideReader{ac: ac, placeOf: ac.PlaceOf}
	r.keep(&storage.Skipped{Entries: []string{"spaces/~/Bob: denied"}, Folders: []string{"spaces/~/Bob"}}, noGuide)
	g := guideReadingOf(r)
	for _, p := range []place.Place{bobs, ac.PlaceOf("spaces/~/bob/x")} {
		if !g.unread(p) {
			t.Errorf("%+v, below the skipped folder, read", p)
		}
	}
	for _, p := range []place.Place{garden, bobbys} {
		if g.unread(p) {
			t.Errorf("%+v, not below the skipped folder, unread", p)
		}
	}
	if !g.unreadAny() {
		t.Error("a skipped folder: nothing unread")
	}

	for _, err := range []error{errors.New("the listing failed"), &storage.Skipped{Entries: []string{"notes/s.md: no file"}}} {
		w := guideReader{ac: ac, placeOf: ac.PlaceOf}
		w.keep(err, noGuide)
		if g := guideReadingOf(w); !g.unread(garden) || !g.unread(bobs) || !g.unreadAny() {
			t.Errorf("keep(%v): a place read", err)
		}
	}

	for _, err := range []error{nil, &storage.Skipped{Entries: []string{"notes/s.md: no file"}, Pages: []string{"notes/s"}}} {
		n := guideReader{ac: ac, placeOf: ac.PlaceOf}
		n.keep(err, noGuide)
		if g := guideReadingOf(n); g.unread(garden) || g.unread(bobs) || g.unreadAny() {
			t.Errorf("keep(%v): a place unread", err)
		}
	}
}

// Under SpaceStores a guides listing that skipped a user's folder (~/Bob,
// spelled otherwise, no store's own) leaves that user's places below it
// unread, their personal space and a private space alike, as their folders
// lie there (~/bob/home, ~/bob/proj), and no other user's: the reading
// asks the folder of the layout it was read under, not OneStore's.
func TestGuideReadingKeepsWhatTheListingMissedOnSpaceStores(t *testing.T) {
	ac, _ := configAccess(t, entriesUser("bob", "")+entriesUser("bobby", ""))
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "~/bob/home", "~/bob/proj", "~/bobby/proj"})
	r := guideReader{ac: ac, placeOf: ac.PlaceOf}
	r.keep(&storage.Skipped{Entries: []string{"~/Bob: denied"}, Folders: []string{"~/Bob"}}, func(string) bool { return false })
	g := guideReadingOf(r)
	for _, p := range []place.Place{{Kind: place.OfUser, Name: "bob"}, {Kind: place.OfUser, Name: "bob", Space: "proj"}} {
		if !g.unread(p) {
			t.Errorf("%+v, below the skipped folder, read", p)
		}
	}
	if p := (place.Place{Kind: place.OfUser, Name: "bobby", Space: "proj"}); g.unread(p) {
		t.Errorf("%+v, not below the skipped folder, unread", p)
	}
}
