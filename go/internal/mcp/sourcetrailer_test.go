package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// The Source trailer of a hand commit in main's store, naming alice's
// journal page and dev's, is read per reader in the tool history, of the
// page and of the recent changes (byAuthor after CommitSaid,
// HideSourceNames): alice and bob, who read main whole, as written, as it
// was made by hand; a visitor and alice's connection given dev alone read
// no rel of either (the connection may name dev's page, which it reads, in
// another row), the visitor the part from outside still.
func TestSourceTrailerHiddenPerReader(t *testing.T) {
	spacedWk, _ := wikitest.DoorsWikis(t)
	slug, named := wikitest.SourceTrailerCommit(t, spacedWk)
	written := "from " + wikitest.SourceTrailerOutside + " and https://zone.example/" + named[0] + " and " + named[1]
	dev := []string{"dev"}
	readers := map[string]asker.Asker{
		"alice": access.AsUser("alice"), "bob": access.AsUser("bob"), "a visitor": access.AsUser(store.Visitor),
		"conn": access.Less{NoPrivate: true, Spaces: &dev}.Asker("alice"),
	}
	for _, args := range []map[string]any{{"slug": slug}, {}} {
		for name, who := range readers {
			text, _ := spacedToolsCall(t, spacedWk, "history", args, who)
			for _, rel := range named {
				if shown := strings.Contains(text, rel); shown != (name == "alice" || name == "bob") && !(name == "conn" && rel == named[1]) {
					t.Errorf("%s, history %v: %s shown %v: %.2000s", name, args, rel, shown, text)
				}
			}
			if (name == "alice" || name == "bob") && !strings.Contains(text, "; "+written) {
				t.Errorf("%s, history %v: no %q: %.2000s", name, args, written, text)
			}
			if name == "a visitor" && (!strings.Contains(text, wikitest.SourceTrailerOutside) || !strings.Contains(text, "a private page")) {
				t.Errorf("a visitor, history %v: the Source isn't kept where it names no place: %.2000s", args, text)
			}
		}
	}
}
