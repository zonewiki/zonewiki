package web

import (
	"bytes"
	"strings"
	"testing"

	"zonewiki/internal/access"
)

// signsDrawn renders the partial name with data.
func signsDrawn(t *testing.T, name string, data any) string {
	t.Helper()
	var b bytes.Buffer
	if err := partials.ExecuteTemplate(&b, name, data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A place's label has its leading sign drawn, named for a screen reader but
// before "Private", and the rest escaped (the browser's twin, marked in
// js/icons.js: tests/test_js_icons.py).
func TestMarkedDrawsALabelsSign(t *testing.T) {
	for _, c := range []struct{ label, sign, name, rest string }{
		{"🔒 <b>My</b> & co", "private", "Private", "&lt;b&gt;My&lt;/b&gt; &amp; co"},
		{"👥 <img src=x>", "people", "Shared", "&lt;img src=x&gt;"},
		{"🔒 Private", "private", "", "Private"},
		{"🔒 Private/<i>", "private", "", "Private/&lt;i&gt;"},
		{"🔒 Private · edited today", "private", "", "Private · edited today"},
		{"🔒 Privateers", "private", "Private", "Privateers"},
		{"<b>x</b> 🔒 y", "", "", "&lt;b&gt;x&lt;/b&gt; 🔒 y"},
		{"", "", "", ""},
	} {
		got := signsDrawn(t, "marked", c.label)
		sign := ""
		if c.sign != "" {
			sign = iconSign(c.sign, c.name) + " "
		}
		if want := sign + c.rest; got != want {
			t.Errorf("%q:\n%s\nwant\n%s", c.label, got, want)
		}
	}
	if s := iconSign("due", `"<b>`); !strings.Contains(s, `role="img" aria-label="&#34;&lt;b&gt;"`) || strings.Contains(s, "aria-hidden") {
		t.Errorf("a named sign: %s", s)
	}
	if s := iconSign("due", ""); !strings.Contains(s, `aria-hidden="true"`) || strings.Contains(s, "aria-label") {
		t.Errorf("a hidden sign: %s", s)
	}
}

// Only the first crumb is a place's: a page or folder whose own title
// begins with a lock keeps it as its text.
func TestOnlyThePlacesCrumbIsMarked(t *testing.T) {
	got := signsDrawn(t, "breadcrumb", breadcrumbView{Crumbs: []access.Crumb{
		{Label: "👥 <b>Dev</b>", Href: "/folder/dev"}, {Label: "🔒 Trips", Href: "/folder/dev/trips", Folder: true}, {Label: "🔒 <i>Keys</i>"}}})
	for _, want := range []string{`<a href="/folder/dev">` + iconSign("people", "Shared") + ` &lt;b&gt;Dev&lt;/b&gt;</a>`,
		`class="crumb-folder">🔒 Trips</a>`, `<span>🔒 &lt;i&gt;Keys&lt;/i&gt;</span>`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
}
