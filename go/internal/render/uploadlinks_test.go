package render

import (
	"slices"
	"testing"
)

// uploadLinksResolver: an Env.Uploads that knows one relative link, as
// the web's would from the page's rel, and records what it was asked.
func uploadLinksResolver(asked *[]string) func(string) (string, bool) {
	return func(href string) (string, bool) {
		*asked = append(*asked, href)
		if href == "_assets/My%20Deck.pdf" || href == "_assets/a.png" {
			return "/uploads/dev/" + href[len("_assets/"):], true
		}
		return "", false
	}
}

// A relative link or image to an upload renders as Env.Uploads resolves
// it, and the page's Files see that URL; one it refuses stays as written.
func TestUploadLinksRenderAsResolved(t *testing.T) {
	t.Parallel()
	var asked, links []string
	src := "![a](_assets/a.png) [deck](_assets/My%20Deck.pdf) [other](../journal/_assets/b.png) <https://x.org/_assets/a.png>\n"
	html := render(t, src, Env{Uploads: uploadLinksResolver(&asked), Links: &links})
	expectIn(t, html, `<img src="/uploads/dev/a.png" alt="a" />`, `<a href="/uploads/dev/My%20Deck.pdf">deck</a>`,
		`<a href="../journal/_assets/b.png">other</a>`, `<a href="https://x.org/_assets/a.png"`)
	want := []string{"/uploads/dev/a.png", "/uploads/dev/My%20Deck.pdf", "../journal/_assets/b.png", "https://x.org/_assets/a.png"}
	if !slices.Equal(links, want) {
		t.Errorf("Links = %q; want %q", links, want)
	}
	if want := []string{"_assets/a.png", "_assets/My%20Deck.pdf", "../journal/_assets/b.png"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q; want only the links' and images' targets %q", asked, want)
	}
}

// Without Env.Uploads (no page: a task's notes, the import report) every
// relative link stays as written.
func TestUploadLinksStayWithoutAPage(t *testing.T) {
	t.Parallel()
	var links []string
	html := render(t, "![a](_assets/a.png) [b](../_assets/b.pdf)\n", Env{Links: &links})
	expectIn(t, html, `<img src="_assets/a.png" alt="a" />`, `<a href="../_assets/b.pdf">b</a>`)
	if want := []string{"_assets/a.png", "../_assets/b.pdf"}; !slices.Equal(links, want) {
		t.Errorf("Links = %q; want %q", links, want)
	}
}
