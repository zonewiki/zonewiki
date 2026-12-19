package render

import (
	"slices"
	"strings"
	"testing"
)

// A link whose href Env.Refuses refuses is its text alone, as an unsafe
// link's, and not among the Links; one Uploads resolved is not asked, an
// image is not a link, and the rest stay as written.
func TestRefusedLinksAreTheirText(t *testing.T) {
	t.Parallel()
	var asked, links []string
	refuses := func(href string) bool {
		asked = append(asked, href)
		return strings.HasPrefix(href, "../../")
	}
	uploads := func(href string) (string, bool) {
		if href == "../../_assets/a.pdf" {
			return "/uploads/dev/a.pdf", true
		}
		return "", false
	}
	src := "[out](../../main/x.md) [*in*](../x.md) [deck](../../_assets/a.pdf) ![i](../../i.png) <https://x.org/../../y>\n"
	html := render(t, src, Env{Refuses: refuses, Uploads: uploads, Links: &links})
	expectIn(t, html, `<p>out <a href="../x.md"><em>in</em></a> <a href="/uploads/dev/a.pdf">deck</a> <img src="../../i.png" alt="i" />`)
	if strings.Contains(html, "main/x") {
		t.Errorf("a refused link's href rendered:\n%s", html)
	}
	if want := []string{"../x.md", "/uploads/dev/a.pdf", "../../i.png", "https://x.org/../../y"}; !slices.Equal(links, want) {
		t.Errorf("Links = %q; want %q", links, want)
	}
	if want := []string{"../../main/x.md", "../x.md"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q; want the links Uploads left, %q", asked, want)
	}
	// Without Refuses every link stays.
	expectIn(t, render(t, "[out](../../main/x.md)\n", Env{}), `<a href="../../main/x.md">out</a>`)
}
