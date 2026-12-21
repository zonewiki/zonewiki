package pages

import "testing"

// The wiki's home, never renamed or deleted, is where the layout keeps
// it: index in one repository, main/index with a repository per space,
// where main/a beside it is a page like any other.
func TestHomeLayoutProtectsTheMainHome(t *testing.T) {
	t.Parallel()
	if one := testPages(t, nil); !one.IsProtected("index") {
		t.Error("index in one repository: not protected")
	}
	spaced := linksReadersWiki(t)
	if !spaced.IsProtected("main/index") || spaced.IsProtected("main/a") {
		t.Errorf("with a repository per space: main/index protected %v, main/a %v; want true, false",
			spaced.IsProtected("main/index"), spaced.IsProtected("main/a"))
	}
}
