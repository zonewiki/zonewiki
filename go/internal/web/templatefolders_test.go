package web

import (
	"bytes"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// The folder hints of import.html and new.html (wikiFolders) and of
// users.html (usersData), here under the old layout, read as the folders
// they name: each argument in its place (a private space's user before its
// name), the user mark escaped like the rest.
func TestTemplateFolderHintsNameTheFolders(t *testing.T) {
	sh := &pageShell{User: "alice", SpaceLabels: map[string]string{"dev": "Dev"}, MainLabel: "Everyone"}
	old := wikiFolders{place.OneStore, "alice"}
	for _, c := range []struct {
		name string
		data viewData
		want []string
	}{
		{"import.html", &importView{Folders: old, Main: true, Groups: []string{"dev"}, PrivateSpaces: []people.Space{{Name: "journal", Title: "Journal"}}},
			[]string{"its members see the pages (spaces/dev/)", "your private pages (spaces/~/alice/)", "only you (spaces/~/alice/journal/)"}},
		{"import.html", &importView{Folders: old, Main: true},
			[]string{"only you see them (in spaces/~/alice/)"}},
		{"new.html", &newPageView{Folders: old, Main: true, Groups: []string{"dev"}},
			[]string{"its members see it (in spaces/dev/)", "Only you (in spaces/~/alice/)"}},
		{"new.html", &newPageView{Folders: old, Main: true},
			[]string{"only you see it (in spaces/~/alice/)"}},
		{"users.html", &usersView{Users: []userRow{{Name: "bob", Private: true, PrivateFolder: "spaces/~/bob"}}, UsersFolder: "spaces/~", Stray: []string{"spaces/~/gone"}},
			[]string{"in <code>spaces/~/bob/</code>, seen by no one", "A folder <code>spaces/~/&lt;name&gt;/</code> is for"}},
	} {
		c.data.setShell(sh)
		var b bytes.Buffer
		if err := views[c.name].ExecuteTemplate(&b, "body", c.data); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, want := range c.want {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s: no %q in\n%s", c.name, want, b.String())
			}
		}
	}
}

// On a wiki with a store per space /new and /import name the folders its
// spaces are kept in, none of the old layout's: a made space's, a
// private space's, and the one all of the user's own lie in, to someone
// in a space and to someone in none.
func TestTheNewAndImportPagesNameTheFoldersOfTheWikisLayout(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := wk.Spaces.MakeSpaceOp(access.AsUser("alice"), "dev", "Dev", nil); err != nil {
		t.Fatal(err)
	}
	d := &twoRootsDoors{t: t, wk: wk, h: web(wk).NewHandler()}
	for _, c := range []struct {
		user, path string
		want       []string
	}{
		{"alice", "/new", []string{"its members see it (in dev/)", "Only you (in ~/alice/)"}},
		{"bob", "/new", []string{"only you see it (in ~/bob/)"}},
		{"alice", "/import", []string{"its members see the pages (dev/)", "your private pages (~/alice/)", "only you (~/alice/journal/)"}},
		{"bob", "/import", []string{"only you see them (in ~/bob/)"}},
	} {
		body := d.do(c.user, "GET", c.path, nil).Body.String()
		for _, want := range c.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s for %s doesn't say %q", c.path, c.user, want)
			}
		}
	}
}
