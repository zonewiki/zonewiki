package web

import (
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// Dates as <time> elements the browser shows in the wiki's locale (js/util.js
// localizeDates); another year's with its year, date-format = iso as ISO.
func TestShortDate(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	for _, c := range [][3]string{
		{"2026-10-05", "2026-10-18", `<time class="local-date" datetime="2026-10-05">Oct 5</time>`},
		{"2025-10-05T09:30", "2026-10-18", `<time class="local-date" datetime="2025-10-05">Oct 5, 2025</time>`},
		{"<b>", "2026-10-18", "&lt;b&gt;"},
	} {
		if got := web(wk).shortDate(c[0], c[1]); got != c[2] {
			t.Errorf("shortDate(%q) = %q, want %q", c[0], got, c[2])
		}
	}
	wk.Store.Settings().DateFormat = "iso"
	if got := web(wk).shortDate("2026-10-05T09:30", "2026-10-18"); got != `<time class="local-date" datetime="2026-10-05">2026-10-05</time>` {
		t.Errorf("iso: %q", got)
	}
}
