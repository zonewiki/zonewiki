package pages

import (
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// linksReadersWiki: a wiki in a store per space (main, dev, ops, alice's home,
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
	cn.SplitStores(keys)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	return cn
}

// A page moved to another space, its links rebased under the readers
// rule with who sees which place asked (design-6b, Moves; 6b5): where each space is a store
// a bare wikilink names its old space ("/dev/plan") where
// everyone who sees the new space sees the old one (alice's home), and
// is its words alone where not (ops: bob; main: everyone), naming no
// space (rebaseLinks); a relative href into the old space
// is "/page/" where its readers see that space, and stays as written
// where they don't (it names nothing there, as render shows it), so its
// text names no page to who can't see it. Within its space only the
// relative form follows the folder.
func TestLinksReadersMoveRebasesByWhoSees(t *testing.T) {
	t.Parallel()
	ss := linksReadersWiki(t)
	const spaced = "[[plan]] [[Plan]] [[plan|w]] [i](../plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"
	for _, c := range []struct {
		cn                   *Pages
		text, from, to, want string
	}{
		{ss, spaced, "dev/notes/p", "ops/p", "plan Plan w [i](../plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, spaced, "dev/notes/p", "main/p", "plan Plan w [i](../plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, spaced, "dev/notes/p", "~/alice/home/p", "[[/dev/plan]] [[/dev/Plan]] [[/dev/plan|w]] [i](/page/dev/plan) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, spaced, "dev/notes/p", "dev/q", "[[plan]] [[Plan]] [[plan|w]] [i](plan.md) [j](../../plan.md) [k](/page/dev/plan) [[/main/x]]"},
		{ss, "[[x]] [y](x.md) [z](n/x.md)", "main/p", "dev/p", "[[/main/x]] [y](/page/main/x) [z](/page/main/n/x)"},
	} {
		if got, _ := c.cn.RebaseLinks(c.text, c.from, c.to, nil); got != c.want {
			t.Errorf("%s → %s:\n got %q\nwant %q", c.from, c.to, got, c.want)
		}
	}
}

// linksReadersFrom: FromPage of rel, failing where no one's.
func linksReadersFrom(t *testing.T, rel string) place.From {
	t.Helper()
	f, ok := place.FromPage(rel)
	if !ok {
		t.Fatalf("FromPage(%q): no one's", rel)
	}
	return f
}

// keptRefused writes a refused relative href one "../" deeper per folder
// the page went down, whatever follows its path (a query, an anchor, a
// "./" lead: the "../" goes before it); a backslash is no folder to
// ResolveHref (nor to the browser, where the renderer escapes it), so
// "..\..\x" isn't refused and stays as written. It leaves one from the top, one not refused, one refused as it stands
// from where the page is now, and one moved no deeper.
func TestLinksReadersKeptRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		source, newSource, in string
		want                  string
		ok                    bool
	}{
		{"dev/notes/p", "dev/a/b/p", "../../x.md", "../../../x.md", true},
		{"dev/notes/p", "dev/a/b/p", "../../x.md?v=1", "../../../x.md?v=1", true},
		{"dev/notes/p", "dev/a/b/p", "../../x.md#s", "../../../x.md#s", true},
		{"dev/notes/p", "dev/a/b/p", "./../../x", ".././../../x", true},
		{"dev/notes/p", "dev/a/b/p", `..\..\x`, "", false},
		{"dev/notes/p", "ops/a/b/c/p", "../../x.md", "../../../../x.md", true},
		{"dev/notes/p", "dev/a/b/p", "/page/x", "", false},
		{"dev/notes/p", "dev/a/b/p", "../x.md", "", false},
		{"dev/notes/p", "ops/p", "../../x.md", "", false},
		{"dev/a/b/p", "dev/notes/p", "../../../x.md", "", false},
	} {
		from, to := linksReadersFrom(t, c.source), linksReadersFrom(t, c.newSource)
		if got, ok := keptRefused(from, to, c.source, c.newSource, c.in); got != c.want || ok != c.ok {
			t.Errorf("%s → %s, %q: %q %v; want %q %v", c.source, c.newSource, c.in, got, ok, c.want, c.ok)
		}
	}
}

// rebasedRel: a moved page's new rel where a rel the link may name moved;
// else the rel it named from its old space where the
// new one would read it as another (its written name first: "Odd?Name"
// as written); false where it names the same from both, or nothing.
func TestLinksReadersRebasedRel(t *testing.T) {
	t.Parallel()
	moves := map[string]string{"dev/plan": "dev/new", "plan": "new"}
	for _, c := range []struct {
		from, to, page string
		want           string
		ok             bool
	}{
		{"dev/p", "ops/p", "plan", "dev/new", true},
		{"dev/p", "ops/p", "Meeting Notes", "dev/Meeting Notes", true},
		{"dev/p", "ops/p", "Odd?Name", "dev/Odd?Name", true},
		{"dev/p", "ops/p", "/main/x", "", false},
		{"dev/p", "dev/a/q", "idea", "", false},
		{"dev/p", "ops/p", "/x", "", false},
	} {
		got, ok := rebasedRel(linksReadersFrom(t, c.from), linksReadersFrom(t, c.to), c.page, moves)
		if got != c.want || ok != c.ok {
			t.Errorf("%s → %s, %q: %q %v; want %q %v", c.from, c.to, c.page, got, ok, c.want, c.ok)
		}
	}
}
