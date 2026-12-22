package render

import (
	"slices"
	"testing"
)

// AttrValues finds the value of every attribute of every start tag, each
// once and in order, quoted or not, a srcset's marked; nothing outside a
// tag, and nothing of an end tag or of a "<" that opens none.
func TestAttrValuesOfEveryStartTag(t *testing.T) {
	text := []byte(`a="no" <img src="a.png" data-src='b' srcset="c 1x" title=d> 1 < 2 </p> <p class="e">`)
	var got []string
	var srcset []string
	for _, v := range AttrValues(text) {
		got = append(got, string(text[v.Start:v.End]))
		if v.Srcset {
			srcset = append(srcset, string(text[v.Start:v.End]))
		}
	}
	if want := []string{"a.png", "b", "c 1x", "d", "e"}; !slices.Equal(got, want) {
		t.Errorf("values %q, want %q", got, want)
	}
	if !slices.Equal(srcset, []string{"c 1x"}) {
		t.Errorf("srcset values %q", srcset)
	}
	if v := AttrValues([]byte(`<img src="a`)); len(v) != 0 {
		t.Errorf("a tag not closed: %v", v)
	}
}

// EveryAttrLink marks a srcset's candidate a browser drops (words after
// its URL that are no sizes: a name with a space in it) Unshown, and no
// other; one after it is read.
func TestASrcsetCandidateNoBrowserTakesIsUnshown(t *testing.T) {
	text := `<img srcset="/a b.png 1x, /c.png 2x,/d.png 300w 200h , /e.png"> <img src="/f g.png"> <img srcset="/h i.png">`
	var got []string
	for _, a := range EveryAttrLink([]byte(text)) {
		if a.Unshown {
			got = append(got, "no "+a.Link)
		} else {
			got = append(got, a.Link)
		}
	}
	if want := []string{"no /a", "/c.png", "/d.png", "/e.png", "/f g.png", "no /h"}; !slices.Equal(got, want) {
		t.Errorf("links %q, want %q", got, want)
	}
}
