package pages

import (
	"testing"
	"zonewiki/internal/store/storetest"
)

// A page's History says a folder's move to who sees all of it with the
// folder's name whole, a space in it too.
func TestPageLogNamesAnOwnFolderWhole(t *testing.T) {
	pg := testPages(t, map[string]string{"~/alice/home/index": "# A\n", "main/index": "# M\n", "dev/index": "# D\n"})
	withGroups(t, pg, nil, "alice:dev", "bob:dev")
	storetest.GitOn(t, pg.Store)
	for user, folder := range map[string]string{"alice": "~/alice/home/", "bob": "dev/"} {
		msg := "Move " + folder + "how to quit/ to " + folder + "on time, now/"
		text := "# A\n"
		storeLand(t, pg, "alice", "Create", map[string]*string{folder + "how to quit/a.md": &text})
		storeLand(t, pg, "alice", msg, map[string]*string{folder + "how to quit/a.md": nil, folder + "on time, now/a.md": &text})
		if got, _ := moveRowsNewest(t, pg, user, folder+"on time, now/a.md"); got != msg {
			t.Errorf("%s reads %q, want %q", user, got, msg)
		}
	}
}
