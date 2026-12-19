package render

// What a move reads of a page's relative upload links agrees with what
// the render resolves (pages' TakenText, design 6a finding 12).

import (
	"slices"
	"testing"
)

// The render asks Env.Uploads of a markdown destination as written:
// a backslash escape and a character reference are handed on undecoded
// (the resolver refuses them), as a move reads them too.
func TestUploadsIsAskedOfTheDestinationAsWritten(t *testing.T) {
	t.Parallel()
	var asked []string
	render(t, "[e](\\_assets/e.png) [n](&#95;assets/n.png) ![i](<_assets/a b.png>)\n\n[r][x]\n\n[x]: _assets/r.png\n",
		Env{Uploads: func(h string) (string, bool) { asked = append(asked, h); return "", false }})
	for _, w := range []string{`\_assets/e.png`, `&#95;assets/n.png`, `_assets/a b.png`, `_assets/r.png`} {
		if !slices.Contains(asked, w) {
			t.Errorf("not asked %q: asked %q", w, asked)
		}
	}
}

// AttrLinks finds each link the render resolves in raw HTML, decoded,
// also after markup that runs on (an unclosed comment, which markdown
// takes for text), where a reading from the text's start would stop.
func TestAttrLinksFindsWhatTheRenderResolves(t *testing.T) {
	t.Parallel()
	text := "a <!-- b\n\n<img src=\"_assets/&#97;.png\" srcset=\"_assets/s.png 2x\"> <video poster=_assets/p.png>\n"
	var got []string
	for _, a := range AttrLinks([]byte(text)) {
		got = append(got, a.Link)
		if text[a.Start:a.End] == "" {
			t.Errorf("%q spans nothing", a.Link)
		}
	}
	if w := []string{"_assets/a.png", "_assets/s.png", "_assets/p.png"}; !slices.Equal(got, w) {
		t.Errorf("%q, want %q", got, w)
	}
	var resolved []string
	render(t, text, Env{Uploads: func(h string) (string, bool) { resolved = append(resolved, h); return "", false }})
	for _, r := range resolved {
		if !slices.Contains(got, r) {
			t.Errorf("the render resolves %q, which AttrLinks misses", r)
		}
	}
}
