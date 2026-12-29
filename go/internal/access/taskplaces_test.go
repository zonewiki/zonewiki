package access

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// taskPlacesWiki: spacesWiki, where alice has the private spaces journal
// and attic, bob has plans, and handbook takes in everyone. older: its
// settings before attic and handbook were made.
func taskPlacesWiki(t *testing.T) (ac *Access, older *people.Settings) {
	t.Helper()
	ac = spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	writeSpace(t, ac, "~bob/plans", "title = Plans\n")
	older = ac.Settings()
	writeSpace(t, ac, "~alice/attic", "title = Attic\n")
	writeSpace(t, ac, "handbook", "members = everyone\n")
	return ac, older
}

// Whose tasks each kind of asker has, and in which order: the shared ones,
// their own, their private spaces' A–Z, their made spaces' A–Z.
func TestWhoseTasksAnAskerHas(t *testing.T) {
	t.Parallel()
	ac, older := taskPlacesWiki(t)
	ac.Cfg.Public = store.PublicEdit // the main space takes in a visitor
	alice := AsUser("alice")
	noPrivate := alice
	noPrivate.NoPrivate = true
	under, since := alice, alice
	under.Under, since.Since = older, older
	// Askers let in while they had an account that is disabled, or gone, now.
	had := &people.Settings{Users: map[string]*people.User{"carol": {Name: "carol"}, "gone": {Name: "gone"}}}
	disabled, removed := AsUser("carol"), AsUser("gone")
	disabled.Since, removed.Since = had, had
	for _, c := range []struct {
		name string
		user Asker
		want string // taskPlacesText
	}{
		{"a user", alice, "shared alice alice/attic alice/journal @dev @handbook @ops @product"},
		{"another user", AsUser("bob"), "shared bob bob/plans @design @handbook @product"},
		{"a user in no group", AsUser("frank"), "shared frank @handbook"},
		{"an admin", AsUser("dana"), "shared dana @handbook"},
		{"a viewer", AsUser("vera"), "shared vera @handbook @ops"},
		{"a visitor", AsUser(store.Visitor), ""},
		{"Zonewiki itself", Asker{}, "shared"},
		{"no user of the wiki", AsUser("stranger"), "shared stranger"},
		{"a disabled user", AsUser("carol"), "carol"},
		{"without Private", noPrivate, "shared @dev @handbook @ops @product"},
		{"limited to dev and handbook", alice.WithSpaces([]string{"handbook", "dev"}), "alice alice/attic alice/journal @dev @handbook"},
		{"limited to the main space", alice.WithSpaces([]string{"main"}), "shared alice alice/attic alice/journal"},
		{"without Private, limited to ops", noPrivate.WithSpaces([]string{"ops"}), "@ops"},
		{"given nothing", noPrivate.WithSpaces(nil), ""},
		{"only reads", Asker{Name: "alice", ReadOnly: true}, "shared alice alice/attic alice/journal @dev @handbook @ops @product"},
		{"under an older set", under, "shared alice alice/journal @dev @ops @product"},
		{"let in under an older set", since, "shared alice alice/attic alice/journal @dev @handbook @ops @product"},
		{"a lost account, disabled", disabled, ""},
		{"a lost account, removed", removed, ""},
	} {
		if got := taskPlacesText(ac.TaskFiles.Owners(c.user)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Whose tasks an asker has while a space's file can't be read, or a space
// has ended: the places that are left, in the same order, and untold where
// one of theirs may be missing for a file that can't be read, never for a
// place that couldn't be theirs or is known to be no one's. SpacesUntold,
// which is said on a page, is the same but of a made space's file, never told.
func TestWhoseTasksAnAskerHasBesideABrokenPlace(t *testing.T) {
	t.Parallel()
	alice, dev := AsUser("alice"), SpacePlace("dev")
	noPrivate := alice
	noPrivate.NoPrivate = true
	lost := AsUser("carol")
	lost.Since = &people.Settings{Users: map[string]*people.User{"carol": {Name: "carol"}}}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	// text: the space's file says text; link: it is a link leading nowhere.
	text := func(name, text string) func(*testing.T, *Access) {
		return func(t *testing.T, ac *Access) { writeSpaceFile(t, ac, name, text) }
	}
	link := func(name string) func(*testing.T, *Access) {
		return func(t *testing.T, ac *Access) {
			p := ac.StatePath(people.SpaceFilesDir, name)
			mustDo(t, os.RemoveAll(p))
			mustDo(t, os.Symlink("nowhere", p))
			ac.TakeSpacesNow()
		}
	}
	goes := func(p place.Place, before func(*testing.T, *Access)) func(*testing.T, *Access) {
		return func(t *testing.T, ac *Access) { before(t, ac); goingNow(ac, p) }
	}
	const all, bad = "shared alice alice/attic alice/journal @dev @handbook @ops @product", "nonsense = 1\n"
	for _, c := range []struct {
		name   string
		change func(*testing.T, *Access)
		user   Asker
		want   string
		untold bool
	}{
		{"healthy", func(*testing.T, *Access) {}, alice, all, false},
		{"the spaces' folder a dead link", link(""), alice, "alice", true},
		{"the spaces' folder a dead link, a visitor", link(""), AsUser(store.Visitor), "", false},
		{"her made space's file broken", text("dev", bad), alice, "shared alice alice/attic alice/journal @handbook @ops @product", true},
		{"her made space's file a link", link("dev"), alice, "shared alice alice/attic alice/journal @handbook @ops @product", true},
		{"a made space's file broken she wasn't in", text("design", bad), alice, all, true},
		{"a made space's file broken, Zonewiki itself", text("dev", bad), Asker{}, "shared", false},
		{"a made space's file broken, no user of the wiki", text("dev", bad), AsUser("stranger"), "shared stranger", false},
		{"a made space's file broken, a lost account", text("dev", bad), lost, "", false},
		{"a made space's file broken, a visitor", text("dev", bad), AsUser(store.Visitor), "", false},
		{"a made space's file broken, a connection not given it", text("dev", bad), alice.WithSpaces([]string{"main", "ops"}), "shared alice alice/attic alice/journal @ops", false},
		{"the main space's file broken", text("main", bad), alice, "alice alice/attic alice/journal @dev @handbook @ops @product", true},
		{"the main space's file a link", link("main"), alice, "alice alice/attic alice/journal @dev @handbook @ops @product", true},
		{"the main space's file broken, Zonewiki itself", text("main", bad), Asker{}, "", true},
		{"the main space's file broken, a lost account", text("main", bad), lost, "", false},
		{"the main space's file broken, a connection not given it", text("main", bad), alice.WithSpaces([]string{"dev"}), "alice alice/attic alice/journal @dev", false},
		{"her folder of private spaces a link", link("~alice"), alice, "shared alice @dev @handbook @ops @product", true},
		{"her folder of private spaces a link, her home going", goes(place.Place{Kind: place.OfUser, Name: "alice"}, link("~alice")), alice, "shared @dev @handbook @ops @product", true},
		{"her folder of private spaces a link, without Private", link("~alice"), noPrivate, "shared @dev @handbook @ops @product", false},
		{"her private space's file broken", text("~alice/journal", bad), alice, "shared alice alice/attic @dev @handbook @ops @product", true},
		{"her private space's file a link", link("~alice/journal"), alice, "shared alice alice/attic @dev @handbook @ops @product", true},
		{"her private space's file broken, without Private", text("~alice/journal", bad), noPrivate, "shared @dev @handbook @ops @product", false},
		{"another user's private space's file broken", text("~bob/plans", bad), alice, all, false},
		{"another user's folder of private spaces a link", link("~bob"), alice, all, false},
		{"an ended space", text("dev", "members = @dev:writes\nended = yes\n"), alice, "shared alice alice/attic alice/journal @handbook @ops @product", false},
		{"an erased space", text("dev", "ended = erased\n"), alice, "shared alice alice/attic alice/journal @handbook @ops @product", false},
		{"an archived space", text("dev", "members = @dev:writes\narchived = yes\n"), alice, all, false},
		{"an ended private space", text("~alice/journal", "title = Journal\nended = yes\n"), alice, "shared alice alice/attic @dev @handbook @ops @product", false},
		{"a going space's file broken", goes(dev, text("dev", bad)), alice, "shared alice alice/attic alice/journal @handbook @ops @product", false},
		{"a going space's file a link", goes(dev, link("dev")), alice, "shared alice alice/attic alice/journal @handbook @ops @product", false},
		{"a going private space's file broken", goes(journal, text("~alice/journal", bad)), alice, "shared alice alice/attic @dev @handbook @ops @product", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac, _ := taskPlacesWiki(t)
			before, healthy := c.user, ac.Settings()
			owners, _ := ac.taskPlaces(c.user)
			c.change(t, ac)
			if got := taskPlacesText(ac.TaskFiles.Owners(c.user)); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
			if _, untold := ac.taskPlaces(c.user); untold != c.untold {
				t.Errorf("untold %v, want %v", untold, c.untold)
			}
			if err := ac.PlacesTold(c.user); (err != nil) != c.untold && c.user.Name != store.Visitor { // a visitor has pages, no tasks
				t.Errorf("PlacesTold: %v, want an error %v", err, c.untold)
			}
			madeFile := strings.Contains(c.name, "made space's file")
			if got := ac.SpacesUntold(c.user); got != (c.untold && !madeFile) && c.user.Name != store.Visitor {
				t.Errorf("SpacesUntold: %v", got)
			}
			before.Under = healthy
			if got, untold := ac.taskPlaces(before); untold || !slices.Equal(got, owners) {
				t.Errorf("under the settings before: %q, untold %v; want %q", got, untold, owners)
			}
		})
	}
}

// taskPlacesText: owners in their order, each as its text, the shared one
// as "shared".
func taskPlacesText(owners []Owner) string {
	var out []string
	for _, o := range owners {
		out = append(out, cmp.Or(o.String(), "shared"))
	}
	return strings.Join(out, " ")
}
