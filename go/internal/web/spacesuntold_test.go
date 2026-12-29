package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const spacesUntoldSays = "The spaces couldn't all be read just now, so some may be missing here."

// spacesUntoldWiki: alice in dev, with a private space journal, bob in no
// made space and dana an admin in none. page: Spaces as user reads it, but
// for the nonce.
func spacesUntoldWiki(t *testing.T) (wk *wiki.Wiki, page func(user string) string) {
	t.Helper()
	var text strings.Builder
	for _, user := range []string{"alice", "bob", "dana"} {
		text.WriteString("[user " + user + "]\npassword = " + people.HashPassword("p") + "\n")
	}
	text.WriteString("role = admin\n")
	wk, _ = wikitest.ConfigWikiSpaces(t, text.String(), map[string]string{
		"main": "members = everyone, dana:owns\n", "dev": "members = alice:owns\n", "~alice/journal": "title = Journal\n", "~alice/home": "title = Private\n"})
	oneSetTakes(wk)
	one := "# P\n"
	wikitest.LandTexts(t, wk, "alice", "Add a page", map[string]*string{"dev/a.md": &one})
	varies := regexp.MustCompile(`nonce="[^"]*"`)
	return wk, func(user string) string {
		w := httptest.NewRecorder()
		web(wk).showSpaces(w, withUser(httptest.NewRequest("GET", "/spaces", nil), user), http.StatusOK, "", "", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s's Spaces: %d", user, w.Code)
		}
		return html.UnescapeString(varies.ReplaceAllString(w.Body.String(), ""))
	}
}

// spacesUntoldRow: the row of the space name on page, "" where it has none.
func spacesUntoldRow(page, name string) string {
	_, row, _ := strings.Cut(page, `<li data-space="`+name+`">`)
	row, _, _ = strings.Cut(row, "</li>")
	return row
}

// spacesUntoldBad: the text of a space's file that can't be read.
const spacesUntoldBad = "nonsense = 1\n"

// spacesUntoldAway: name of the spaces' files ("" their folder) saying text
// ("": a link that leads nowhere), until back is called.
func spacesUntoldAway(t *testing.T, wk *wiki.Wiki, name, text string) (away, back func()) {
	t.Helper()
	path, kept := wk.Store.StatePath(people.SpaceFilesDir, name), wk.Store.StatePath("kept-aside")
	do := func(errs ...error) {
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		oneSetTakes(wk)
	}
	bad := func() error {
		if text == "" {
			return os.Symlink("nowhere", path)
		}
		return os.WriteFile(path, []byte(text), 0o600)
	}
	return func() { do(os.Rename(path, kept), bad()) },
		func() { do(os.Remove(path), os.Rename(kept, path)) }
}

// Spaces says that some may be missing where the spaces' files can't be
// listed or the main space's can't be read, to everyone alike, and where a
// user's private spaces' can't be listed or one of them read, to that user
// alone. A made space's file that can't be read is told to an admin alone,
// in the space's row, a garbled one's and a link's, as the main space's is
// besides; its members lack it without a word. Everyone else has the healthy
// wiki's page, byte for byte. No folder is called no space's while the files
// can't be listed, nor for a file that can't be read. The admin's row says no
// count of pages that weren't listed, and the start warns of the file as one
// that can't be read, never as one to write anew.
func TestSpacesSaysThatSomeMayBeMissing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file  string
		text  string // what the file says; "": it is a link
		told  string // who is
		other string // whose page is another than the healthy one, untold
		row   string // what dana's row of the file's space says of it
		pages string // how many pages that row says; "": it says no count
		start string // what the start warns of; "": nothing
	}{
		"the spaces' folder":              {"", "", "alice bob dana", "", "", "", ".zone/spaces/main can't be read (the spaces' files couldn't be listed)"},
		"alice's private spaces":          {"~alice", "", "alice", "", "", "", ""},
		"alice's private space, a link":   {"~alice/journal", "", "alice", "", "", "", ""},
		"alice's private space, garbled":  {"~alice/journal", spacesUntoldBad, "alice", "", "", "", ""},
		"alice's personal space, garbled": {"~alice/home", spacesUntoldBad, "", "", "", "", ""},
		"a made space, a link":            {"dev", "", "", "alice dana", "its file can't be read: it is a link, a folder or a device, not a file", "", "dev: its space's file can't be read (it is a link, a folder or a device, not a file"},
		"a made space, garbled":           {"dev", spacesUntoldBad, "", "alice dana", "its file can't be read: .zone/spaces/dev line 1", "1 page", "dev: its space's file can't be read (.zone/spaces/dev line 1"},
		"the main space, a link":          {"main", "", "alice bob dana", "", "its file can't be read: it is a link, a folder or a device, not a file", "0 pages", ".zone/spaces/main can't be read (it is a link, a folder or a device, not a file"},
		"the main space, garbled":         {"main", spacesUntoldBad, "alice bob dana", "", "its file can't be read: .zone/spaces/main line 1", "0 pages", ".zone/spaces/main can't be read (.zone/spaces/main line 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, page := spacesUntoldWiki(t)
			users, healthy := []string{"alice", "bob", "dana"}, map[string]string{}
			for _, user := range users {
				if healthy[user] = page(user); strings.Contains(healthy[user], spacesUntoldSays) {
					t.Errorf("%s is told so of the healthy wiki", user)
				}
			}
			if !strings.Contains(healthy["alice"], `data-space="dev"`) || !strings.Contains(healthy["alice"], `data-private-space="journal"`) {
				t.Fatal("alice's Spaces lacks dev or journal")
			}
			away, back := spacesUntoldAway(t, wk, c.file, c.text)
			away()
			for _, user := range users {
				got, told := page(user), strings.Contains(c.told, user)
				if n := strings.Count(got, spacesUntoldSays); (n == 1) != told || n > 1 {
					t.Errorf("%s is told %d times, want told %v", user, n, told)
				}
				if told && strings.Contains(got, "You are in no space.") {
					t.Errorf("%s is told to be in no space", user)
				}
				if strings.Contains(got, "No space:") {
					t.Errorf("%s reads that a space's folder is no space's", user)
				}
				if n := strings.Count(got, "its file can't be read"); (n == 1) != (user == "dana" && c.row != "") || n > 1 {
					t.Errorf("%s reads %d times of a file that can't be read", user, n)
				}
				if same := got == healthy[user]; same == (told || strings.Contains(c.other, user)) {
					t.Errorf("%s's page is the healthy one: %v", user, same)
				}
			}
			for _, user := range []string{"alice", "bob"} {
				if rows := wk.Spaces.EverySpace(&shared.Req{User: access.AsUser(user)}); len(rows) != 0 {
					t.Errorf("%s, no admin, is given the admin's rows: %v", user, rows)
				}
			}
			row := spacesUntoldRow(page("dana"), c.file)
			if !strings.Contains(row, c.row) {
				t.Errorf("dana's row says %q, want %q", row, c.row)
			}
			if _, pages, _ := strings.Cut(row, `<span class="space-pages">`); !strings.HasPrefix(pages, c.pages+"</span>") && pages+c.pages != "" {
				t.Errorf("dana's row counts %.20q, want %q", pages, c.pages)
			}
			start := strings.Join(wk.Spaces.SpacesStartLines(), "\n")
			if !strings.Contains(start, c.start) || c.start == "" && start != "" {
				t.Errorf("the start warns %q, want %q", start, c.start)
			}
			for _, untrue := range []string{"isn't there", "takes in no one", "no space's file", "everyone:writes"} {
				if strings.Contains(start, untrue) {
					t.Errorf("the start says %q of a file that can't be read: %q", untrue, start)
				}
			}
			back()
			for _, user := range users {
				if page(user) != healthy[user] {
					t.Errorf("%s's page isn't as before once all is read", user)
				}
			}
		})
	}
}

// The files away, or back, at any moment while the page is made: it says
// that some may be missing where it lacks dev, and only there.
func TestSpacesSaysWhatItsOwnReadLeftOut(t *testing.T) {
	t.Parallel()
	for _, heals := range []bool{false, true} {
		said := map[bool]int{}
		for at, changed := 1, true; changed; at++ {
			wk, _ := spacesUntoldWiki(t)
			away, back := spacesUntoldAway(t, wk, "", "")
			change := away
			if heals {
				away()
				change = back
			}
			changed = false
			r, used := withUser(httptest.NewRequest("GET", "/spaces", nil), "alice"), 0
			w := httptest.NewRecorder()
			ctx := oneSetCtx{r.Context(), &used, at, func() { changed = true; change() }}
			web(wk).showSpaces(w, r.WithContext(ctx), http.StatusOK, "", "", nil)
			page := html.UnescapeString(w.Body.String())
			told := strings.Contains(page, spacesUntoldSays)
			if told == strings.Contains(page, `data-space="dev"`) {
				t.Errorf("heals %v, at %d: told %v, though dev is there: %v", heals, at, told, told)
			}
			if changed {
				said[told]++
			}
		}
		if said[!heals] == 0 {
			t.Errorf("heals %v: no change fell while the page was made: the test sees nothing (%v)", heals, said)
		}
	}
}
