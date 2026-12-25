package pages

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
)

// A page moved into a space not all of whose readers see the space it
// left keeps a relative href to its old space refused there, one "../"
// more until it climbs above the new space's top, where as written it
// would open another page (ops/plan, which is there): at the same depth
// (../plan.md from ops/notes/p) and deeper (plan.md from ops/notes/p).
// One already refused from its new folder stays as written (ops/p), and
// where the readers all see the old space it becomes "/page/" as before.
func TestRebasedHrefSameDepthIntoPartlyUnseenSpaceKeptRefused(t *testing.T) {
	t.Parallel()
	cn := linksReadersWiki(t)
	accesstest.WritePages(t, cn.Access, "dev/plan", "ops/plan")
	for _, c := range []struct{ text, from, to, want string }{
		{"[i](../plan.md) [j](../plan.md#s)", "dev/notes/p", "ops/notes/p", "[i](../../plan.md) [j](../../plan.md#s)"},
		{"[i](plan.md) [j](./plan)", "dev/p", "ops/notes/p", "[i](../../plan.md) [j](../.././plan)"},
		{"[i](../plan.md)", "dev/notes/p", "ops/p", "[i](../plan.md)"},
		{"[i](../plan.md)", "dev/notes/p", "~/alice/home/notes/p", "[i](/page/dev/plan)"},
	} {
		if got, _ := cn.RebaseLinks(c.text, c.from, c.to, nil); got != c.want {
			t.Errorf("%s → %s:\n got %q\nwant %q", c.from, c.to, got, c.want)
		}
	}
}

// A move re-points a relative href to a page wherever the render reads
// one in a store per space, not only in an inline link: in angle brackets
// (kept around it), in a reference definition and in raw HTML; refused
// where the new space's readers don't all see the old one (ops), "/page/"
// where they do (alice's home).
func TestRebasedHrefEveryDestination(t *testing.T) {
	t.Parallel()
	ss := linksReadersWiki(t)
	accesstest.WritePages(t, ss.Access, "dev/plan", "ops/plan")
	const text = "[i](<../plan.md>) [r]\n\n[r]: ../plan.md\n\n<a href=\"../plan.md\">h</a>\n"
	for _, c := range []struct {
		cn                   *Pages
		text, from, to, want string
	}{
		{ss, text, "dev/notes/p", "ops/notes/p", "[i](<../../plan.md>) [r]\n\n[r]: ../../plan.md\n\n<a href=\"../../plan.md\">h</a>\n"},
		{ss, text, "dev/notes/p", "~/alice/home/notes/p", "[i](</page/dev/plan>) [r]\n\n[r]: /page/dev/plan\n\n<a href=\"/page/dev/plan\">h</a>\n"},
	} {
		if got, _ := c.cn.RebaseLinks(c.text, c.from, c.to, nil); got != c.want {
			t.Errorf("%s → %s:\n got %q\nwant %q", c.from, c.to, got, c.want)
		}
	}
}

// A part of the wiki that couldn't be listed is told to who sees its
// place, and to nobody where which part it is can't be told (no folder).
func TestTellsPartOnlyToWhoSeesIt(t *testing.T) {
	t.Parallel()
	cn := linksReadersWiki(t)
	for _, c := range []struct {
		folder, user string
		want         bool
	}{
		{"dev", "alice", true}, {"dev", "bob", false}, {"main", "bob", true}, {"", "alice", false}, {"", "bob", false},
	} {
		if got := cn.tellsPart(access.AsUser(c.user), access.PartUnlisted{Folder: c.folder, Err: errors.New("unread")}); got != c.want {
			t.Errorf("%q told to %s: %v, want %v", c.folder, c.user, got, c.want)
		}
	}
}

// Two places' failures said as one keep that links aren't committed yet,
// whichever of them says it.
func TestMoreLinksLeftKeepsTheUncommitted(t *testing.T) {
	t.Parallel()
	left, uncommitted := &LinksLeft{err: errors.New("a"), left: true}, &LinksLeft{err: errors.New("b"), uncommitted: true}
	for _, errs := range [][]error{{left, uncommitted}, {uncommitted, left}} {
		if got := moreLinksLeft(errs...).Error(); !strings.Contains(got, "check_links") || !strings.Contains(got, "not committed yet") {
			t.Errorf("told %q", got)
		}
	}
}
