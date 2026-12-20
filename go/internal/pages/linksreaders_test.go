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

// linksReadersFrom: FromPage of rel under l, failing where no one's.
func linksReadersFrom(t *testing.T, l place.StoreLayout, rel string) place.From {
	t.Helper()
	f, ok := place.FromPage(l, rel)
	if !ok {
		t.Fatalf("FromPage(%v, %q): no one's", l, rel)
	}
	return f
}

// keptRefused writes a refused relative href one "../" deeper per folder
// the page went down, whatever follows its path (a query, an anchor, a
// "./" lead: the "../" goes before it); a backslash is no folder to
// ResolveHref (nor to the browser, where the renderer escapes it), so
// "..\..\x" isn't refused and stays as written. It leaves one from the top, one not refused, one refused as it stands
// from where the page is now, one moved no deeper, and every href under
// OneStore (ResolveHref clamps there).
func TestLinksReadersKeptRefused(t *testing.T) {
	t.Parallel()
	ss := place.SpaceStores
	for _, c := range []struct {
		l                     place.StoreLayout
		source, newSource, in string
		want                  string
		ok                    bool
	}{
		{ss, "dev/notes/p", "dev/a/b/p", "../../x.md", "../../../x.md", true},
		{ss, "dev/notes/p", "dev/a/b/p", "../../x.md?v=1", "../../../x.md?v=1", true},
		{ss, "dev/notes/p", "dev/a/b/p", "../../x.md#s", "../../../x.md#s", true},
		{ss, "dev/notes/p", "dev/a/b/p", "./../../x", ".././../../x", true},
		{ss, "dev/notes/p", "dev/a/b/p", `..\..\x`, "", false},
		{ss, "dev/notes/p", "ops/a/b/c/p", "../../x.md", "../../../../x.md", true},
		{ss, "dev/notes/p", "dev/a/b/p", "/page/x", "", false},
		{ss, "dev/notes/p", "dev/a/b/p", "../x.md", "", false},
		{ss, "dev/notes/p", "ops/p", "../../x.md", "", false},
		{ss, "dev/a/b/p", "dev/notes/p", "../../../x.md", "", false},
		{place.OneStore, "spaces/dev/notes/p", "spaces/dev/a/b/p", "../../../../x.md", "", false},
	} {
		from, to := linksReadersFrom(t, c.l, c.source), linksReadersFrom(t, c.l, c.newSource)
		if got, ok := keptRefused(from, to, c.source, c.newSource, c.in); got != c.want || ok != c.ok {
			t.Errorf("%v %s → %s, %q: %q %v; want %q %v", c.l, c.source, c.newSource, c.in, got, ok, c.want, c.ok)
		}
	}
}

// rebasedRel: a moved page's new rel where a rel the link may name moved;
// else, under SpaceStores, the rel it named from its old space where the
// new one would read it as another (its written name first: "Odd?Name"
// as written); false where it names the same from both, or nothing, and
// always under OneStore for a link not moved.
func TestLinksReadersRebasedRel(t *testing.T) {
	t.Parallel()
	ss, one := place.SpaceStores, place.OneStore
	moves := map[string]string{"dev/plan": "dev/new", "plan": "new"}
	for _, c := range []struct {
		l              place.StoreLayout
		from, to, page string
		want           string
		ok             bool
	}{
		{ss, "dev/p", "ops/p", "plan", "dev/new", true},
		{ss, "dev/p", "ops/p", "Meeting Notes", "dev/Meeting Notes", true},
		{ss, "dev/p", "ops/p", "Odd?Name", "dev/Odd?Name", true},
		{ss, "dev/p", "ops/p", "/main/x", "", false},
		{ss, "dev/p", "dev/a/q", "idea", "", false},
		{ss, "dev/p", "ops/p", "/spaces/x", "", false},
		{one, "spaces/dev/p", "p", "plan", "new", true},
		{one, "spaces/dev/p", "p", "idea", "", false},
	} {
		got, ok := rebasedRel(linksReadersFrom(t, c.l, c.from), linksReadersFrom(t, c.l, c.to), c.page, moves)
		if got != c.want || ok != c.ok {
			t.Errorf("%v %s → %s, %q: %q %v; want %q %v", c.l, c.from, c.to, c.page, got, ok, c.want, c.ok)
		}
	}
}
