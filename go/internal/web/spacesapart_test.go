package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// The Spaces page while dev's pages can't be listed: alice, who isn't in
// dev, gets it as before to the byte; carol, an admin outside dev, gets
// every space's count but dev's, which has none, never 0.
func TestSpacesPagePastAnUnlistedSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, _ := unreadSpaceTasks(t)
	spaces := func(who string) string {
		w := team15aGet(t, wk, who, "/spaces")
		if w.Code != http.StatusOK {
			t.Fatalf("%s's Spaces: %d", who, w.Code)
		}
		return w.Body.String()
	}
	alice, carol := spaces("alice"), spaces("carol")
	if strings.Count(carol, ">1 page</span>") != 2 {
		t.Fatalf("carol's Spaces, all listed, without a count of main and dev: %s", carol)
	}
	wikitest.Unlisted(t, wk, "dev", "dev/a")
	if got := spaces("alice"); got != alice {
		t.Errorf("alice's Spaces: %s; want as before: %s", got, alice)
	}
	if got := spaces("carol"); strings.Count(got, ">1 page</span>") != 1 || strings.Contains(got, ">0 pages</span>") {
		t.Errorf("carol's Spaces: %s", got)
	}
}

// dev's folder replaced by an empty one while Zonewiki runs (its volume
// gone) counts as unread: no one takes the id of a task in it, in the
// answer of a new one.
func TestNewTasksTakeNoIDOfASpaceWhoseFolderWent(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a space's folder")
	wk, ids := unreadSpaceTasks(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	if err := os.Rename(dev, filepath.Join(t.TempDir(), "dev")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dev, 0o755); err != nil {
		t.Fatal(err)
	}
	wk.Access.TaskFiles.ForgetParsed()
	for _, who := range []string{"alice", "carol"} {
		if code, got := unreadSpaceMake(t, wk, who, ids.dev); code != http.StatusCreated || got == "" || got == ids.dev {
			t.Errorf("%s's new task by the id of dev's: %d, %q", who, code, got)
		}
	}
	if es, err := os.ReadDir(dev); err != nil || len(es) > 0 {
		t.Errorf("written into the empty folder: %v, %v", es, err)
	}
}
