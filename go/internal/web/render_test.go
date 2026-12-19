package web

import (
	"strings"
	"testing"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// The renderer as the wiki hands it what it needs (Server.markdown, renderMd
// in render.go): the external-content setting's image policy, a page's
// boxes. The renderer's own tests are go/internal/render's.

func expectNot(t *testing.T, html string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(html, u) {
			t.Errorf("unexpected %q in\n%s", u, html)
		}
	}
}

// An image on another site isn't loaded (the page policy): it is a link to
// it, unless the external-content setting names its host.
func TestExternalImages(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "external-content = img.example.org, *.wikimedia.org\n")
	html := web(wk).markdown(nil, "![cat|100](https://elsewhere.example/cat.png) ![](HTTP://user@Elsewhere.example:8080/x.png)\n\n"+
		"![ok](https://img.example.org/a.png) ![ok](//upload.wikimedia.org/b.png) ![own](https://wiki.test/c.png) ![rel](d.png)\n",
		&render.Env{Host: "wiki.test"}, false)
	wikitest.ExpectIn(t, html, `<a href="https://elsewhere.example/cat.png" title="An image on another site: not loaded (the external-content setting)" class="external-image" target="_blank" rel="noopener noreferrer">cat</a>`,
		`>HTTP://user@Elsewhere.example:8080/x.png</a>`, `<img src="https://img.example.org/a.png"`,
		`<img src="//upload.wikimedia.org/b.png"`, `<img src="https://wiki.test/c.png"`, `<img src="d.png"`)
	expectNot(t, html, `<img src="https://elsewhere`, "img-block")
	for host, want := range map[string]bool{"img.example.org": true, "IMG.example.org:443": true, "example.org": false,
		"a.b.wikimedia.org": true, "wikimedia.org": false, "evilwikimedia.org": false, "elsewhere.example": false} {
		if got := wk.Store.Settings().LoadsFrom(host); got != want {
			t.Errorf("%s: %v", host, got)
		}
	}
	for _, bad := range []string{"https://x.org", "x.org/path", "'unsafe-inline'", "data:", "x.org; script-src *", "*.*"} {
		if _, err := people.LoadSettings(wikitest.MustParse(t, "external-content = "+bad+"\n")); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// The image policy is the settings' as they are at each render: a reload
// between two renders is seen by the second (Server.markdown asks the wiki,
// not the settings it had).
func TestExternalImagesFollowAReload(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "external-content = img.example.org\n")
	src := "![a](https://img.example.org/a.png) ![b](https://other.example/b.png)\n"
	wikitest.ExpectIn(t, web(wk).markdown(nil, src, &render.Env{}, false), `<img src="https://img.example.org/a.png"`, `<a href="https://other.example/b.png" title=`)
	wikitest.Rewrite(t, path, "external-content = other.example\n")
	wk.Spaces.ReloadSettings()
	wikitest.ExpectIn(t, web(wk).markdown(nil, src, &render.Env{}, false), `<img src="https://other.example/b.png"`, `<a href="https://img.example.org/a.png" title=`)
}

// The boxes the server ticks are the boxes the page shows: the Nth tick
// changes the line of the Nth box rendered, whatever "- [ ]" lines the
// render shows no box for (each case's "hidden" one). A count by lines
// took those for boxes, so a tick went to the line before the one ticked.
func TestCheckboxesAreThoseRendered(t *testing.T) {
	wk := wikitest.New(t, nil)
	hidden := map[string]string{
		"comment":        "<!--\n- [ ] hidden\n-->\n",
		"raw html":       "<div>\n- [ ] hidden\n</div>\n",
		"indented code":  "Text.\n\n    - [ ] hidden\n",
		"fence in quote": "> ```\n> - [ ] hidden\n> ```\n",
		"code in a list": "- a\n\n      - [ ] hidden\n",
		"math":           "$$\n- [ ] hidden\n$$\n",
		"fenced code":    "```\n- [ ] hidden\n```\n",
		"frontmatter":    "",
	}
	for name, h := range hidden {
		content := "# CB\n\n- [ ] first\n\n" + h + "\n> - [x] second\n\n1. [ ] third [x] trailing\n   - [ ] fourth\n"
		if name == "frontmatter" {
			content = "---\ntags: [a]\ntldr: - [ ] hidden\n---\n" + content
		}
		html := web(wk).renderMd(&shared.Req{}, content, RenderOpts{})
		keys := render.TaskLineKeys(content, oplog.Logf)
		if n := strings.Count(html, `class="task-list-item-checkbox"`); n != 4 || len(keys) != 4 {
			t.Fatalf("%s: %d boxes rendered, %d found, want 4", name, n, len(keys))
		}
		before := strings.Split(content, "\n")
		for i, label := range []string{"first", "second", "third", "fourth"} {
			after := strings.Split(render.ToggleNthCheckbox(content, i, true, wk.Store.Now(), "", oplog.Logf), "\n")
			var changed []string
			for j := range before {
				if before[j] != after[j] {
					changed = append(changed, before[j])
				}
			}
			if len(changed) != 1 || !strings.Contains(changed[0], label) {
				t.Errorf("%s: box %d changed %q", name, i, changed)
			}
		}
		if render.ToggleNthCheckbox(content, 4, true, wk.Store.Now(), "", oplog.Logf) != content {
			t.Errorf("%s: a box past the last changed the text", name)
		}
	}
}
