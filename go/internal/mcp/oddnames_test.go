package mcp

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// A tool that names a page whose file is a link to itself, and a write to a
// name too long for a file, say what is wrong with the name; who doesn't see the space is told
// what they are told of a name nothing is at.
func TestAToolSaysWhatIsWrongWithAnOddName(t *testing.T) {
	wikitest.OnDiskOnly(t, "a link, and a file's longest name")
	wk, tl := guidesApartWiki(t)
	wikitest.LinkLoops(t, wk, "main", "dev")
	long := strings.Repeat("x", 300)
	bob := access.AsUser("bob")
	for name, want := range map[string]string{
		"loop": "“dev/loop”: a link is where its file would be, and Zonewiki follows no links",
		long:   "“dev/" + long + "”: the name is too long for a file",
	} {
		slug := "dev/" + name
		if _, err := tl.readPage(storeReadsArgs("slug", slug), "", bob); err == nil || name == "loop" && err.Error() != want || name != "loop" && !strings.HasPrefix(err.Error(), "No page ") {
			t.Errorf("read_page %.20s: %v", slug, err)
		}
		_, err := writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", slug, "content", "# N\n"), "", bob)
		if te := (*toolError)(nil); !errors.As(err, &te) || strings.NewReplacer("“", "", "”", "", `"`, "").Replace(err.Error()) != strings.NewReplacer("“", "", "”", "").Replace(want) {
			t.Errorf("write_page %.20s: %v; want %q", slug, err, want)
		}
		for who, user := range guidesApartAskers() {
			for _, write := range []bool{false, true} {
				ask := func(slug string) string {
					var err error
					if write {
						_, err = writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", slug, "content", "# N\n"), "", user)
					} else {
						_, err = tl.readPage(storeReadsArgs("slug", slug), "", user)
					}
					if err == nil {
						t.Fatalf("%s, %.20s: no refusal", who, slug)
					}
					return strings.ReplaceAll(err.Error(), slug, "SLUG")
				}
				if got, plain := ask(slug), ask("dev/nosuch"); got != plain {
					t.Errorf("%s, %.20s: %s\nwant as of a name nothing is at: %s", who, slug, got, plain)
				}
			}
		}
	}
}
