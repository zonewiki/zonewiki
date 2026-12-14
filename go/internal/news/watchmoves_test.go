package news

// A watch and an unread mention follow a move only for who sees the page
// where it went (docs/spec/navigation.md, Watching): on news's own helpers
// (testNews), out of the wiki's moves_test.go.

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// newsMoveWiki: alice in dev and ops, carol in dev, bob in ops and far, erin
// in none, dana an admin in none, vera a viewer in dev; the spaces dev
// (@dev), ops (@ops: overlapping dev), far (@far: disjoint from dev),
// owned (alice:owns, no one else), written (alice:writes, carol:owns),
// twin (@dev again, titled "Twin team"); spaces/nobody has no file. A page
// x in each, and one in alice's personal space and in the main space (the
// wiki's moveWiki).
func newsMoveWiki(t *testing.T) *newsWiki {
	t.Helper()
	wk := testNews(t, nil)
	newsWithGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	wk.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Settings().Users["vera"].Role = people.RoleViewer
	newsWriteSpace(t, wk, "owned", "members = alice:owns\n")
	newsWriteSpace(t, wk, "written", "members = alice:writes, carol:owns\n")
	newsWriteSpace(t, wk, "twin", "title = Twin team\nmembers = @dev:owns\n")
	for _, f := range []string{"", "spaces/~/alice/", "spaces/dev/", "spaces/ops/", "spaces/far/", "spaces/owned/",
		"spaces/written/", "spaces/twin/", "spaces/nobody/"} {
		newsWriteTestPage(t, wk, f+"x.md")
	}
	return wk
}

// newsMoveWikiLanded: newsMoveWiki, its pages x landed in the store too
// where it keeps no file (newsCommitText), so a move finds them there.
func newsMoveWikiLanded(t *testing.T) *newsWiki {
	t.Helper()
	wk := newsMoveWiki(t)
	if store.OpenStore != nil {
		for _, f := range []string{"", "spaces/~/alice/", "spaces/dev/", "spaces/ops/", "spaces/far/", "spaces/owned/",
			"spaces/written/", "spaces/twin/", "spaces/nobody/"} {
			newsCommitText(t, wk, "alice", f+"x.md", "# P\n", "Create "+f+"x")
		}
	}
	return wk
}

// newsWriteTestPage writes the page rel, "# P" (the wiki's writeTestPage).
func newsWriteTestPage(t *testing.T, wk *newsWiki, rel string) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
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
	p := wk.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
}

// newsYesTo: the door's yes to what moving the page slug to newSlug asks
// of user now (AskError.Digest; "" where it asks none; the wiki's yesTo).
func newsYesTo(wk *newsWiki, user access.Asker, slug, newSlug string) string {
	_, _, err := wk.CheckRename(user, slug, newSlug, "")
	var ask *content.AskError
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
	wk.SetWatch(bob, "x", true)
	wk.SetWatch(alice, "x", true)
	wk.ChangeWatches("bob", func(w *content.Watched) bool {
		if w.Seen == nil {
			w.Seen = map[string]content.SeenAt{}
		}
		w.Seen["x"] = content.SeenAt{At: 1}
		if w.Mentions == nil {
			w.Mentions = map[string]content.PageMention{}
		}
		w.Mentions["x"] = content.PageMention{}
		return true
	})
	if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", newsYesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	w := wk.WatchesOf("bob")
	if len(w.Watch) != 0 || len(w.Seen) != 0 || len(w.Mentions) != 0 {
		t.Errorf("bob keeps watches %v, seen %v, mentions %v", w.Watch, w.Seen, w.Mentions)
	}
	if _, ok := wk.WatchesOf("alice").Watch["spaces/dev/x2"]; !ok {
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
		wk.SetWatch(access.AsUser(name), "x", true)
		wk.Settings().Users[name].Disabled = true
	}
	if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", newsYesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"carol", "bob", "dana"} {
		wk.Settings().Users[name].Disabled = false
	}
	keys := func(name string) string {
		return strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf(name).Watch)), " ")
	}
	if got := keys("carol"); got != "spaces/dev/x2" {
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
		wk.SetWatch(access.AsUser("carol"), "x", true)
		u := wk.Settings().Users["carol"]
		u.Pending, u.Disabled = true, disabled
		if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", newsYesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
			t.Fatal(err)
		}
		u.Pending, u.Disabled = false, false
		if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("carol").Watch)), " "); got != "spaces/dev/x2" {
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
	wk.ChangeWatches("carol", func(w *content.Watched) bool {
		w.Mentions = map[string]content.PageMention{"x": {At: wk.Now().Unix(), By: "alice"}}
		return true
	})
	if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", newsYesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	newsWriteTestPage(t, wk, "x.md")
	var got []string
	for _, m := range wk.MentionsFor(carol) {
		got = append(got, m.Slug)
	}
	if strings.Join(got, " ") != "spaces/dev/x2" {
		t.Errorf("carol's mentions on Updates: %v", got)
	}
}

// A folder moved to spaces/ itself carries its watch along to spaces/,
// which is no one's place and tells no one anything (what a watch of it
// lists is what its user sees below it); a watch of a folder inside it
// follows only for who sees where it went: alice's of z/dev/ to
// spaces/dev/; bob's (not in dev) is dropped.
func TestAFolderWatchFollowsAMoveToTheSpacesFolder(t *testing.T) {
	newsOnDiskOnly(t, "a folder's watch (WatchesFolder) judges the folder by a file's path in it (SafePath), which a store with no files never gives")
	t.Parallel()
	wk := newsMoveWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, u := range []access.Asker{alice, bob} {
		wk.SetWatch(u, "z/", true)
		wk.SetWatch(u, "z/dev/", true)
	}
	wk.WatchesMoved(alice, map[string]string{"z/dev/roadmap": "spaces/dev/roadmap"}, "z", "spaces", false)
	if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("alice").Watch)), " "); got != "spaces/ spaces/dev/" {
		t.Errorf("alice's watches: %s", got)
	}
	if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("bob").Watch)), " "); got != "spaces/" {
		t.Errorf("bob's watches: %s", got)
	}
}
