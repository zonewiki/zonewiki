package web

import (
	"bytes"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// signsDrawn renders the partial name with data.
func signsDrawn(t *testing.T, name string, data any) string {
	t.Helper()
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, name, data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A place's label stands after the sign it is given, named for a screen
// reader but before "Private", and is escaped; a sign it begins with itself
// stays its text (the browser's twin, placeLabel in js/icons.js:
// tests/test_js_icons.py).
func TestAPlacesLabelIsTextBesideItsSign(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ sign, label, name, want string }{
		{"private", "<b>My</b> & co", "Private", "&lt;b&gt;My&lt;/b&gt; &amp; co"},
		{"people", "<img src=x>", "Shared", "&lt;img src=x&gt;"},
		{"private", "Private", "", "Private"},
		{"private", "Private/<i>", "", "Private/&lt;i&gt;"},
		{"private", "Private · edited today", "", "Private · edited today"},
		{"private", "Private (work)", "", "Private (work)"},
		{"private", "Privateers", "Private", "Privateers"},
		{"private", "👥 Mine", "Private", "👥 Mine"},
		{"people", "🔒 Team", "Shared", "🔒 Team"},
		{"", "🔒 Team", "", "🔒 Team"},
		{"", "", "", ""},
	} {
		got := signsDrawn(t, "place_label", M{"sign": c.sign, "label": c.label})
		want := c.want
		if c.sign != "" {
			want = iconSign(c.sign, c.name) + " " + want
		}
		if got != want {
			t.Errorf("%q, %q:\n%s\nwant\n%s", c.sign, c.label, got, want)
		}
	}
	if s := iconSign("due", `"<b>`); !strings.Contains(s, `role="img" aria-label="&#34;&lt;b&gt;"`) || strings.Contains(s, "aria-hidden") {
		t.Errorf("a named sign: %s", s)
	}
	if s := iconSign("due", ""); !strings.Contains(s, `aria-hidden="true"`) || strings.Contains(s, "aria-label") {
		t.Errorf("a hidden sign: %s", s)
	}
}

// A crumb has the sign it is given, a place's its own: a page, a folder or
// a space whose title begins with a lock keeps it as its text.
func TestACrumbsSignIsItsPlaces(t *testing.T) {
	t.Parallel()
	got := signsDrawn(t, "breadcrumb", breadcrumbView{HasKey: true, Crumbs: []access.Crumb{
		{Label: "🔒 <b>Dev</b>", Sign: "people", Href: "/folder/dev"}, {Label: "🔒 Trips", Href: "/folder/dev/trips", Folder: true}, {Label: "🔒 <i>Keys</i>"}}})
	for _, want := range []string{`<a href="/folder/dev">` + iconSign("people", "Shared") + ` 🔒 &lt;b&gt;Dev&lt;/b&gt;</a>`,
		`class="crumb-folder">🔒 Trips</a>`, `<span>🔒 &lt;i&gt;Keys&lt;/i&gt;</span>`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, "data-sign") {
		t.Errorf("a view without a sign has one for the trail:\n%s", got)
	}
}

// The signs that stand with a number alone say what they count.
func TestACountsSignSaysWhatItCounts(t *testing.T) {
	t.Parallel()
	links := M{"copy": false, "id": "x", "heading": "Linked tasks", "links": []M{{"Href": "/t", "Title": "T", "Task": "", "Section": "", "Anchor": "", "Comments": 2}}}
	for _, got := range []string{commentsNote(2), signsDrawn(t, "link_section", links)} {
		if want := iconSign("comments", "Comments") + " 2"; !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
}

// The globe of a wiki open to other machines says so to a screen reader on
// every page (the login page's: tests/test_routes.py).
func TestTheRemoteBadgeIsNamed(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wikitest.Set(t, &wk.Store.Cfg.AllowRemote, true)
	want := `<div class="remote-badge" title="Remote access enabled">` + iconSign("everyone", "Remote access enabled") + `</div>`
	if body := do("bob", "GET", "/page/main/p", nil).Body.String(); !strings.Contains(body, want) {
		t.Errorf("no %s", want)
	}
}
