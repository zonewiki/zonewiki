package pages

import (
	"slices"
	"strings"
	"testing"
)

// WalkFormatUploads hands abs each absolute upload link where a link
// stands (a markdown destination, a raw-HTML link attribute, marked HTML,
// each srcset address, marked Srcset), and marks Unlinked what the move's
// wider reading finds besides: an address in words, in an alt, in an
// inline style's url() with its quotes written as entities. Only what abs
// rewrites changes.
func TestWalkFormatUploadsLinkedAndUnlinked(t *testing.T) {
	text := "![a](/_assets/a.png) see /_assets/b.png\n\n" +
		`<img src="/_assets/c.png" alt="/_assets/d.png" srcset="/_assets/e.png 2x">` + "\n\n" +
		`<div style="background:url(&quot;/_assets/f.png&quot;)">x</div>` + "\n"
	var linked, unlinked, html, srcset []string
	out, ok := WalkFormatUploads(text, "", func(target string) bool { return strings.HasSuffix(target, ".png") }, func(u UploadRef) (string, bool) {
		if u.Unlinked {
			unlinked = append(unlinked, u.File)
			return "", false
		}
		linked = append(linked, u.File)
		if u.HTML {
			html = append(html, u.File)
		}
		if u.Srcset {
			srcset = append(srcset, u.File)
		}
		return "/uploads/main/" + u.File, u.File == "a.png"
	})
	if !ok || out != "![a](/uploads/main/a.png)"+text[len("![a](/_assets/a.png)"):] {
		t.Errorf("ok %v, out %q", ok, out)
	}
	if !slices.Equal(linked, []string{"a.png", "c.png", "e.png"}) || !slices.Equal(html, []string{"c.png", "e.png"}) || !slices.Equal(srcset, []string{"e.png"}) {
		t.Errorf("linked %q, html %q, srcset %q", linked, html, srcset)
	}
	for _, f := range []string{"b.png", "d.png", "f.png"} {
		if !slices.Contains(unlinked, f) {
			t.Errorf("%s not handed as unlinked: %q", f, unlinked)
		}
	}
}

// quoteEntitiesRead reads each quote written as a character reference as
// a double quote, spaces before it, every byte where it was.
func TestQuoteEntitiesReadKeepsOffsets(t *testing.T) {
	in := `url(&quot;a&quot;) &#39;b&#x27; &apos;c&APOS; &amp;`
	got := quoteEntitiesRead(in)
	if want := `url(     "a     ")     "b     "      "c     " &amp;`; got != want || len(got) != len(in) {
		t.Errorf("got %q, want %q", got, want)
	}
}
