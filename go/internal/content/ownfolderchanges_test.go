package content

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/store/storetest"
)

// Changes says a folder's move to who sees all of it with the folder's
// name whole, a space in it too; who sees one side reads nothing of the
// other.
func TestChangesNameAnOwnFolderWhole(t *testing.T) {
	cn := testContent(t, map[string]string{"~/alice/home/index": "# A\n", "main/index": "# M\n", "dev/index": "# D\n"})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob:dev", "carol")
	storetest.GitOn(t, cn.Store)
	text := "# A\n"
	for _, c := range []struct {
		folder  string
		readers []string
	}{{"~/alice/home/", []string{"alice"}}, {"dev/", []string{"alice", "bob"}}, {"main/", []string{"alice", "bob", "carol"}}} {
		msg := "Move " + c.folder + "how to quit/ to " + c.folder + "on time, now/"
		accesstest.Land(t, cn.Access, "alice", "Create", map[string]*string{c.folder + "how to quit/a.md": &text})
		accesstest.Land(t, cn.Access, "alice", msg, map[string]*string{c.folder + "how to quit/a.md": nil, c.folder + "on time, now/a.md": &text})
		for _, user := range []string{"alice", "bob", "carol"} {
			log, err := cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 50)
			if err != nil {
				t.Fatal(err)
			}
			var said []string
			for _, e := range log {
				said = append(said, e.Msg)
			}
			if got, want := slices.Contains(said, msg), slices.Contains(c.readers, user); got != want {
				t.Errorf("%s reads %q: %v, want %v; of %q", user, msg, got, want, said)
			}
		}
	}
}
