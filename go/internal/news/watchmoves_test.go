package news

// A watch and an unread mention follow a move only for who sees the page
// where it went (docs/spec/navigation.md, Watching): on news's own helpers
// (testNews), out of the wiki's moves_test.go.

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// newsMoveWiki: alice in dev and ops, carol in dev, bob in ops and far, erin
// in none, dana an admin in none, vera a viewer in dev; the spaces dev
// (@dev), ops (@ops: overlapping dev), far (@far: disjoint from dev),
// owned (alice:owns, no one else), written (alice:writes, carol:owns),
// twin (@dev again, titled "Twin team"). A page x in
// each, and one in alice's personal space and in the main space, each
// store's first commit (testNews).
func newsMoveWiki(t *testing.T) *newsWiki {
	t.Helper()
	pages := map[string]string{}
	for _, f := range []string{"main/", "~/alice/home/", "dev/", "ops/", "far/", "owned/", "written/", "twin/"} {
		pages[f+"x"] = "# P\n"
	}
	wk := testNews(t, pages)
	newsWithGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Store.Settings().Users["vera"].Role = people.RoleViewer
	newsWriteSpace(t, wk, "owned", "members = alice:owns\n")
	newsWriteSpace(t, wk, "written", "members = alice:writes, carol:owns\n")
	newsWriteSpace(t, wk, "twin", "title = Twin team\nmembers = @dev:owns\n")
	return wk
}

// newsMoveWikiLanded: newsMoveWiki, its pages x landed in the store too
// where it keeps no file (newsCommitText), so a move finds them there.
func newsMoveWikiLanded(t *testing.T) *newsWiki {
	t.Helper()
	wk := newsMoveWiki(t)
	if store.OpenerInUse() != nil {
		for _, f := range []string{"main/", "~/alice/home/", "dev/", "ops/", "far/", "owned/",
			"written/", "twin/"} {
			newsCommitText(t, wk, "alice", f+"x.md", "# P\n", "Create "+f+"x")
		}
	}
	return wk
}

// newsWriteTestPage writes the page rel, "# P" (the wiki's writeTestPage).
func newsWriteTestPage(t *testing.T, wk *newsWiki, rel string) {
	t.Helper()
	p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// newsWriteSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up between requests (the wiki's
// writeSpace).
func newsWriteSpace(t *testing.T, wk *newsWiki, name, text string) {
	t.Helper()
	p := wk.Store.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
}

// newsYesTo: the door's yes to what moving the page slug to newSlug asks
// of user now (AskError.Digest; "" where it asks none; the wiki's yesTo).
func newsYesTo(wk *newsWiki, user access.Asker, slug, newSlug string) string {
	_, _, err := wk.CheckRename(user, slug, newSlug, "")
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// A watch follows a move only for who sees the page where it went: bob
// watches x, which alice moves into dev, where bob isn't; his watch is
// dropped, with what he saw of x and his unread mention on it, under the
// new name and the old. alice's follows.
func TestAWatchFollowsAMoveOnlyForWhoSeesTheNewPlace(t *testing.T) {
	t.Parallel()
	wk := newsMoveWikiLanded(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	wk.SetWatch(bob, "main/x", true)
	wk.SetWatch(alice, "main/x", true)
	wk.ChangeWatches("bob", func(w *shared.Watched) bool {
		if w.Seen == nil {
			w.Seen = map[string]shared.SeenAt{}
		}
		w.Seen["main/x"] = shared.SeenAt{At: 1}
		if w.Mentions == nil {
			w.Mentions = map[string]shared.PageMention{}
		}
		w.Mentions["main/x"] = shared.PageMention{}
		return true
	})
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, err := wk.RenamePageOp(ph, alice, "main/x", layouttest.Space("dev", "x2"), "", newsYesTo(wk, alice, "main/x", layouttest.Space("dev", "x2"))); err != nil {
			t.Fatal(err)
		}
	})
	w := wk.WatchesOf("bob")
	if len(w.Watch) != 0 || len(w.Seen) != 0 || len(w.Mentions) != 0 {
		t.Errorf("bob keeps watches %v, seen %v, mentions %v", w.Watch, w.Seen, w.Mentions)
	}
	if _, ok := wk.WatchesOf("alice").Watch[layouttest.Space("dev", "x2")]; !ok {
		t.Errorf("alice's watch didn't follow: %v", wk.WatchesOf("alice").Watch)
	}
}

// A watch follows a move for who would see the new place once they can
// sign in again: carol, in dev and disabled while alice moves x into dev,
// finds her watch under the new name when she is back (under the old one
// it would watch a page made there later). bob, disabled too and not in
// dev, and dana, an admin dev's list doesn't take in, lose theirs.
func TestAWatchFollowsAMoveForWhoIsDisabledMeanwhile(t *testing.T) {
	t.Parallel()
	wk := newsMoveWikiLanded(t)
	alice := access.AsUser("alice")
	for _, name := range []string{"carol", "bob", "dana"} {
		wk.SetWatch(access.AsUser(name), "main/x", true)
		wk.Settings().Users[name].Disabled = true
	}
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, err := wk.RenamePageOp(ph, alice, "main/x", layouttest.Space("dev", "x2"), "", newsYesTo(wk, alice, "main/x", layouttest.Space("dev", "x2"))); err != nil {
			t.Fatal(err)
		}
	})
	for _, name := range []string{"carol", "bob", "dana"} {
		wk.Settings().Users[name].Disabled = false
	}
	keys := func(name string) string {
		return strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf(name).Watch)), " ")
	}
	if got := keys("carol"); got != layouttest.Space("dev", "x2") {
		t.Errorf("carol's watches: %s", got)
	}
	for _, name := range []string{"bob", "dana"} {
		if got := keys(name); got != "" {
			t.Errorf("%s's watches: %s", name, got)
		}
	}
}

// A watcher whose account waits for approval is asked as one approved:
// carol, pending (as the settings file has it, disabled too) while alice
// moves x into dev, finds her watch under the new name once approved; and
// so does she where a test sets pending alone.
func TestAWatchFollowsAMoveForWhoAwaitsApproval(t *testing.T) {
	t.Parallel()
	for _, disabled := range []bool{true, false} {
		wk := newsMoveWikiLanded(t)
		alice := access.AsUser("alice")
		wk.SetWatch(access.AsUser("carol"), "main/x", true)
		u := wk.Settings().Users["carol"]
		u.Pending, u.Disabled = true, disabled
		wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, _, err := wk.RenamePageOp(ph, alice, "main/x", layouttest.Space("dev", "x2"), "", newsYesTo(wk, alice, "main/x", layouttest.Space("dev", "x2"))); err != nil {
				t.Fatal(err)
			}
		})
		u.Pending, u.Disabled = false, false
		if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("carol").Watch)), " "); got != layouttest.Space("dev", "x2") {
			t.Errorf("disabled too %v: carol's watches: %s", disabled, got)
		}
	}
}

// An unread mention follows its page as the watch does: carol, named on x,
// still finds it on Updates after alice moves x into dev, under the new
// name; and a page made at x later doesn't take it up.
func TestAMentionFollowsAMove(t *testing.T) {
	t.Parallel()
	wk := newsMoveWikiLanded(t)
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	wk.ChangeWatches("carol", func(w *shared.Watched) bool {
		w.Mentions = map[string]shared.PageMention{"main/x": {At: wk.Now().Unix(), By: "alice"}}
		return true
	})
	wk.Content.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, err := wk.RenamePageOp(ph, alice, "main/x", layouttest.Space("dev", "x2"), "", newsYesTo(wk, alice, "main/x", layouttest.Space("dev", "x2"))); err != nil {
			t.Fatal(err)
		}
	})
	newsWriteTestPage(t, wk, "main/x.md")
	var got []string
	for _, m := range wk.MentionsFor(carol) {
		got = append(got, m.Slug)
	}
	if strings.Join(got, " ") != layouttest.Space("dev", "x2") {
		t.Errorf("carol's mentions on Updates: %v", got)
	}
}

// A folder moved to spaces/ itself carries its watch along to spaces/,
// which is no one's place and tells no one anything (what a watch of it
// lists is what its user sees below it); a watch of a folder inside it
// follows only for who sees where it went: alice's of z/dev/ to
// spaces/dev/; bob's (not in dev) is dropped.
func TestAFolderWatchFollowsAMoveToTheSpacesFolder(t *testing.T) {
	t.Parallel()
	wk := newsMoveWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, u := range []access.Asker{alice, bob} {
		wk.SetWatch(u, "z/", true)
		wk.SetWatch(u, "z/dev/", true)
	}
	wk.WatchesMoved(alice, map[string]string{"z/dev/roadmap": layouttest.Space("dev", "roadmap")}, "z", "spaces", false)
	if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("alice").Watch)), " "); got != "spaces/ dev/" {
		t.Errorf("alice's watches: %s", got)
	}
	if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("bob").Watch)), " "); got != "spaces/" {
		t.Errorf("bob's watches: %s", got)
	}
}

// An asker that was given less than its user sees: not their private place,
// or only some of their groups. Each only ever takes away.
func TestANarrowedAskerSeesLess(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"main/plans": "# Plans\n", layouttest.Own("alice", "diary"): "# Diary\n",
		layouttest.Space("dev", "roadmap"): "# Roadmap\n", layouttest.Space("ops", "runbook"): "# Runbook\n", layouttest.Space("hr", "files"): "# Files\n"})
	newsWithGroups(t, wk, nil, "alice:dev,ops", "bob", "carol:hr") // hr: a space alice isn't in
	alice := access.AsUser("alice")
	sees := func(user access.Asker) string {
		var out []string
		for _, slug := range []string{"main/plans", layouttest.Own("alice", "diary"), layouttest.Space("dev", "roadmap"), layouttest.Space("ops", "runbook"), layouttest.Space("hr", "files")} {
			if wk.Access.CanSee(user, slug) != wk.Access.CanWrite(user, slug) {
				t.Errorf("%s: seen and written differ for %+v", slug, user)
			}
			if wk.Access.CanSee(user, slug) != wk.Access.CanSeePath(user, slug+".md") {
				t.Errorf("%s: CanSee and CanSeePath differ for %+v", slug, user)
			}
			if wk.Access.CanSee(user, slug) {
				out = append(out, slug)
			}
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		user access.Asker
		want string
	}{
		{alice, "main/plans ~/alice/home/diary dev/roadmap ops/runbook"},
		{access.Asker{Name: "alice", NoPrivate: true}, "main/plans dev/roadmap ops/runbook"},
		{alice.WithSpaces([]string{"main", "dev"}), "main/plans ~/alice/home/diary dev/roadmap"},
		{alice.WithSpaces([]string{"main"}), "main/plans ~/alice/home/diary"},
		{alice.WithSpaces([]string{"main", "hr", "dev"}), "main/plans ~/alice/home/diary dev/roadmap"}, // given a group she isn't in: nothing
		{access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main"}), "main/plans"},
	} {
		if got := sees(c.user); got != c.want {
			t.Errorf("%+v sees %q, want %q", c.user, got, c.want)
		}
	}
	narrowed := access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main", "dev"})
	if got := wk.Access.SpacesFor(narrowed); !reflect.DeepEqual(got, []string{"dev"}) {
		t.Errorf("SpacesFor: %v", got)
	}
	if !wk.Access.LacksPrivate(narrowed) || wk.Access.LacksPrivate(alice) || wk.Access.Own(wk.Access.PlaceOf(layouttest.Own("alice", "diary")), narrowed) {
		t.Error("the private place of an asker that wasn't given it")
	}
	// A folder's watch (WatchKey): who was given less than its user sees
	// names only a folder it reaches, whichever groups it was given (also
	// all its user is in, or where they are in none); anyone else any folder.
	for _, c := range []struct {
		user    access.Asker
		folders string // of the six below, those it names
	}{
		{alice, "main/plans ~/alice/home dev ops hr ~/bob/home"},
		{access.AsUser("bob"), "main/plans ~/alice/home dev ops hr ~/bob/home"},
		{access.Asker{Name: "alice", ReadOnly: true}, "main/plans ~/alice/home dev ops hr ~/bob/home"},
		{access.Asker{Name: "alice", NoPrivate: true}, "main/plans dev ops"},
		{alice.WithSpaces([]string{"main", "dev"}), "main/plans ~/alice/home dev"},
		{alice.WithSpaces([]string{"main", "ops", "dev"}), "main/plans ~/alice/home dev ops"},
		{alice.WithSpaces([]string{"main", "dev", "ops", "hr"}), "main/plans ~/alice/home dev ops"},
		{alice.WithSpaces([]string{"main"}), "main/plans ~/alice/home"},
		{narrowed, "main/plans dev"},
		{access.Asker{Name: "bob", NoPrivate: true}, "main/plans"},
		{access.AsUser("bob").WithSpaces([]string{"main"}), "main/plans ~/bob/home"},
	} {
		var got []string
		for _, folder := range []string{"main/plans", layouttest.Own("alice"), layouttest.Space("dev"), layouttest.Space("ops"), layouttest.Space("hr"), layouttest.Own("bob")} {
			if key := wk.News.WatchKey(c.user, "", folder); key == folder+"/" {
				got = append(got, folder)
			} else if key != "" {
				t.Errorf("WatchKey(%+v, %q) = %q", c.user, folder, key)
			}
		}
		if strings.Join(got, " ") != c.folders {
			t.Errorf("the folders %+v names to watch: %q, want %q", c.user, strings.Join(got, " "), c.folders)
		}
	}
	// Lists and tasks follow the places: a private one with the private
	// place, a group's with the group, a shared one always.
	private, ofDev, ofOps, shared := tasksyntax.ListInfo{Name: "own", Owner: taskmodel.UserOwner("alice")}, tasksyntax.ListInfo{Name: "d", Owner: taskmodel.SpaceOwner("dev")},
		tasksyntax.ListInfo{Name: "o", Owner: taskmodel.SpaceOwner("ops")}, tasksyntax.ListInfo{Name: "s", Owner: taskmodel.SharedOwner()}
	if wk.Access.CanSeeList(narrowed, private) || !wk.Access.CanSeeList(narrowed, ofDev) || wk.Access.CanSeeList(narrowed, ofOps) || !wk.Access.CanSeeList(narrowed, shared) {
		t.Error("lists for a narrowed asker")
	}
	if !wk.Access.CanSeeList(alice, ofOps) {
		t.Error("a group's list for one of its members")
	}
	if wk.Access.CanSeeTask(narrowed, &access.Task{ID: "x", Owner: taskmodel.UserOwner("alice")}) || !wk.Access.CanSeeTask(alice, &access.Task{ID: "x", Owner: taskmodel.UserOwner("alice")}) {
		t.Error("a private task for an asker without the private place")
	}
	if !wk.Access.CanSeeTask(narrowed, &access.Task{ID: "x", Owner: taskmodel.SpaceOwner("dev")}) || wk.Access.CanSeeTask(narrowed, &access.Task{ID: "x", Owner: taskmodel.SpaceOwner("ops")}) {
		t.Error("a group's task for a narrowed asker")
	}
}

// A folder's move (WatchesMoved) carries a folder's watch only from and to
// a name its mover could have named: a connection of alice's given main
// and dev carries her watches of main/plans/ into dev/, but none into ops
// or out of it, which it wasn't given; alice herself carries them there.
func TestANarrowedMoverCarriesOnlyWhatItCouldName(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"main/plans/a": "# A\n", "main/plans/q/b": "# B\n",
		layouttest.Space("dev", "roadmap"): "# Roadmap\n", layouttest.Space("ops", "runbook"): "# Runbook\n"})
	newsWithGroups(t, wk, nil, "alice:dev,ops", "bob")
	alice := access.AsUser("alice")
	keys := func() string {
		got := slices.Sorted(maps.Keys(wk.Shared.WatchesOf("alice").Watch))
		return strings.Join(got, " ")
	}
	for _, key := range []string{"main/plans/", "main/plans/q/", "ops/"} {
		wk.News.SetWatch(alice, key, true)
	}
	mainAndDev := alice.WithSpaces([]string{"main", "dev"})
	toOps := map[string]string{"main/plans/a": "ops/plans/a", "main/plans/q/b": "ops/plans/q/b"}
	if wk.Shared.WatchesMoved(mainAndDev, toOps, "main/plans", "ops/plans", false); keys() != "main/plans/ main/plans/q/ ops/" {
		t.Errorf("after one given main and dev moved main/plans/ to ops/: %s", keys())
	}
	toDev := map[string]string{"main/plans/a": "dev/plans/a", "main/plans/q/b": "dev/plans/q/b"}
	if wk.Shared.WatchesMoved(mainAndDev, toDev, "main/plans", "dev/plans", false); keys() != "dev/plans/ dev/plans/q/ ops/" {
		t.Errorf("after one given main and dev moved main/plans/ to dev/: %s", keys())
	}
	devToOps := map[string]string{"dev/plans/a": "ops/plans/a", "dev/plans/q/b": "ops/plans/q/b"}
	if wk.Shared.WatchesMoved(alice, devToOps, "dev/plans", "ops/plans", false); keys() != "ops/ ops/plans/ ops/plans/q/" {
		t.Errorf("after alice moved dev/plans/ to ops/: %s", keys())
	}
	back := map[string]string{"ops/plans/a": "main/plans/a", "ops/plans/q/b": "main/plans/q/b"}
	if wk.Shared.WatchesMoved(mainAndDev, back, "ops/plans", "main/plans", false); keys() != "ops/ ops/plans/ ops/plans/q/" {
		t.Errorf("after one given main and dev moved ops/plans/ back to main/: %s", keys())
	}
}
