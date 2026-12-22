package wiki_test

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// The import link on the home of a space with no other page stays while
// another space can't be listed, and shows on no home whose own space
// can't be.
func TestTheImportLinkPastAnUnlistedSpace(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n"})
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta")
	storetest.GitOn(t, wk.Store, "dev", "zeta")
	for _, rel := range []string{"dev/index.md", "zeta/index.md", "~/alice/home/index.md"} {
		text := "# Home\n"
		wikitest.LandTexts(t, wk, "", "Add "+rel, map[string]*string{rel: &text})
	}
	link := func(who, slug string) string { return wk.SpaceImport(&shared.Req{User: access.AsUser(who)}, slug) }
	zeta, dev, own := link("alice", "zeta/index"), link("bob", "dev/index"), link("alice", "~/alice/home/index")
	if zeta == "" || dev == "" || own == "" {
		t.Fatalf("all listed: %q, %q, %q; want all", zeta, dev, own)
	}
	wikitest.Unlisted(t, wk, "dev", "dev/index")
	if got := link("alice", "zeta/index"); got != zeta {
		t.Errorf("zeta's, dev unlisted: %q; want %q", got, zeta)
	}
	if got := link("bob", "dev/index"); got != "" {
		t.Errorf("dev's, unlisted: %q; want none", got)
	}
	wikitest.Unlisted(t, wk, "~/alice/home", "~/alice/home/index")
	if got := link("alice", "~/alice/home/index"); got != "" {
		t.Errorf("alice's own, unlisted, which she writes all the same: %q; want none", got)
	}
}
