package pagefiles

import (
	"strings"
	"testing"
	"zonewiki/internal/place"
)

// The writers' link (/api/upload, upload_file): relative from the page's
// file where the file is kept with the page, read back by ResolveUpload as
// that very file; the address where no page's link can be written.
func TestPageUploadURLWritesTheRelativeFormForItsPage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p                place.Place
		page, file, want string
		relative         bool
	}{
		{place.Everyone(), "plans", "a.png", "_assets/a.png", true},
		{place.Everyone(), "/recipes/soup/", "My Deck.pdf", "../_assets/My%20Deck.pdf", true},
		{place.Everyone(), "wiki-guide", "a.png", "_assets/a.png", true}, // UploadPlace's for the guide
		{uploadLinksDev, "spaces/dev/x", "a.png", "_assets/a.png", true},
		{uploadLinksDev, "spaces/dev/recipes/soup", "a.png", "../_assets/a.png", true},
		{uploadLinksDev, "spaces/dev/recipes/soup.md", "a.png", "../_assets/a.png", true},
		{uploadLinksAlice, "spaces/~/alice/notes/x", "a.png", "../_assets/a.png", true},
		{uploadLinksJournal, "spaces/~/alice/journal/x", "a.png", "_assets/a.png", true},
		// No page's link: the address, built from the place.
		{place.Everyone(), "", "a.png", "/_assets/a.png", false},
		{uploadLinksDev, "spaces/kiln/x", "a.png", "/spaces/dev/_assets/a.png", false},
		{uploadLinksDev, "spaces/dev/../x", "a.png", "/spaces/dev/_assets/a.png", false},
		{uploadLinksJournal, "spaces/~/alice/x", "a.png", "/spaces/~alice/journal/_assets/a.png", false},
		{place.PlaceOfTask("k3x9"), "k3x9", "a.png", "/_tasks/files/k3x9/_assets/a.png", false},
		{place.Place{}, "x", "a.png", "", false},
	} {
		got := PageUploadURLIn(place.OneStore, c.p, c.page, c.file)
		if got != c.want {
			t.Errorf("PageUploadURL(%v, %q, %q) = %q; want %q", c.p, c.page, c.file, got, c.want)
		}
		if !c.relative {
			continue
		}
		rel := strings.Trim(c.page, "/")
		if name, ok := ResolveUploadIn(place.OneStore, c.p, rel, got); !ok || name != c.file {
			t.Errorf("ResolveUpload(%v, %q, %q) = %q, %v; want %q", c.p, rel, got, name, ok, c.file)
		}
	}
}

// A relative link written with spaces in the name is made a link, as an
// address written so is; anything else that only looks like one stays.
func TestEncodeUploadLinksTakesRelativeSpacedLinks(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"![a](_assets/a b.png)":            "![a](_assets/a%20b.png)",
		"[d](../../_assets/My Deck.pdf) x": "[d](../../_assets/My%20Deck.pdf) x",
		"[d](./_assets/a b.pdf)":           "[d](./_assets/a%20b.pdf)",
		"[d](/spaces/dev/_assets/a b.pdf)": "[d](/spaces/dev/_assets/a%20b.pdf)",
		"[d](_assets/a%20b.pdf)":           "[d](_assets/a%20b.pdf)",
		"[d](x/_assets/a b.pdf)":           "[d](x/_assets/a b.pdf)",
		"[d](.../_assets/a b.pdf)":         "[d](.../_assets/a b.pdf)",
		"`[d](_assets/a b.pdf)`":           "`[d](_assets/a b.pdf)`",
		// Each link alone, a title not part of the name (review 6a4, finding 2).
		"[p](_assets/a.pdf#page=3) and [b](_assets/c d.pdf)": "[p](_assets/a.pdf#page=3) and [b](_assets/c%20d.pdf)",
		"[x](_assets/a.png (v1.2))":                          "[x](_assets/a.png (v1.2))",
	} {
		if got := EncodeUploadLinks(in, nil); got != want {
			t.Errorf("EncodeUploadLinks(%q) = %q; want %q", in, got, want)
		}
	}
}

// A link whose name has a "]", a parenthesis that doesn't close or a title
// after it is made a link where its file is there (exists), and only then
// (review 6a4 round 2, finding 2).
func TestEncodeUploadLinksTakesANameWhoseFileIsThere(t *testing.T) {
	t.Parallel()
	exists := func(t string) bool {
		return t == "/spaces/dev/_assets/Scan [2] copy.pdf" || t == "/spaces/dev/_assets/smile :) b.png" || t == "_assets/x y.pdf"
	}
	for in, want := range map[string]string{
		"[a](/spaces/dev/_assets/Scan [2] copy.pdf) x":      "[a](/spaces/dev/_assets/Scan%20%5B2%5D%20copy.pdf) x",
		"[e](/spaces/dev/_assets/smile :) b.png)":           "[e](/spaces/dev/_assets/smile%20%3A%29%20b.png)",
		"[c](_assets/x y.pdf (title)) [d](_assets/a b.pdf)": "[c](_assets/x%20y.pdf (title)) [d](_assets/a%20b.pdf)",
		"[a](/spaces/dev/_assets/Scan [3] copy.pdf)":        "[a](/spaces/dev/_assets/Scan [3] copy.pdf)",
	} {
		if got := EncodeUploadLinks(in, exists); got != want {
			t.Errorf("EncodeUploadLinks(%q) = %q; want %q", in, got, want)
		}
	}
}
