package pages

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// movedLinksSaidStores: the stores of movedLinksSaidPages.
var movedLinksSaidStores = []storage.StoreKey{"main", "dev", "~/alice/home"}

// movedLinksSaidPages: test pages on three roots, main, dev and alice's
// home (each its own repository), with a page in each that links to a
// page of another: dev/d and alice's n to main/a, n and main/c to dev/b;
// alice in dev, bob in main alone. Skipped without git, or where the wiki
// is kept in another store.
func movedLinksSaidPages(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	pg := testPages(t, map[string]string{"main/a": "# A\n", "main/c": "# C\n\n[[/dev/b]]\n",
		"dev/b": "# B\n", "dev/d": "# D\n\n[[/main/a]]\n", "~/alice/home/n": "# N\n\n[[/main/a]] [[/dev/b]]\n"})
	pg.SplitStores(place.SpaceStores, movedLinksSaidStores)
	pg.Cfg.Caps.History = true
	if err := pg.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withGroups(t, pg, nil, "alice:dev", "bob")
	return pg
}

// movedLinksSaidLog: every commit message of the store key, whole.
func movedLinksSaidLog(t *testing.T, pg *Pages, key storage.StoreKey) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(pg.Cfg.Data, filepath.FromSlash(string(key))), "log", "--format=%B%x00").Output()
	if err != nil {
		t.Fatalf("git log of %s: %v", key, err)
	}
	return string(out)
}

// A rename whose page has backlinks in other stores re-points them there
// in Zonewiki's landing of each store, which names no rel of the renamed
// page's store: dev's commit for main/a's rename, alice's home's for
// main/a's and dev/b's, say "Re-point the links to a moved page"; and no
// commit of any store names another store's rel (place.StoreWords). The
// links themselves follow.
func TestBacklinkInOtherStoreSaysNoName(t *testing.T) {
	pg := movedLinksSaidPages(t)
	ph := sharedtest.HoldPages(t, pg)
	alice := access.AsUser("alice")
	for _, r := range [][2]string{{"main/a", "main/new"}, {"dev/b", "dev/new"}} {
		if _, _, err := pg.RenamePageOp(ph, alice, r[0], r[1], "", "yes"); err != nil {
			t.Fatalf("rename %s: %v", r[0], err)
		}
	}
	for rel, want := range map[string]string{"dev/d.md": "[[/main/new]]", "~/alice/home/n.md": "[[/main/new]] [[/dev/new]]"} {
		if got := storePage(pg, rel); !strings.Contains(got, want) {
			t.Errorf("%s holds %q, want %q in it", rel, got, want)
		}
	}
	for _, key := range movedLinksSaidStores {
		log := movedLinksSaidLog(t, pg, key)
		for _, w := range place.SpaceStores.StoreWords(log) {
			if w.Store != string(key) {
				t.Errorf("a commit of %s names %q, a rel of %s:\n%s", key, w.Word, w.Store, log)
			}
		}
		if key != "main" && !strings.Contains(log, commitwords.MovedLinksPointed.Say()) {
			t.Errorf("%s's commits say no %q:\n%s", key, commitwords.MovedLinksPointed.Say(), log)
		}
	}
}

// Which words re-point links is asked of the stores of the links' file
// and of where the pages went: LinksRepointed where both lie in one
// (always under OneStore), else MovedLinksPointed, also where either's
// store can't be told.
func TestRepointedSaidByStore(t *testing.T) {
	t.Parallel()
	ss, one := place.SpaceStores, place.OneStore
	named, none := commitwords.LinksRepointed.Say, commitwords.MovedLinksPointed.Say()
	for _, c := range []struct {
		l       place.StoreLayout
		rel, to string
		want    string
	}{
		{one, "notes/p.md", "spaces/dev/new", named("spaces/dev/new")},
		{one, "p.md", "recipes/", named("recipes/")},
		{ss, "dev/p.md", "dev/new", named("dev/new")},
		{ss, "dev/p.md", "dev/recipes/", named("dev/recipes/")},
		{ss, "~/alice/home/p.md", "~/alice/home/x", named("~/alice/home/x")},
		{ss, "dev/p.md", "main/new", none},
		{ss, "~/alice/home/p.md", "~/alice/journal/x", none},
		{ss, "main/p.md", "dev/recipes/", none},
		{ss, "", "dev/new", none},
		{ss, "dev/p.md", "new", none},
	} {
		if got := repointedSaid(c.l, c.rel, c.to); got != c.want {
			t.Errorf("%v %s → %s: %q, want %q", c.l, c.rel, c.to, got, c.want)
		}
	}
}
