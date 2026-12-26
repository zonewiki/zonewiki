package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A new name typed into the rename dialog without a slash means the
// page's own folder, whichever space that is in: the page goes to no
// other space, whatever the name (a space's, a folder's), and nobody is
// asked.
func TestARenameToANameAloneStaysInThePagesFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ slug, typed, want string }{
		{"main/garden-shed", "Garden Shed 2027", "main/garden-shed-2027"},
		{"main/projects/x", " Barn ", "main/projects/barn"},
		{"dev/c", "ops", "dev/ops"},
		{"dev/c", "main", "dev/main"},
		{"~/alice/home/notes/x", "dev", "~/alice/home/notes/dev"},
	} {
		d := linksDoorsWiki(t, map[string]string{"main/garden-shed": "# S\n", "main/projects/x": "# S\n", "dev/c": "# S\n", "~alice/notes/x": "# S\n"})
		for from, at := range map[string]string{"page": "/page/", "edit": "/edit/"} {
			w := d.do("alice", "POST", "/rename/"+c.slug, url.Values{"new_name": {c.typed}, "from": {from}})
			if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != at+c.want {
				t.Errorf("%s renamed to %q: %d %q, want %s", c.slug, c.typed, w.Code, got, at+c.want)
			}
			w = d.do("alice", "POST", "/rename/"+c.want, url.Values{"new_name": {c.slug}}) // back, for the other door
			if w.Code != http.StatusFound || w.Header().Get("Location") != "/page/"+c.slug {
				t.Errorf("%s renamed back: %d %q", c.want, w.Code, w.Header().Get("Location"))
			}
		}
	}
}

// A note renamed to a name alone stays a note, its stamp before the name,
// unless the name typed begins with a stamp; a full address is taken as
// typed, and a page that is no note gets no stamp.
func TestANoteRenamedToANameAloneKeepsItsStamp(t *testing.T) {
	t.Parallel()
	const home, stamp = "~/alice/home/", "2026-12-24_10-15-00_"
	for _, c := range []struct{ slug, typed, want string }{
		{home + stamp + "shed", "Garden shed", home + stamp + "garden-shed"},
		{home + stamp + "shed", "2025-01-02_03-04-05_Garden shed", home + "2025-01-02_03-04-05_garden-shed"},
		{home + stamp + "shed", "2025-01-02 barn", home + stamp + "2025-01-02-barn"}, // a date is no stamp
		{home + stamp + "shed", home + "garden-shed", home + "garden-shed"},
		{home + "shed", "Garden shed", home + "garden-shed"},
		{home + "notes/" + stamp + "shed", "Garden shed", home + "notes/garden-shed"},
		{"main/" + stamp + "shed", "Garden shed", "main/garden-shed"},
	} {
		d := linksDoorsWiki(t, map[string]string{c.slug: "# S\n"})
		w := d.do("alice", "POST", "/rename/"+c.slug, url.Values{"new_name": {c.typed}})
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != "/page/"+c.want {
			t.Errorf("%s renamed to %q: %d %q, want %s", c.slug, c.typed, w.Code, got, c.want)
		}
	}
	// Refused, the dialog that opens again holds the full name, stamp and
	// all, and that name sent again comes to the same.
	d := linksDoorsWiki(t, map[string]string{home + stamp + "shed": "# S\n", home + stamp + "taken": "# T\n"})
	where := "/page/" + home + stamp + "shed?rename_name=" + quote(home+stamp+"taken")
	for _, typed := range []string{"Taken", home + stamp + "taken"} {
		if w := d.do("alice", "POST", "/rename/"+home+stamp+"shed", url.Values{"new_name": {typed}}); w.Header().Get("Location") != where {
			t.Errorf("renamed to %q: %d %q, want back to %s", typed, w.Code, w.Header().Get("Location"), where)
		}
	}
	for _, name := range []string{"Taken", home + stamp + "taken"} {
		body := html.UnescapeString(d.do("alice", "GET", "/page/"+home+stamp+"shed?rename_name="+quote(name), nil).Body.String())
		if !strings.Contains(body, `A page named "`+home+stamp+`taken" already exists`) {
			t.Errorf("the dialog sent %q doesn't say it is taken", name)
		}
	}
}

// What a name alone comes to is refused as its full name is, and the
// dialog that opens again holds the full name and says why; a name with a
// slash is a full address as before, never read from the page's folder.
func TestARenameToANameAloneIsRefusedAsItsFullName(t *testing.T) {
	t.Parallel()
	texts := map[string]string{"main/projects/x": "# X\n", "main/projects/taken": "# T\n", "dev/c": "# C\n"}
	d := linksDoorsWiki(t, texts)
	const taken = `A page named "main/projects/taken" already exists`
	for _, c := range []struct{ typed, back, says string }{
		{"Taken", "main/projects/taken", taken},
		{"..", "..", typedClimbSaid("..")},
		{"!!!", "!!!", typedClimbSaid("!!!")},
		{"projects/y", "projects/y", "that folder is in no space"},
		{"/y", "/y", "that folder is in no space"},
		{"main/", "main/", "that folder is in no space"},
	} {
		w := d.do("alice", "POST", "/rename/main/projects/x", url.Values{"new_name": {c.typed}})
		where := "/page/main/projects/x?rename_name=" + quote(c.back)
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
			t.Errorf("renamed to %q: %d %q, want back to %s", c.typed, w.Code, got, where)
			continue
		}
		body := html.UnescapeString(d.do("alice", "GET", where, nil).Body.String())
		if !strings.Contains(body, `value="`+c.back+`"`) || !strings.Contains(body, c.says) {
			t.Errorf("the dialog at %s doesn't hold %q and say %q", where, c.back, c.says)
		}
	}
	// The dialog reads a name alone sent to it as the rename does.
	if body := html.UnescapeString(d.do("alice", "GET", "/page/main/projects/x?rename_name=Taken", nil).Body.String()); !strings.Contains(body, taken) {
		t.Errorf("the dialog sent Taken doesn't say %q", taken)
	}
	// Its own name typed as a title changes nothing and says nothing.
	if w := d.do("alice", "POST", "/rename/dev/c", url.Values{"new_name": {"C"}}); w.Code != http.StatusFound || w.Header().Get("Location") != "/page/dev/c" {
		t.Errorf("dev/c renamed to C: %d %q", w.Code, w.Header().Get("Location"))
	}
	// bob isn't in dev: a name alone tells him no more than a full one.
	alone, full := d.do("bob", "POST", "/rename/dev/c", url.Values{"new_name": {"d"}}), d.do("bob", "POST", "/rename/dev/c", url.Values{"new_name": {"dev/d"}})
	if alone.Code != http.StatusNotFound || alone.Code != full.Code || alone.Body.String() != full.Body.String() {
		t.Errorf("bob, not in dev: %d %q for a name alone, %d %q for the full one", alone.Code, alone.Body, full.Code, full.Body)
	}
	linksDoorsTexts(d, texts)
}
