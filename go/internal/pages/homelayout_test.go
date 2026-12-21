package pages

import "testing"

// The wiki's home, never renamed or deleted, is where the layout keeps
// it: main/index, where main/a beside it is a page like any other.
func TestHomeLayoutProtectsTheMainHome(t *testing.T) {
	t.Parallel()
	spaced := linksReadersWiki(t)
	if !spaced.IsProtected("main/index") || spaced.IsProtected("main/a") {
		t.Errorf("main/index protected %v, main/a %v; want true, false",
			spaced.IsProtected("main/index"), spaced.IsProtected("main/a"))
	}
}
