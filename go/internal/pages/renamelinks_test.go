package pages

import (
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// renameLinksSplit: cn in a store per space, its pages kept in the stores main,
// dev and ops (SplitStores: a test's), each with its folder (Data/main
// ...), so that every store opens and the guides are listed (a listing
// that fails refuses who writes no guide there), for the links a rename
// writes.
func renameLinksSplit(t *testing.T, cn *Pages) *Pages {
	t.Helper()
	keys := []storage.StoreKey{"main", "dev", "ops"}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, string(k)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cn.SplitStores(keys)
	return cn
}

// renameLinksText: a text with a link of each kind to main/idea, written
// in main/notes/p, in code too.
const renameLinksText = "[[idea]] [[Idea]] [[idea|w]] [[idea#s]] [[/main/idea]] [[ideas]] [[../idea]]\n" +
	"[a](../idea.md) [b](../idea) [c](/page/main/idea#h) [d](../../idea.md) [e](idea.md) ![f](../idea.md) [g](../uploads/idea.png)\n" +
	"`[[idea]]` [h](../idea.md \"t\")\n"

// A rename re-points every kind of link to the page, from the page's
// folder, keeping its form, its anchor, its title and "/"-led from the
// wiki's top; code, a picture and an href that climbs out of
// the space stay; a link into a space not every
// reader of the page sees keeps its words (keepWords).
func TestRenameLinksByKind(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	for _, c := range []struct{ to, section, want string }{
		{"main/ideas/new", "",
			"[[ideas/new]] [[ideas/new]] [[ideas/new|w]] [[ideas/new#s]] [[/main/ideas/new]] [[ideas]] [[ideas/new]]\n" +
				"[a](../ideas/new.md) [b](../ideas/new) [c](/page/main/ideas/new#h) [d](../../idea.md) [e](idea.md) ![f](../idea.md) [g](../uploads/idea.png)\n" +
				"`[[idea]]` [h](../ideas/new.md \"t\")\n"},
		{"main/ideas/new", "New Part",
			"[[ideas/new#New Part]] [[ideas/new#New Part]] [[ideas/new#New Part|w]] [[ideas/new#s]] [[/main/ideas/new#New Part]] [[ideas]] [[ideas/new#New Part]]\n" +
				"[a](../ideas/new.md#new-part) [b](../ideas/new#new-part) [c](/page/main/ideas/new#h) [d](../../idea.md) [e](idea.md) ![f](../idea.md) [g](../uploads/idea.png)\n" +
				"`[[idea]]` [h](../ideas/new.md#new-part \"t\")\n"},
		{layouttest.Space("dev", "idea"), "",
			"[[/dev/idea|idea]] [[/dev/idea|Idea]] [[/dev/idea|w]] [[/dev/idea#s|idea › s]] [[/dev/idea|/main/idea]] [[ideas]] [[/dev/idea|../idea]]\n" +
				"[a](/page/dev/idea) [b](/page/dev/idea) [c](/page/dev/idea#h) [d](../../idea.md) [e](idea.md) ![f](../idea.md) [g](../uploads/idea.png)\n" +
				"`[[idea]]` [h](/page/dev/idea \"t\")\n"},
	} {
		if got := cn.RewritePageLinks(renameLinksText, "main/idea", c.to, "main/notes/p", c.section); got != c.want {
			t.Errorf("main/idea → %s (%q):\n got %q\nwant %q", c.to, c.section, got, c.want)
		}
	}
}

// Where each space is a store, a rename's links resolve from the page they are in
// and are written from it (place.LinkFor, place.HrefFor): a bare one in
// its space, "/<space>/…" kept where written so and wherever the page is
// now in another space; a wikilink's ".." is a name, not a climb; an href
// that climbs out of the space or names none resolves to nothing and
// stays, as does a link to another space's page of the same name. A
// "/"-led link stays "/"-led, the words its writer chose, even into the
// space it is in; "/page/x.md" names no page x, as before. Every
// link has its words, so no access answer is asked of (design-6b: 6b5's).
func TestRenameLinksFromTheirPage(t *testing.T) {
	t.Parallel()
	cn := renameLinksSplit(t, testPages(t, nil))
	const dev = "[[idea|a]] [[/dev/idea|b]] [[ ../idea |c]] [[/main/idea|d]] [[/spaces/dev/idea|e]] [[/DEV/Idea|f]]\n" +
		"[g](../idea.md) [h](../../idea.md) [i](/page/dev/idea) [j](/page/idea) [k](idea.md)\n"
	for _, c := range []struct{ source, to, text, want string }{
		{"dev/notes/p", "dev/ideas/new", dev,
			"[[ideas/new|a]] [[/dev/ideas/new|b]] [[ideas/new|c]] [[/main/idea|d]] [[/spaces/dev/idea|e]] [[/dev/ideas/new|f]]\n" +
				"[g](../ideas/new.md) [h](../../idea.md) [i](/page/dev/ideas/new) [j](/page/idea) [k](idea.md)\n"},
		{"dev/notes/p", "ops/idea", dev,
			"[[/ops/idea|a]] [[/ops/idea|b]] [[/ops/idea|c]] [[/main/idea|d]] [[/spaces/dev/idea|e]] [[/ops/idea|f]]\n" +
				"[g](/page/ops/idea) [h](../../idea.md) [i](/page/ops/idea) [j](/page/idea) [k](idea.md)\n"},
		{"main/p", "ops/idea", "[[idea|a]] [[/dev/idea|b]] [x](dev/idea.md) [y](/page/dev/idea)\n",
			"[[idea|a]] [[/ops/idea|b]] [x](dev/idea.md) [y](/page/ops/idea)\n"},
		{"ops/p", "ops/idea", "[[/dev/idea|b]] [x](/page/dev/idea) [y](/page/dev/idea.md)\n",
			"[[/ops/idea|b]] [x](/page/ops/idea) [y](/page/dev/idea.md)\n"},
	} {
		if got := cn.RewritePageLinks(c.text, "dev/idea", c.to, c.source, ""); got != c.want {
			t.Errorf("dev/idea → %s on %s:\n got %q\nwant %q", c.to, c.source, got, c.want)
		}
	}
	// To a rel no space's (no link can name it), nor from no one's page
	// (FromPage refuses it): nothing is re-pointed.
	if got := cn.RewritePageLinks(dev, "dev/idea", "spaces/dev/idea", "dev/notes/p", ""); got != dev {
		t.Errorf("to no space's rel: %q", got)
	}
	if got := cn.RewritePageLinks("[[/dev/idea|b]]", "dev/idea", "dev/new", "spaces/dev/p", ""); got != "[[/dev/idea|b]]" {
		t.Errorf("from no space's page: %q", got)
	}
}

// renameLinksTask: the texts of a task of each owner after dev/idea
// is renamed, by a note's append (taskReferences) and by
// a move (taskRewrite), which say the same.
func renameLinksTask(t *testing.T, cn *Pages, old, to string, owner taskmodel.Owner, text string) string {
	t.Helper()
	all := func(place.Place) bool { return true }
	got := cn.taskReferences(all, old, to, "")(owner, text)
	if moved := cn.taskRewrite(access.AsUser(""), map[string]string{old: to}, all)(owner, text); moved != got {
		t.Errorf("%v: a move writes %q, an append %q", owner, moved, got)
	}
	return got
}

// A task's text resolves its links from its owner's space (OwnerSpace):
// a group's space, the shared owner's main, and nothing for an owner of
// no space.
func TestRenameLinksTaskTextsFromTheOwnersSpace(t *testing.T) {
	t.Parallel()
	cn := renameLinksSplit(t, testPages(t, nil))
	const text = "[[idea|a]] [[/dev/idea|b]] [x](idea.md) [y](/page/dev/idea)"
	for _, c := range []struct {
		owner taskmodel.Owner
		want  string
	}{
		{taskmodel.SpaceOwner("dev"), "[[new|a]] [[/dev/new|b]] [x](new.md) [y](/page/dev/new)"},
		{taskmodel.SharedOwner(), "[[idea|a]] [[/dev/new|b]] [x](idea.md) [y](/page/dev/new)"},
		{taskmodel.SpaceOwner("main"), text},
	} {
		if got := renameLinksTask(t, cn, "dev/idea", "dev/new", c.owner, text); got != c.want {
			t.Errorf("%v: %q, want %q", c.owner, got, c.want)
		}
	}
}

// pointLinksOp re-points a page's links to a missing page from the page
// they are on: [[Plan]] keeps its words, a "/"-led link stays (it names
// its page on purpose).
func TestRenameLinksPointLinksOpFromItsPage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		on, slug, target, want string
	}{
		{"main/notes", "main/plan", "main/real", "See [[real|Plan]] and [[/main/plan|p]].\n"},
		{"dev/notes", "dev/plan", "dev/real", "See [[real|Plan]] and [[/dev/plan|p]].\n"},
		{"dev/notes", "dev/plan", "ops/real", "See [[/ops/real|Plan]] and [[/dev/plan|p]].\n"},
	} {
		cn := testPages(t, map[string]string{c.on: "See [[Plan]] and [[/" + c.slug + "|p]].\n", c.target: "# Real\n"})
		renameLinksSplit(t, cn)
		// dana in dev and ops: a space the settings lack is no one's.
		accesstest.Groups(t, cn.Access, nil, "dana:dev,ops")
		if err := cn.pointLinksOp(sharedtest.HoldPages(t, cn), access.AsUser("dana"), c.on, c.slug, c.target); err != nil {
			t.Fatalf("%s → %s: %v", c.slug, c.target, err)
		}
		if got := accesstest.Text(cn.Access, c.on+".md"); got != c.want {
			t.Errorf("%s → %s: %q, want %q", c.slug, c.target, got, c.want)
		}
	}
}

// A link to a section, pointed at a page that not every reader of its page
// sees, reads as before to those who don't (keepWords): else it would name
// the page to them.
func TestPointLinksOpKeepsTheWordsOfALinkToASection(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes": "See [[Plan#Goals]].\n", "dev/real": "# Real\n"})
	renameLinksSplit(t, cn)
	accesstest.Groups(t, cn.Access, nil, "dana:dev", "bob:")
	if err := cn.pointLinksOp(sharedtest.HoldPages(t, cn), access.AsUser("dana"), "main/notes", "main/plan", "dev/real"); err != nil {
		t.Fatal(err)
	}
	if got, want := accesstest.Text(cn.Access, "main/notes.md"), "See [[/dev/real#Goals|Plan › Goals]].\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// pointLinksOp's commit names its target where it lies in the store of
// the page it links on, else says "a page of
// another space", also where either's store can't be told.
func TestLinkToSaidByStore(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		on, target string
		want       commitwords.Subject
	}{
		{"dev/notes", "dev/real", "Link to dev/real on"},
		{"dev/notes", "ops/real", "Link to a page of another space on"},
		{"~/alice/home/n", "~/alice/journal/j", "Link to a page of another space on"},
		{"dev/notes", "real", "Link to a page of another space on"},
	} {
		if got := linkToSaid(c.on, c.target); got != c.want {
			t.Errorf("%s → %s: %q, want %q", c.on, c.target, got, c.want)
		}
	}
}
