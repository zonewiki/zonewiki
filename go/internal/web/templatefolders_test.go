package web

import (
	"bytes"
	"net/url"
	"regexp"
	"slices"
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
// private space's, and the user's personal space's, to someone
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
		{"alice", "/new", []string{"its members see it (in dev/)", "Only you (in ~/alice/home/)"}},
		{"bob", "/new", []string{"only you see it (in ~/bob/home/)"}},
		{"alice", "/import", []string{"its members see the pages (dev/)", "your private pages (~/alice/home/)", "only you (~/alice/journal/)"}},
		{"bob", "/import", []string{"only you see them (in ~/bob/home/)"}},
	} {
		body := d.do(c.user, "GET", c.path, nil).Body.String()
		for _, want := range c.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s for %s doesn't say %q", c.path, c.user, want)
			}
		}
	}
}

// Each choice of /new and /import names the folder its page lands in, a
// private one too: read off the form, then a page made by each.
func TestTheNewAndImportPagesNameWhereThePagesLand(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := wk.Spaces.MakeSpaceOp(access.AsUser("alice"), "dev", "Dev", nil); err != nil {
		t.Fatal(err)
	}
	d := &twoRootsDoors{t: t, wk: wk, h: web(wk).NewHandler()}
	choice := regexp.MustCompile(`(?s)<option value="([^"]*)"[^>]*>[^<]*?\((?:in )?([^()]*)/\)</option>`)
	for _, c := range []struct {
		path string
		want []string // the choices that name a folder
	}{
		{"/new", []string{"group:dev", "private"}},
		{"/import", []string{"group:dev", "private", "private:journal"}},
	} {
		var got []string
		for _, m := range choice.FindAllStringSubmatch(d.do("alice", "GET", c.path, nil).Body.String(), -1) {
			who, named := m[1], m[2]
			got = append(got, who)
			landed := ""
			if c.path == "/new" {
				landed, _ = strings.CutPrefix(d.do("alice", "POST", "/new", url.Values{"slug": {"plan"}, "for": {who}}).Header().Get("Location"), "/edit/")
			} else {
				var err error
				if landed, err = wk.ImportFolder(access.AsUser("alice"), who, "plan", ""); err != nil {
					t.Fatal(err)
				}
			}
			if landed != named+"/plan" {
				t.Errorf("%s, %q names %s/, the page lands at %q", c.path, who, named, landed)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s names a folder for %q, want %q", c.path, got, c.want)
		}
	}
}

// A page for a space the user can't choose (any more) is refused, as an
// import is (ImportSpace), and never made in the main space instead.
func TestANewPageForASpaceNotTheUsersIsMadeNowhere(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	if _, err := wk.Spaces.MakeSpaceOp(access.AsUser("alice"), "dev", "Dev", nil); err != nil {
		t.Fatal(err)
	}
	d := &twoRootsDoors{t: t, wk: wk, h: web(wk).NewHandler()}
	for _, who := range []string{"group:dev", "group:none", "private:journal"} {
		w := d.do("bob", "POST", "/new", url.Values{"slug": {"salaries"}, "for": {who}})
		if w.Code < 400 || d.text("main/salaries") != "" {
			t.Errorf("for %s: %d to %q, main/salaries holds %q", who, w.Code, w.Header().Get("Location"), d.text("main/salaries"))
		}
	}
}
