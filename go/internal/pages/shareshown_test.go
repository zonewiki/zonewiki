package pages

import (
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// shareShownWiki: shareOpenWiki with share links on, and alice's links to
// targets, a folder's with a "/" at its end.
func shareShownWiki(t *testing.T, targets ...string) *Pages {
	t.Helper()
	cn := shareOpenWiki(t)
	cn.Cfg.ShareLinks = true
	for _, target := range targets {
		accesstest.Share(t, cn.Access, "alice", target, 7)
	}
	return cn
}

// shareShownDamaged: .zone/share-links holds what is no list.
func shareShownDamaged(t *testing.T, cn *Pages) {
	t.Helper()
	if err := os.WriteFile(cn.StatePath("share-links"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// shareShownTargets: what the links lead to, in their order.
func shareShownTargets(links []access.ShareLink) string {
	var names []string
	for _, l := range links {
		names = append(names, shared.ShareTargetNamed(l))
	}
	return strings.Join(names, " ")
}

// A page is shown by its own open links and by those of the folders above
// it, one not made yet by those that would show it; a hidden page and a guide
// by none, though a link names them.
func TestWhichShareLinksShowAPage(t *testing.T) {
	t.Parallel()
	cn := shareShownWiki(t, "main/plans/", "main/plans/sub/", "main/plans/next", "main/plans", "main/tagged", "main/bare/one")
	for slug, want := range map[string]string{
		"main/plans/next":          "main/plans/ main/plans/next",
		"main/plans/sub/deep":      "main/plans/ main/plans/sub/",
		"main/plans/sub/new":       "main/plans/ main/plans/sub/",
		"main/plans":               "main/plans",
		"main/bare/one":            "main/bare/one",
		"main/bare/two":            "",
		"main/plans-b/other":       "",
		"main/tagged":              "",
		"main/plans/tagged":        "",
		"main/plans/hidden/secret": "",
		"main/plans/hidden/new":    "",
		"main/plans/agents":        "",
		"~/alice/home/mine":        "",
	} {
		if links, err := cn.sharesShowing(slug); err != nil || shareShownTargets(links) != want {
			t.Errorf("%s is shown by %q, %v; want %q", slug, shareShownTargets(links), err, want)
		}
	}
	if _, err := cn.LiftShares([]string{"main/plans/next"}, "", nil); err != nil {
		t.Fatal(err)
	}
	if links, err := cn.sharesShowing("main/plans/next"); err != nil || shareShownTargets(links) != "main/plans/" {
		t.Errorf("with its own link moving, next is shown by %q, %v", shareShownTargets(links), err)
	}
	shareShownDamaged(t, cn)
	if links, err := cn.sharesShowing("main/bare/two"); err == nil {
		t.Errorf("with the links damaged: %v and no error", links)
	}
	if links, err := cn.sharesShowing("~/alice/home/mine"); err != nil || links != nil {
		t.Errorf("a private page, which no link can show, with the links damaged: %v, %v", links, err)
	}
	cn.Cfg.ShareLinks = false
	if links, err := cn.sharesShowing("main/plans/next"); err != nil || links != nil {
		t.Errorf("with share links off: %v, %v; want none, the damaged file not read", links, err)
	}
}

// A page in a shared folder whose tags can't be read is not said to be
// shown by none.
func TestAnUnreadPageIsNotSaidToBeUnshared(t *testing.T) {
	cn := shareShownWiki(t, "main/plans/")
	path := cn.PagePathKey("main/plans/next")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("next.md", path); err != nil {
		t.Fatal(err)
	}
	if links, err := cn.sharesShowing("main/plans/next"); err == nil {
		t.Errorf("shown by %q and no error", shareShownTargets(links))
	}
}

// Who has an account and is in the page's space is told of its links, or
// that they can't be told; no one else is told anything.
func TestWhoIsToldOfShareLinks(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	cn.Cfg.ShareLinks = true
	for _, slug := range []string{"dev/f/x", "main/f/x"} {
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", "# X\n")
		shareOpenLink(t, cn, strings.TrimSuffix(slug, "/x"), true)
	}
	told := map[string][]string{"dev/f/x": {"alice"}, "main/f/x": {"alice", "bob", "dana", "vera"}}
	for _, damaged := range []bool{false, true} {
		if damaged {
			shareShownDamaged(t, cn)
		}
		for slug, who := range told {
			for _, name := range []string{"alice", "bob", "carol", "dana", "vera", store.Visitor, ""} {
				said, err := cn.ShareSaidTo(access.AsUser(name), slug)
				want := slices.Contains(who, name)
				if (said != nil) != (want && !damaged) || (err != nil) != (want && damaged) {
					t.Errorf("%q asks of %s (the links damaged: %v): %v, %v; want them told: %v", name, slug, damaged, said, err, want)
				}
			}
		}
	}
}
