// Zonewiki's manual (docs/manual/) in the browser: /help, a page of it at
// /help/<name>, the spec beside it at /help/spec/<name> (the manual links
// there for the full rules), and the screenshots both show. The same
// rendering writes them out as static HTML for a website (zonewiki manual
// DIR). The files are the ones zone_help serves (manual.go); a missing
// docs folder makes /help a page that says so.

package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

func (sv *Server) helpRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /help", sv.helpPage)
	mux.HandleFunc("GET /help/{name...}", sv.helpPage)
	mux.HandleFunc("GET /help/screenshots/{file}", helpScreenshot) // on a route of its own, which partRoutes lets an <img> reach
}

// specDocs: the spec's files, by name.
func specDocs() []shared.HelpDoc {
	root := shared.DocsRoot()
	if root == nil {
		return nil
	}
	paths, _ := fs.Glob(root, "docs/spec/*.md")
	sort.Strings(paths)
	var out []shared.HelpDoc
	for _, p := range paths {
		if name := strings.TrimSuffix(filepath.Base(p), ".md"); shared.HelpNameRE.MatchString(name) {
			out = append(out, shared.HelpDoc{Name: "spec/" + name, Path: p})
		}
	}
	return out
}

// findHelpDoc: the document a /help path names.
func findHelpDoc(name string) (shared.HelpDoc, bool) {
	if name == "spec" {
		return shared.HelpDoc{Name: "spec"}, len(specDocs()) > 0
	}
	docs := shared.ManualPages()
	if strings.HasPrefix(name, "spec/") {
		docs = specDocs()
	}
	for _, d := range docs {
		if d.Name == name {
			return d, true
		}
	}
	return shared.HelpDoc{}, false
}

// helpText: a document's markdown; the spec's list is made from the spec's
// titles.
func (sv *Server) helpText(d shared.HelpDoc) (string, error) {
	if d.Path != "" {
		return shared.ReadDoc(d.Path)
	}
	var b strings.Builder
	b.WriteString("# Zonewiki's spec\n\nHow each feature of Zonewiki behaves, in detail, written for whoever builds Zonewiki.\n" +
		"The [manual](../manual/README.md) says how to use it.\n\n")
	for _, s := range specDocs() {
		text, err := shared.ReadDoc(s.Path)
		if err != nil {
			continue
		}
		name := strings.TrimPrefix(s.Name, "spec/")
		fmt.Fprintf(&b, "- [%s](%s.md)\n", sv.wk.Shared.ManualTitle(name, text), name)
	}
	return b.String(), nil
}

// helpFolder: the docs folder a document's relative links start from.
func helpFolder(d shared.HelpDoc) string {
	if d.Name == "spec" || strings.HasPrefix(d.Name, "spec/") {
		return "spec"
	}
	return "manual"
}

var docLinkRE = regexp.MustCompile(`(href|src)="([^"]*)"`)

// docLinks rewrites a rendered document's relative links, written for the
// files in docs/ (tasks.md#views, ../spec/tasks.md, ../screenshots/page.png),
// to where the help has them: to(target), with target a help path ("",
// "tasks", "spec", "spec/tasks", "screenshots/page.png") and its #fragment.
// Other links stay as they are.
//
//zone:complex 16
func docLinks(html, folder string, to func(target, fragment string) string) string {
	return docLinkRE.ReplaceAllStringFunc(html, func(attr string) string {
		m := docLinkRE.FindStringSubmatch(attr)
		link := m[2]
		if link == "" || strings.HasPrefix(link, "#") || strings.HasPrefix(link, "/") || strings.Contains(strings.SplitN(link, "#", 2)[0], ":") {
			return attr
		}
		target, fragment, _ := strings.Cut(link, "#")
		p := path.Join(folder, target) // manual/tasks.md, spec, screenshots/page.png
		var name string
		switch {
		case p == "manual" || p == "manual/README.md":
			name = ""
		case p == "spec" || p == "spec/README.md":
			name = "spec"
		case strings.HasPrefix(p, "manual/") && strings.HasSuffix(p, ".md"):
			name = strings.TrimSuffix(strings.TrimPrefix(p, "manual/"), ".md")
		case strings.HasPrefix(p, "spec/") && strings.HasSuffix(p, ".md"):
			name = strings.TrimSuffix(p, ".md")
		case strings.HasPrefix(p, "screenshots/") && strings.HasSuffix(p, ".png"):
			name = p
		default:
			return attr
		}
		if strings.Contains(strings.TrimPrefix(strings.TrimPrefix(name, "spec/"), "screenshots/"), "/") {
			return attr
		}
		return m[1] + `="` + template.HTMLEscapeString(to(name, fragment)) + `"`
	})
}

// renderHelp: a document's HTML, its links pointed by to (docLinks), its
// ## and ### headings in toc (nil: not wanted).
func (sv *Server) renderHelp(d shared.HelpDoc, text, host string, to func(target, fragment string) string, toc *[]render.TOCEntry) string {
	html := sv.markdown(nil, text, &render.Env{Host: host, HeadingIDs: render.HeadingAsID, TOC: toc}, false)
	return docLinks(html, helpFolder(d), to)
}

// helpHref: where a help path is in the browser.
func helpHref(target, fragment string) string {
	href := "/help"
	if target != "" {
		href += "/" + target
	}
	if fragment != "" {
		href += "#" + fragment
	}
	return href
}

// helpView: a help page (help.html).
type helpView struct {
	view
	BreadcrumbHTML template.HTML
	RailTocHTML    template.HTML
	ArticleHTML    template.HTML
	Missing        bool          // Zonewiki's docs aren't installed with this server
	Prev, Next     *access.Crumb // the manual's pages before and after, in reading order
}

// helpScreenshot: GET /help/screenshots/<file>.png, which the manual shows.
func helpScreenshot(w http.ResponseWriter, r *http.Request) {
	shot, root := r.PathValue("file"), shared.DocsRoot()
	if root == nil || !strings.HasSuffix(shot, ".png") || strings.Contains(shot, "/") {
		http.NotFound(w, r)
		return
	}
	serveFS(w, r, root, "docs/screenshots/"+shot, "")
}

// helpPage: GET /help and /help/<name>: the manual, the spec.
func (sv *Server) helpPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	name := strings.Trim(r.PathValue("name"), "/")
	if len(shared.ManualPages()) == 0 && name == "" {
		v := &helpView{Missing: true}
		v.BreadcrumbHTML = sv.breadcrumb(rq, []access.Crumb{{Label: "Help", Href: ""}}, "", false, "", "")
		sv.page(w, rq, http.StatusOK, "help.html", "Help", shell{}, v)
		return
	}
	d, ok := findHelpDoc(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	text, err := sv.helpText(d)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	title := sv.wk.Shared.ManualTitle(name, text)
	var toc []render.TOCEntry
	article := sv.renderHelp(d, text, r.Host, helpHref, &toc)
	crumbs := []access.Crumb{{Label: "Help", Href: "/help"}}
	if strings.HasPrefix(d.Name, "spec/") {
		crumbs = append(crumbs, access.Crumb{Label: "Spec", Href: "/help/spec"})
	}
	if d.Name == "" {
		crumbs = []access.Crumb{{Label: "Help", Href: ""}}
	} else {
		crumbs = append(crumbs, access.Crumb{Label: title, Href: ""})
	}
	v := &helpView{BreadcrumbHTML: sv.breadcrumb(rq, crumbs, "", false, "", ""),
		RailTocHTML: railToc(toc), ArticleHTML: template.HTML(article)}
	v.Prev, v.Next = sv.manualNeighbours(d.Name, func(n string) string { return helpHref(n, "") })
	sv.page(w, rq, http.StatusOK, "help.html", title, shell{wide: true}, v)
}

// manualNeighbours: the manual's pages before and after name in reading
// order, as links made by href (nil at either end, and for what isn't a
// page of the manual).
func (sv *Server) manualNeighbours(name string, href func(string) string) (prev, next *access.Crumb) {
	pages := shared.ManualPages()
	for i, p := range pages {
		if p.Name != name {
			continue
		}
		link := func(d shared.HelpDoc) *access.Crumb {
			text, _ := shared.ReadDoc(d.Path)
			label := sv.wk.Shared.ManualTitle(d.Name, text)
			if d.Name == "" {
				label = "Contents"
			}
			return &access.Crumb{Label: label, Href: href(d.Name)}
		}
		if i > 0 {
			prev = link(pages[i-1])
		}
		if i+1 < len(pages) {
			next = link(pages[i+1])
		}
	}
	return prev, next
}

// The static help (zonewiki manual DIR): each document as an HTML fragment,
// for a website to put in its own page around it.
const manualUsage = `Usage: zonewiki manual [--docs FOLDER] DIR

Writes Zonewiki's manual and spec to DIR as HTML fragments, for a website:
DIR/index.html (the manual's contents), DIR/<page>.html, DIR/spec/index.html,
DIR/spec/<name>.html, the screenshots in DIR/screenshots/, and DIR/pages.json,
which lists every fragment with its title, the manual's pages in reading
order first. Links between them are relative. A fragment is the document's
body only: no <html>, no styles.

  --docs FOLDER  the folder of README.md and docs/ (default: found from the binary)`

// manualFile: a help path's file in the static help.
func manualFile(target string) string {
	switch {
	case target == "":
		return "index.html"
	case target == "spec":
		return "spec/index.html"
	case strings.HasPrefix(target, "screenshots/"):
		return target
	}
	return target + ".html"
}

// ManualMain: zonewiki manual DIR.
//
//zone:complex 19
func (sv *Server) ManualMain(args []string, stdout, stderr io.Writer) int {
	var out string
	for i := 0; i < len(args); i++ {
		switch a := strings.TrimPrefix(args[i], "-"); {
		case store.IsHelp(args[i]):
			fmt.Fprintln(stdout, manualUsage)
			return 0
		case a == "-docs" || a == "docs":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, manualUsage)
				return 2
			}
			i++
			shared.DocsDir = args[i]
		case strings.HasPrefix(args[i], "-") || out != "":
			fmt.Fprintln(stderr, manualUsage)
			return 2
		default:
			out = args[i]
		}
	}
	if out == "" {
		fmt.Fprintln(stderr, manualUsage)
		return 2
	}
	if shared.DocsDir == "" {
		shared.PublicDir = shared.FindPublic()
	}
	pages := shared.ManualPages()
	if len(pages) == 0 {
		fmt.Fprintln(stderr, "zonewiki manual: no docs/manual/README.md found; name the folder with --docs")
		return 1
	}
	type entry struct {
		Name   string `json:"name"`  // the help path: "", "tasks", "spec", "spec/tasks"
		File   string `json:"file"`  // the fragment, relative to DIR
		Title  string `json:"title"` // the document's first heading
		Manual bool   `json:"manual"`
	}
	var list []entry
	docs := append(append(pages, shared.HelpDoc{Name: "spec"}), specDocs()...)
	for _, d := range docs {
		text, err := sv.helpText(d)
		if err != nil {
			fmt.Fprintln(stderr, "zonewiki manual:", err)
			return 1
		}
		file := manualFile(d.Name)
		from := path.Dir(file)
		html := sv.renderHelp(d, text, "", func(target, fragment string) string {
			rel, _ := filepath.Rel(from, manualFile(target))
			if fragment != "" {
				rel += "#" + fragment
			}
			return filepath.ToSlash(rel)
		}, nil)
		if err := writeOut(filepath.Join(out, file), []byte(html)); err != nil {
			fmt.Fprintln(stderr, "zonewiki manual:", err)
			return 1
		}
		list = append(list, entry{d.Name, file, sv.wk.Shared.ManualTitle(d.Name, text), helpFolder(d) == "manual"})
	}
	shots, _ := fs.Glob(shared.DocsRoot(), "docs/screenshots/*.png")
	for _, s := range shots {
		data, err := fs.ReadFile(shared.DocsRoot(), s)
		if err == nil {
			err = writeOut(filepath.Join(out, "screenshots", filepath.Base(s)), data)
		}
		if err != nil {
			fmt.Fprintln(stderr, "zonewiki manual:", err)
			return 1
		}
	}
	data, _ := json.MarshalIndent(list, "", "  ")
	if err := writeOut(filepath.Join(out, "pages.json"), append(data, '\n')); err != nil {
		fmt.Fprintln(stderr, "zonewiki manual:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Wrote %d documents to %s\n", len(list), out)
	return 0
}

func writeOut(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}
