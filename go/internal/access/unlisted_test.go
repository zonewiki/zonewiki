package access

import (
	"context"
	"errors"
	"slices"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// unlistedAskers: who is asked about a part that couldn't be listed, in
// guidePartsWiki: bob narrowed to the main space among them.
func unlistedAskers() map[string]Asker {
	main := AsUser("bob").WithSpaces([]string{"main"})
	main.NoPrivate = true
	return map[string]Asker{"alice": AsUser("alice"), "bob": AsUser("bob"), "carol": AsUser("carol"), "dana, an admin": AsUser("dana"),
		"a visitor": AsUser(store.Visitor), "bob for main": main, "Zonewiki": {}}
}

// Each part of the wiki that fails is told to those who see it and to no
// other, an admin outside it, a visitor and a connection narrowed to
// another space among them; what lies in it isn't known, and what lies in
// no part isn't either, but failed is the part alone.
func TestUnlistedIsToldWhoSeesThePartOnSQLiteToo(t *testing.T) {
	ac := guidePartsWiki(t)
	for part, seen := range map[string][]string{
		"dev": {"bob", "carol"}, "zeta": {"alice", "bob", "carol"}, "~/alice/plans": {"alice"}, "~/alice/home": {"alice"},
		"main": {"Zonewiki", "a visitor", "alice", "bob", "bob for main", "carol", "dana, an admin"},
	} {
		u, err := ac.ByParts(context.Background(), func(in storage.Scope, folder string) error {
			if !in.Covers(folder+"/a/b") || in.Covers("other/a") {
				t.Errorf("%s is listed by another scope", folder)
			}
			if folder == part {
				return errors.New("shut")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		var told []string
		for who, user := range unlistedAskers() {
			if u.SeenBy(user) {
				told = append(told, who)
			}
		}
		want := slices.DeleteFunc(slices.Clone(seen), func(who string) bool { return !ac.Sees(ac.PlaceIn(part), unlistedAskers()[who]) })
		if part != "main" {
			want = seen
		}
		if slices.Sort(told); !slices.Equal(told, want) {
			t.Errorf("%s not listed, told to %q; want %q", part, told, want)
		}
		if !u.Has(part+"/b") || !u.Has(part) || !u.Failed(part+"/b") || u.Has("main/b") != (part == "main") || u.Failed(part+"x/b") {
			t.Errorf("%s: what isn't known is another part's", part)
		}
		if !u.Has("~/alice/trips/b") || u.Failed("~/alice/trips/b") {
			t.Errorf("%s: a folder of no space is gone, or failed", part)
		}
	}
	if whole := (Unlisted{}); whole.Has("dev/b") || whole.Failed("dev/b") || whole.SeenBy(AsUser("bob")) {
		t.Error("a whole listing left something out")
	}
}

// A page the wiki's guide pulls in, by the name of a page made up in the
// main space's folder, shows its reader no part of it.
func TestUnlistedIsJudgedByThePartOnSQLiteToo(t *testing.T) {
	ac := testAccess(t, map[string]string{"main/wiki-guide": "@page.md\n", "main/page": "# P\n", "main/b": "# B\n"})
	configAccessTake(t, ac, entriesUser("alice", "")+entriesUser("bob", ""))
	writeSpace(t, ac, "main", "members = alice:owns\n")
	u, err := ac.ByParts(context.Background(), func(_ storage.Scope, part string) error {
		if part == "main" {
			return errors.New("shut")
		}
		return nil
	})
	if err != nil || !ac.CanSee(AsUser("bob"), "main/page") || u.SeenBy(AsUser("bob")) || !u.SeenBy(AsUser("alice")) {
		t.Errorf("%v; bob, who sees main/page alone, told %v; alice %v", err, u.SeenBy(AsUser("bob")), u.SeenBy(AsUser("alice")))
	}
}

// A part that came while the parts were listed was listed by nobody, and
// one that went may have been listed as empty: neither is known.
func TestUnlistedKeepsAPartThatCameOrWentOnSQLiteToo(t *testing.T) {
	for what, listed := range map[string]bool{"came": false, "went": true} {
		ac := guidePartsWiki(t)
		change := func() { writeSpace(t, ac, "late", "members = carol:owns\n") }
		part := "late"
		if !storetest.KeptWhole() {
			part = "zeta"
			keys := ac.HistoryKeys()
			less := slices.DeleteFunc(slices.Clone(keys), func(k storage.StoreKey) bool { return k == "zeta" })
			first, then := less, keys
			if listed {
				first, then = keys, less
			}
			ac.SplitStores(ac.Layout(), first)
			change = func() { ac.SplitStores(ac.Layout(), then) }
			t.Cleanup(func() { ac.SplitStores(ac.Layout(), keys) }) // for the fixture's last look
		} else if listed {
			continue // a space's file isn't taken away under a listing in this fixture; the parts are compared alike
		}
		done := false
		u, err := ac.ByParts(context.Background(), func(storage.Scope, string) error {
			if !done {
				done = true
				change()
			}
			return nil
		})
		if err != nil || !u.Failed(part+"/b") || !u.Has(part+"/b") || u.Has("dev/b") {
			t.Errorf("%s %s: %v; failed %v", part, what, err, u.Failed(part+"/b"))
		}
	}
}

// A request that ended knows nothing: no part failed for it.
func TestUnlistedIsNothingOfAnEndedRequest(t *testing.T) {
	ac := guidePartsWiki(t)
	ctx, end := context.WithCancel(context.Background())
	if u, err := ac.ByParts(ctx, func(storage.Scope, string) error { end(); return ctx.Err() }); !errors.Is(err, context.Canceled) || u.Has("dev/b") {
		t.Errorf("%v, %v; want the request's end", u, err)
	}
}
