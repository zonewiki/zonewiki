package pages

import "testing"

// The homes never renamed or deleted are where the layout keeps them: the
// wiki's, a user's personal space's, a made space's and a private space's;
// a page beside one is not, nor the bare
// index that was the home of a wiki in one repository, nor a dirty spelling of a home
// (~/Alice/home/index, no one's there).
func TestProtectedHomesAreTheLayouts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		pg        func(*testing.T) *Pages
		protected []string
		not       []string
	}{
		{"a store per space", movedLinksSaidPages,
			[]string{"main/index", "~/alice/home/index", "dev/index", "~/alice/journal/index"},
			[]string{"index", "main/x", "~/alice/home/x", "dev/x", "~/alice/journal/x", "~/Alice/home/index", "~/alice/Home/index"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pg := c.pg(t)
			for _, slug := range c.protected {
				if !pg.IsProtected(slug) {
					t.Errorf("%s: not protected", slug)
				}
			}
			for _, slug := range c.not {
				if pg.IsProtected(slug) {
					t.Errorf("%s: protected", slug)
				}
			}
		})
	}
}
