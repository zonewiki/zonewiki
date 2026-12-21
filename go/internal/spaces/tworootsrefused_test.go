package spaces

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// twoRootsRefused: a wiki on two roots: main/a and dev/b kept in the
// stores main and dev (Data/main, Data/dev under place.SpaceStores, each
// its own repository), alice an admin in the group dev, bob in none.
// Skipped without git, or where the wiki is kept in another store.
type twoRootsRefused struct {
	t  *testing.T
	wk *spacesTestWiki
}

// twoRootsRefusedHome: alice's own space's store (her quick notes, and
// where a space she makes private goes).
const twoRootsRefusedHome = "~/alice/home"

// twoRootsRefusedWiki: a twoRootsRefused, set up.
func twoRootsRefusedWiki(t *testing.T) *twoRootsRefused {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	wk := testSpaces(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", twoRootsRefusedHome + "/x": "# X\n"})
	wk.Content.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", twoRootsRefusedHome})
	wk.Content.Cfg.Caps.History = true
	if err := wk.Content.GitSetup(); err != nil {
		t.Fatal(err)
	}
	spacesWithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	return &twoRootsRefused{t: t, wk: wk}
}

// git: git's output in the store key's repository.
func (d *twoRootsRefused) git(key string, args ...string) string {
	d.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", filepath.Join(d.wk.Cfg.Data, key)}, args...)...).Output()
	if err != nil {
		d.t.Fatalf("git %v in %s: %v", args, key, err)
	}
	return strings.TrimSpace(string(out))
}

// text: the page's file's text ("" none).
func (d *twoRootsRefused) text(rel string) string {
	b, _ := os.ReadFile(filepath.Join(d.wk.Cfg.Data, filepath.FromSlash(rel)+".md"))
	return string(b)
}

// twoRootsRefusedYes: op run as a door runs it: asked first where it
// asks (a move to another space, shared.AskError), then with the yes to
// that question.
func twoRootsRefusedYes(t *testing.T, op func(yes string) error) error {
	t.Helper()
	err := op("")
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		err = op(spacesAskDigest(t, err))
	}
	return err
}
