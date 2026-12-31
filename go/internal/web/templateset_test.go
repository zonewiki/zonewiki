package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// templateFiles: files, by their names in templates/, for parseTemplates.
func templateFiles(files map[string]string) fstest.MapFS {
	set := fstest.MapFS{}
	for name, text := range files {
		set["templates/"+name] = &fstest.MapFile{Data: []byte(text)}
	}
	return set
}

// The views share a partial, not its escaping: whichever is drawn first, it
// is escaped in each for the place it is called in.
func TestAPartialIsEscapedForEachPlaceItIsCalledIn(t *testing.T) {
	t.Parallel()
	files := templateFiles(map[string]string{
		"partials/said.html": `{{define "said"}}{{.}}{{end}}`,
		"a.html":             `{{define "text"}}<p>{{template "said" .}}</p>{{end}}`,
		"b.html":             `{{define "attribute"}}<p title={{template "said" .}}></p>{{end}}`,
		"c.html":             `{{define "address"}}<a href="/x?q={{template "said" .}}"></a>{{end}}`,
		"d.html":             `{{define "script"}}<script>f({{template "said" .}})</script>{{end}}`,
	})
	want := map[string]string{
		"text":      `<p>a &lt;b&gt;&amp;</p>`,
		"attribute": `<p title=a&#32;&lt;b&gt;&amp;></p>`,
		"address":   `<a href="/x?q=a%20%3cb%3e%26"></a>`,
		"script":    `<script>f("a \u003cb\u003e\u0026")</script>`,
	}
	for first := range want {
		set := parseTemplates(files)
		for _, name := range []string{first, "text", "attribute", "address", "script"} {
			var b strings.Builder
			if err := set.ExecuteTemplate(&b, name, "a <b>&"); err != nil || b.String() != want[name] {
				t.Errorf("%s, with %s drawn first: %s, %v, want %s", name, first, b.String(), err, want[name])
			}
		}
	}
}

// An error in any template stops the start, one only its drawing would meet
// too, and doesn't wait for a user to open its view.
func TestATemplatesErrorStopsTheStart(t *testing.T) {
	t.Parallel()
	for what, text := range map[string]string{
		"unread":             `{{define "x"}}{{if}}{{end}}`,
		"no such partial":    `{{define "x"}}{{template "none"}}{{end}}`,
		"an open attribute":  `{{define "x"}}<a href="{{.}}{{end}}`,
		"an unclear context": `{{define "x"}}<a{{if .}} href="{{end}}>{{end}}`,
		"closed by another":  `{{define "x"}}<textarea>{{end}}`,
	} {
		for range 10 { // the set gives its templates in random order
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s: no error", what)
					}
				}()
				parseTemplates(templateFiles(map[string]string{"x.html": text, "partials/p.html": `{{define "p"}}</textarea>{{end}}`}))
			}()
		}
	}
}

// Every template has a name of its own, as the set keeps only the last of
// two; and every view has the parts the layout draws.
func TestEveryTemplateHasItsOwnName(t *testing.T) {
	t.Parallel()
	define := regexp.MustCompile(`\{\{-?\s*(?:define|block)\s+"([^"]*)"`)
	in, views := map[string]string{}, []string{}
	err := fs.WalkDir(templateFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		text, err := fs.ReadFile(templateFS, path)
		for _, m := range define.FindAllStringSubmatch(string(text), -1) {
			if in[m[1]] != "" {
				t.Errorf("%q is defined in %s and in %s", m[1], in[m[1]], path)
			}
			in[m[1]] = path
		}
		if name := strings.TrimPrefix(path, "templates/"); name != "layout.html" && name != "share.html" && !strings.HasPrefix(name, "partials/") {
			views = append(views, name)
		}
		return err
	})
	if err != nil || len(views) == 0 {
		t.Fatal(len(views), err)
	}
	for _, name := range views {
		for _, part := range []string{"/body", "/crumbs"} {
			if in[name+part] == "" {
				t.Errorf("%s doesn't define %q", name, name+part)
			}
		}
	}
}
