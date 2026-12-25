package pages

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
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
		for door, got := range map[string][]pagefiles.PageRef{"Backlinks": refs, "FindBacklinks": cn.FindBacklinks(c.rq, "main/a", around)} {
			if !slices.EqualFunc(got, c.want, func(r pagefiles.PageRef, slug string) bool { return r.Slug == slug }) {
				t.Errorf("%s, %s: %v, want %q", name, door, got, c.want)
			}
		}
	}
}
