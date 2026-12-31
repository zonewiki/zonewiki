package web

import (
	"bytes"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// The folder hints of import.html and new.html (wikiFolders) and of
// users.html (usersData) read as the folders they name: each argument in its place (a private space's user before its
// name), the user mark escaped like the rest.
func TestTemplateFolderHintsNameTheFolders(t *testing.T) {
	t.Parallel()
	sh := &pageShell{User: "alice", SpaceLabels: map[string]string{"dev": "Dev"}, MainLabel: "Everyone"}
	folders := wikiFolders{"alice"}
	for _, c := range []struct {
		name string
		data viewData
		want []string
	}{
		{"import.html", &importView{formSpaces: formSpaces{Folders: folders, Main: true, Groups: []string{"dev"}, PrivateSpaces: []people.Space{{Name: "journal", Title: "Journal"}}}},
			[]string{"its members see the pages (dev/)", "your private pages (~/alice/home/)", "only you (~/alice/journal/)"}},
		{"import.html", &importView{formSpaces: formSpaces{Folders: folders, Main: true}},
			[]string{"only you see them (in ~/alice/home/)"}},
		{"new.html", &newPageView{formSpaces: formSpaces{Folders: folders, Main: true, Groups: []string{"dev"}}},
			[]string{"its members see it (in dev/)", "Only you (in ~/alice/home/)"}},
		{"new.html", &newPageView{formSpaces: formSpaces{Folders: folders, Main: true}},
			[]string{"only you see it (in ~/alice/home/)"}},
		{"users.html", &usersView{Users: []userRow{{Name: "bob", Private: true, PrivateFolder: "~/bob/home"}}, Stray: []string{"~/gone"}},
			[]string{"in <code>~/bob/home/</code>, seen by no one", "<code>~/gone</code>. Add the user of that name"}},
	} {
		c.data.setShell(sh)
		var b bytes.Buffer
		if err := templates.ExecuteTemplate(&b, c.name+"/body", c.data); err != nil {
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
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.FileSettings(t, wk)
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
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice")
	wikitest.FileSettings(t, wk)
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
		{"/new", []string{"group:dev", "private", "private:journal"}},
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

// A page for a space the user can't choose (any more) is refused in the
// words an import is (ImportSpace), a space that is there as one that
// isn't, and never made in the main space instead, nor where a name typed
// with its place says; with in=, the folder view's, for= says nothing.
func TestANewPageForASpaceNotTheUsersIsMadeNowhere(t *testing.T) {
	t.Parallel()
	d := newPageDoors(t)
	_, want := d.wk.ImportSpace(access.AsUser("bob"), "group:dev", "")
	if want == nil {
		t.Fatal("bob may import into dev")
	}
	for _, who := range []string{"group:dev", "group:none", "private:journal", "main", "x"} {
		for _, typed := range []string{"salaries", "main/salaries"} {
			w := d.do("bob", "POST", "/new", url.Values{"slug": {typed}, "for": {who}})
			if w.Code != http.StatusBadRequest || strings.TrimSpace(w.Body.String()) != want.Error() || newPageThere(d, "main/salaries") {
				t.Errorf("%s for %s: %d %q to %q, want %q", typed, who, w.Code, w.Body.String(), w.Header().Get("Location"), want)
			}
		}
	}
	if w := d.do("bob", "POST", "/new", url.Values{"slug": {"Open"}, "for": {"group:dev"}, "in": {"main"}}); w.Header().Get("Location") != "/edit/main/open" {
		t.Errorf("with in=main: %d to %q", w.Code, w.Header().Get("Location"))
	}
}

// With the main space chosen a name alone lands in the main space's
// folder, as an import's does; one typed with a folder stays as typed,
// and in a folder of a space the user doesn't see, or of none, it is
// made nowhere.
func TestANewPageInTheMainSpaceLandsInItsFolder(t *testing.T) {
	t.Parallel()
	d := newPageDoors(t)
	for _, c := range []struct{ user, typed, private, want string }{
		{"alice", "My Plan", "", "main/my-plan"},
		{"bob", "Team Plan", "", "main/team-plan"},
		{"alice", "main/x", "", "main/x"},
		{"alice", "dev/x", "", "dev/x"},
		{"alice", "~/alice/home/x", "", "~/alice/home/x"},
		{"alice", "Mine", "1", "~/alice/home/mine"},
		{"bob", "dev/plans", "", ""},
		{"bob", "none/plans", "", ""},
		{"bob", "x_y/plans", "", ""},           // no space's name
		{"bob", "private/alice/plans", "", ""}, // an older wiki's address of a private page
		{"bob", "~/alice/home/plans", "", ""},
		{"bob", "~/alice/home", "", ""},
	} {
		form := url.Values{"slug": {c.typed}}
		if c.private != "" {
			form.Set("private", c.private)
		} else if c.user == "alice" { // who is in a space has the For menu, bob the Private box
			form.Set("for", "")
		}
		w := d.do(c.user, "POST", "/new", form)
		landed, _ := strings.CutPrefix(w.Header().Get("Location"), "/edit/")
		if landed != c.want || c.want != "" && !newPageThere(d, c.want) || c.want == "" && w.Code < 400 {
			t.Errorf("%s types %q: %d to %q, want %q", c.user, c.typed, w.Code, landed, c.want)
		}
	}
	for _, rel := range []string{"main/dev/plans", "main/none/plans", "main/x_y/plans", "main/private/alice/plans", "dev/plans", "main/~/alice/home", "main/alice/home"} {
		if newPageThere(d, rel) {
			t.Errorf("%s was made", rel)
		}
	}
}

// newPageThere: the page slug is there, to alice, who sees every space.
func newPageThere(d *twoRootsDoors, slug string) bool {
	return d.do("alice", "GET", "/page/"+slug, nil).Code == http.StatusOK
}

// newPageDoors: a wiki with the space dev, alice's alone, and bob in none.
func newPageDoors(t *testing.T) *twoRootsDoors {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.FileSettings(t, wk)
	if _, err := wk.Spaces.MakeSpaceOp(access.AsUser("alice"), "dev", "Dev", nil); err != nil {
		t.Fatal(err)
	}
	return &twoRootsDoors{t: t, wk: wk, h: web(wk).NewHandler()}
}
