package pages

import (
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// linksReadersWiki: a wiki on SpaceStores (main, dev, ops, alice's home,
// each its store and folder) with alice in dev and ops, carol in dev, bob
// in ops, for the readers rule of the links a move writes.
func linksReadersWiki(t *testing.T) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	keys := []storage.StoreKey{"main", "dev", "ops", "~/alice/home"}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, filepath.FromSlash(string(k))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cn.SplitStores(place.SpaceStores, keys)
	withGroups(t, cn, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	return cn
}

// A page moved to another space, its links rebased under the readers
// rule with who sees which place asked (design-6b, Moves; 6b5): under
// SpaceStores a bare wikilink names its old space ("/dev/plan") and
// keeps the words it showed where not everyone who sees the new space
// sees the old one (ops: bob; main: everyone), and has no label added
// where they all do (alice's home); a relative href into the old space
// is "/page/" where its readers see that space, and stays as written
// where they don't (it names nothing there, as render shows it), so its
// text names no page to who can't see it. Within its space only the
// relative form follows the folder. Under OneStore, the twin, a
// wikilink names its page from the top and stays; a relative href is
// recomputed where the readers see, kept where they don't, as before.
func TestLinksReadersMoveRebasesByWhoSees(t *testing.T) {
	t.Parallel()
	ss := linksReadersWiki(t)
	one := testPages(t, nil)
	withGroups(t, one, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	const spaced = "[[plan]] [[Plan]] [[plan|w]] [i](../plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"
	const oneText = "[[spaces/dev/plan]] [[spaces/dev/plan|w]] [i](../plan.md) [k](/page/spaces/dev/plan) [[x]]"
	for _, c := range []struct {
		cn                   *Pages
		text, from, to, want string
	}{
		{ss, spaced, "dev/notes/p", "ops/p", "[[/dev/plan|plan]] [[/dev/Plan|Plan]] [[/dev/plan|w]] [i](../plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, spaced, "dev/notes/p", "main/p", "[[/dev/plan|plan]] [[/dev/Plan|Plan]] [[/dev/plan|w]] [i](../plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, spaced, "dev/notes/p", "~/alice/home/p", "[[/dev/plan]] [[/dev/Plan]] [[/dev/plan|w]] [i](/page/dev/plan) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, spaced, "dev/notes/p", "dev/q", "[[plan]] [[Plan]] [[plan|w]] [i](plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, "[[x]] [y](x.md) [z](n/x.md)", "main/p", "dev/p", "[[/main/x]] [y](/page/main/x) [z](/page/main/n/x)"},
		{one, oneText, "spaces/dev/notes/p", "spaces/ops/p", oneText},
		{one, oneText, "spaces/dev/notes/p", "p", oneText},
		{one, oneText, "spaces/dev/notes/p", "spaces/~/alice/p", "[[spaces/dev/plan]] [[spaces/dev/plan|w]] [i](../../dev/plan.md) [k](/page/spaces/dev/plan) [[x]]"},
		{one, oneText, "spaces/dev/notes/p", "spaces/dev/q", "[[spaces/dev/plan]] [[spaces/dev/plan|w]] [i](plan.md) [k](/page/spaces/dev/plan) [[x]]"},
	} {
		if got := c.cn.RebaseLinks(c.text, c.from, c.to, nil); got != c.want {
			t.Errorf("%s → %s (%v):\n got %q\nwant %q", c.from, c.to, c.cn.Layout(), got, c.want)
		}
	}
}
