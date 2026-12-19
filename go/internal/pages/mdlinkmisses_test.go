package pages

import (
	"reflect"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// Under SpaceStores (a From handed in) a markdown link resolves in its
// page's space: a rel the reader may not see is left out with no page
// asked of, an href above the space's top or naming no space is reported
// by its text (→ ""), the skip rules stay (an extension, a folder,
// "/page/", "../.md", an external link, Zonewiki's own _folders: the
// first name inside the space).
func TestMdLinkMissesInTheSpace(t *testing.T) {
	t.Parallel()
	dev, _ := place.FromPage(place.SpaceStores, "dev/notes/p")
	text := "[a](a.md) [b](../b) [c](../../c.md) [d](/page/secret/d) [e](/page/nowhere) " +
		"[f](f.png) [g](g/) [h](/page/) [i](../.md) [j](https://x.org/j) [k](/page/main/k) " +
		"[v](../_views/v) [w](/page/_views/w)"
	var asked []string
	sees := func(rel string) bool { asked = append(asked, "sees "+rel); return rel != "secret/d" }
	isPage := func(rel string) bool {
		asked = append(asked, "page "+rel)
		return rel == "main/k"
	}
	got := MdLinkMisses(text, dev, sees, isPage)
	want := map[string]string{"[a](a.md)": "dev/notes/a", "[b](../b)": "dev/b", "[c](../../c.md)": "", "[e](/page/nowhere)": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("misses: %v; want %v", got, want)
	}
	if slices.Contains(asked, "page secret/d") || !slices.Contains(asked, "sees secret/d") {
		t.Errorf("a rel the reader may not see was asked whether it is a page, or never asked of sees: %q", asked)
	}
}
