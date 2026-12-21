package pages

import "testing"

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
	writePages(t, cn, "dev/plan", "ops/plan")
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
// one under SpaceStores, not only in an inline link: in angle brackets
// (kept around it), in a reference definition and in raw HTML; refused
// where the new space's readers don't all see the old one (ops), "/page/"
// where they do (alice's home). Under OneStore, the twin, only an inline
// link follows (here into alice's home, whose readers see dev): a
// reference definition and raw HTML stay as written, and one in angle
// brackets is written as WalkLinks always wrote it (the brackets read as
// part of the href, a flaw from before the split), since OneStore's
// writes don't change with SpaceStores.
func TestRebasedHrefEveryDestinationUnderSpaceStores(t *testing.T) {
	t.Parallel()
	ss := linksReadersWiki(t)
	writePages(t, ss, "dev/plan", "ops/plan")
	one := testPages(t, nil)
	withGroups(t, one, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	const text = "[i](<../plan.md>) [r]\n\n[r]: ../plan.md\n\n<a href=\"../plan.md\">h</a>\n"
	const oneText = "[n](../plan.md) [r]\n\n[r]: ../plan.md\n\n<a href=\"../plan.md\">h</a>\n"
	for _, c := range []struct {
		cn                   *Pages
		text, from, to, want string
	}{
		{ss, text, "dev/notes/p", "ops/notes/p", "[i](<../../plan.md>) [r]\n\n[r]: ../../plan.md\n\n<a href=\"../../plan.md\">h</a>\n"},
		{ss, text, "dev/notes/p", "~/alice/home/notes/p", "[i](</page/dev/plan>) [r]\n\n[r]: /page/dev/plan\n\n<a href=\"/page/dev/plan\">h</a>\n"},
		{one, oneText, "spaces/dev/notes/p", "spaces/~/alice/p", "[n](../../dev/plan.md) [r]\n\n[r]: ../plan.md\n\n<a href=\"../plan.md\">h</a>\n"},
		{one, "[i](<../plan.md>)", "spaces/dev/notes/p", "spaces/~/alice/p", "[i](../../dev/notes/<../plan.md>)"},
	} {
		if got, _ := c.cn.RebaseLinks(c.text, c.from, c.to, nil); got != c.want {
			t.Errorf("%s → %s (%v):\n got %q\nwant %q", c.from, c.to, c.cn.Layout(), got, c.want)
		}
	}
}
