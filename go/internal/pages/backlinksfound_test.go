package pages

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The pages that link to a page are, whichever door lists the wiki, those
// its asker finds: none of a space they aren't in, in sharing mode none
// that isn't for sharing, never the page itself; A–Z by title.
func TestBacklinksAreThoseTheAskerFinds(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{
		"main/a": "# A\n\n[[/main/a]]\n", "main/z": "# Early\n\n[[a]]\n", "main/b": "# late\n\n[[a]]\n",
		"main/secret/s": "# Secret\n\n[[/main/a]]\n", "~/alice/home/d": "# Diary\n\n[[/main/a]]\n", "dev/p": "# Plan\n\n[[/main/a]]\n"})
	withGroups(t, cn, nil, "alice", "bob:dev")
	for name, c := range map[string]struct {
		rq   *shared.Req
		want []string
	}{
		"alice":          {&shared.Req{User: access.AsUser("alice")}, []string{"~/alice/home/d", "main/z", "main/b", "main/secret/s"}},
		"bob":            {&shared.Req{User: access.AsUser("bob")}, []string{"main/z", "main/b", "dev/p", "main/secret/s"}},
		"alice, sharing": {&shared.Req{User: access.AsUser("alice"), Sharing: true}, []string{"~/alice/home/d", "main/z", "main/b"}},
	} {
		refs, err := cn.Backlinks(c.rq, "main/a")
		if err != nil {
			t.Fatal(err)
		}
		around, _ := cn.StatsAround(c.rq.User) // the tools' listing
		found, unread := cn.FindBacklinks(c.rq, "main/a", around)
		if unread != nil {
			t.Fatal(unread)
		}
		for door, got := range map[string][]pagefiles.PageRef{"Backlinks": refs, "FindBacklinks": found} {
			if !slices.EqualFunc(got, c.want, func(r pagefiles.PageRef, slug string) bool { return r.Slug == slug }) {
				t.Errorf("%s, %s: %v, want %q", name, door, got, c.want)
			}
		}
	}
}

// A listed page whose text can't be read may link to the page: who finds
// it is told so beside the pages found of the others, who doesn't isn't,
// nor is it said of a page gone since the listing.
func TestBacklinksSayAPageThatCouldntBeReadOnSQLite(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	cn := writersOnSQLiteAs(t, wrap)
	withGroups(t, cn, nil, "alice", "bob:dev")
	var writes []storage.Write
	for rel, text := range map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n\n[[a]]\n", "dev/p.md": "# Plan\n\n[[/main/a]]\n"} {
		writes = append(writes, storage.Write{Rel: rel, Text: &text})
	}
	storeLandByHand(t, cn, "bob", "", writes)
	cn.PageMetaEntryOf("main/a") // so that no read of them all fills the entries
	*fail = "Read dev/p"
	for who, told := range map[string]bool{"alice": false, "bob": true} {
		user := access.AsUser(who)
		listed, unlisted := cn.StatsAround(user)
		listed = append(listed, pagefiles.PageStat{PageFile: cn.PageFile("main/gone")})
		got, err := cn.FindBacklinks(&shared.Req{User: user}, "main/a", listed)
		if len(got) != 1 || got[0].Slug != "main/b" || (err != nil) != told || unlisted != nil {
			t.Errorf("%s: %v, %v (unlisted %q); want main/b, and an error %v", who, got, err, unlisted, told)
		}
	}
}
