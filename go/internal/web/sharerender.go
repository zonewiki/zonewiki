// A page for a stranger with a share link: its text to HTML with a render
// of its own, not renderMd, which wires what only users get (mentions, task
// chips, /page/ addresses, images from other hosts). The text comes from
// pages' shareText, already without the names it may not say; here that is
// asked again of what the render makes of it (render.Strangers), as the two
// don't tell code from words in the same way.
//
// Every address in it is one given out here: a page or a file the link
// reaches, by the share's own address, or one on another site. Any other
// target is dropped, whatever is or isn't behind it, so that a page that is
// missing and one that is hidden give the same bytes.

package web

import (
	"cmp"
	"html"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
)

// shareSite: what the links of a shared page may open, all of it settled
// before: it asks no store and no access question.
type shareSite struct {
	Rel   string      // the page, as its links resolve from it
	Place place.Place // where it is: whose uploads its relative links name
	// Reaches: whether the link reaches the page rel; PageAddr: that page's
	// address below the share.
	Reaches  func(rel string) bool
	PageAddr func(rel string) string
	// Files: the files the page shows and may (OpenedShare's), by name, each
	// with its place; FileAddr: such a file's address below the share.
	Files    map[string]place.Place
	FileAddr func(name string) string
	// Own: the wiki's own addresses: the request's host, base-url's and
	// each of the hosts setting.
	Own *mdtext.WikiAddresses
}

// shareRender: a page on its way through one render: its site, and what it
// gave out.
type shareRender struct {
	shareSite
	from  place.From
	paths map[string]string // a file's address in the wiki, decoded → its name
	pages map[string]bool   // the addresses given to pages, as the render writes them
	files map[string]string // … and to files → the file's name
}

// renderShared: text and sources (pages' sharedWords) as the HTML a
// stranger gets, the sources under a heading of their own at its end, the ##
// and ### headings for its contents, and by name the files it shows: those
// whose address is in that HTML.
func renderShared(text string, sources []string, site shareSite) (page string, toc []render.TOCEntry, shown map[string]bool) {
	sr := &shareRender{shareSite: site, paths: map[string]string{}, pages: map[string]bool{}, files: map[string]string{}}
	sr.from, _ = place.FromPage(site.Rel) // the zero From resolves nothing
	for name, p := range site.Files {
		for _, addr := range []string{pagefiles.UploadURL(p, name), pagefiles.UploadAddressURL(p, name)} {
			if plain, err := url.PathUnescape(addr); err == nil && plain != "" {
				sr.paths[plain] = name
			}
		}
	}
	page = sr.markdown(text, false)
	if len(sources) > 0 {
		taken := map[string]bool{}
		for _, m := range sourcesIDRE.FindAllStringSubmatch(page, -1) {
			taken[m[1]] = true
		}
		id := "sources"
		for n := 1; taken[id]; n++ {
			id = "sources-" + strconv.Itoa(n)
		}
		var items strings.Builder
		for _, s := range sources {
			items.WriteString("<li>" + sr.markdown(s, true) + "</li>")
		}
		page += `<section class="page-sources"><h2 id="` + id + `">Sources</h2><ul>` + items.String() + `</ul></section>`
	}
	// In one: a source may link to a section of the text.
	page, toc = render.Strangers{Link: sr.link, Load: sr.load, Words: sr.Own.Neutral, Drawn: sr.Own.Hide}.Clean(page)
	return page, toc, sr.shown(page)
}

// shareTagRE, shareAttrRE: a start tag of a cleaned render with its
// attributes, and one of these, read from the first on, so that no value's
// words pass for the next. render.Strangers writes every value in quotes and
// every quote and "<" of the page's words escaped, and no "<" in a style.
var (
	shareTagRE  = regexp.MustCompile(`<[a-z][a-z0-9]*((?: [^\s=/>]+="[^"]*")+)`)
	shareAttrRE = regexp.MustCompile(` ([^\s=/>]+)="([^"]*)"`)
)

// shareLoads: the attributes that load or link a file.
var shareLoads = map[string]bool{"href": true, "src": true, "srcset": true, "poster": true, "xlink:href": true}

// shown: the files that page, the finished HTML, loads or links by their
// address; one that stands in its words is none. Not all that were given one
// are: the last gate leaves out some of what the render made
// (an <embed>, a picture with a srcset alone). An address is of letters that
// HTML and CSS write as they are (mdtext.PathURL); it may begin a longer one,
// so the longest are looked for first and taken out.
func (sr *shareRender) shown(page string) map[string]bool {
	shown := map[string]bool{}
	var loads strings.Builder
	for _, tag := range shareTagRE.FindAllStringSubmatch(page, -1) {
		for _, attr := range shareAttrRE.FindAllStringSubmatch(tag[1], -1) {
			if shareLoads[attr[1]] {
				loads.WriteString(attr[2] + "\n")
			}
		}
	}
	page = loads.String()
	longest := func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) }
	for _, addr := range slices.SortedFunc(maps.Keys(sr.files), longest) {
		if strings.Contains(page, addr) {
			shown[sr.files[addr]] = true
			page = strings.ReplaceAll(page, addr, " ")
		}
	}
	return shown
}

// sourcesIDRE: the id of a heading called Sources in a render.
var sourcesIDRE = regexp.MustCompile(`id="(sources(?:-[0-9]+)?)"`)

// markdown: src rendered, not cleaned yet. A link to a file with spaces in its
// name is encoded whether the file is shown or not: left as it is, its name
// would be words.
func (sr *shareRender) markdown(src string, inline bool) string {
	masked, stash := mdtext.MaskCode(src)
	src = mdtext.UnmaskCode(render.EscapeWikilinkPipes(masked), stash)
	src = pagefiles.EncodeUploadLinks(src, func(target string) bool { _, ok := sr.file(target); return ok })
	src = pagefiles.EncodeUploadLinks(src, func(string) bool { return true })
	env := &render.Env{
		Wikilink: sr.wikilink,
		Uploads:  sr.target,
		FileView: func(href string) (string, bool) { return "", sr.files[href] != "" }, // its frame, without Open
		NoDates:  true,
		Logf:     oplog.Logf,
	}
	return render.Markdown(src, env, inline)
}

// wikilink: render.Env.Wikilink: a section of the page itself, a page the
// link reaches by the share's address, else the words for any other. A
// section of another page is left out, address and words: that page may not
// have it, and its name may be one the link doesn't reach.
func (sr *shareRender) wikilink(inner string) (open, label, close string) {
	l := mdtext.ParseWikilink("[[" + inner + "]]")
	addr := "#" + render.SectionAnchor(strings.TrimSpace(l.Section))
	if page := strings.TrimSpace(l.Page); page != "" {
		rel, ok := place.ResolveLink(sr.from, page, sr.Reaches)
		if !ok || !sr.Reaches(rel) {
			return render.AnotherPage, "", ""
		}
		if rel != sr.Rel || !l.HasSection {
			addr = sr.givePage(rel)
			l.Section, l.HasSection = "", false
		}
	}
	l = l.OwnName()
	_, _, label = mdtext.SplitWikilink(strings.TrimSuffix(strings.TrimPrefix(l.String(), "[["), "]]"))
	return `<a href="` + html.EscapeString(addr) + `" class="wikilink">`, label, `</a>`
}

// givePage, giveFile: the address of a page, or of the file name, noted as one
// the render may hold.
func (sr *shareRender) givePage(rel string) string {
	addr := sr.PageAddr(rel)
	sr.pages[addr] = true
	return addr
}

func (sr *shareRender) giveFile(name string) string {
	addr := sr.FileAddr(name)
	sr.files[addr] = name
	return addr
}

// target: render.Env.Uploads, asked of every link's and image's target: the
// address it gets, or one that opens nothing, so that the render has no
// other target to make words of (an HTML file's label).
func (sr *shareRender) target(href string) (string, bool) {
	if addr, ok := sr.link(href); ok {
		return addr, true
	}
	if addr, ok := sr.load(href); ok {
		return addr, true
	}
	return render.UnopenedTarget(href), true
}

// link: the address a link to target opens for a stranger: a part of the
// page, a page or a file the link reaches, another site; ok false: none.
func (sr *shareRender) link(target string) (string, bool) {
	if strings.HasPrefix(target, "#") {
		return target, true // the page has that part, or it is dropped (render.Strangers)
	}
	if sr.pages[target] || sr.files[target] != "" {
		return target, true
	}
	if name, ok := sr.file(target); ok {
		return sr.giveFile(name), true
	}
	if addr, ok := sr.page(target); ok {
		return addr, true
	}
	return target, sr.outside(target)
}

// shareImageRE: a picture written into the text itself, of the kinds the
// render shows.
var shareImageRE = regexp.MustCompile(`^data:image/(?:gif|png|jpeg|webp);base64,[A-Za-z0-9+/=]+$`)

// load: the address of target for what the page loads by itself: a file it
// shows, or a picture in the text itself; ok false: none.
func (sr *shareRender) load(target string) (string, bool) {
	if sr.files[target] != "" || shareImageRE.MatchString(target) {
		return target, true
	}
	if name, ok := sr.file(target); ok {
		return sr.giveFile(name), true
	}
	return "", false
}

// path: target without the wiki's own host before it, its query and
// fragment, and that fragment.
func (sr *shareRender) path(target string) (path, fragment string) {
	if own, ok := sr.Own.Path(target); ok {
		target = own
	}
	if i := strings.IndexByte(target, '#'); i >= 0 {
		target, fragment = target[:i], target[i:]
	}
	path, _, _ = strings.Cut(target, "?")
	return path, fragment
}

// file: the file of the page's that target names.
func (sr *shareRender) file(target string) (string, bool) {
	path, _ := sr.path(target)
	if strings.HasPrefix(path, "/") {
		plain, err := url.PathUnescape(path)
		name, ok := sr.paths[plain]
		return name, ok && err == nil
	}
	name, ok := pagefiles.ResolveUploadIn(sr.Place, sr.Rel, path)
	if !ok {
		return "", false
	}
	_, ok = sr.Files[name]
	return name, ok
}

// page: the share's address of the page target names, where the link
// reaches it.
func (sr *shareRender) page(target string) (string, bool) {
	path, fragment := sr.path(target)
	plain, err := url.PathUnescape(path)
	if err != nil {
		return "", false
	}
	rel, _, ok := place.ResolveHref(sr.from, plain)
	if !ok || !sr.Reaches(rel) {
		return "", false
	}
	if rel == sr.Rel && fragment != "" {
		return fragment, true
	}
	return sr.givePage(rel), true // without its section: see wikilink
}

// shareOutsideRE: an address on another site, written so that every
// browser reads the same host in it, or a mail address.
var shareOutsideRE = regexp.MustCompile(`^(?i:(?:https?|ftp)://[\p{L}\p{N}.-]+(?::[0-9]+)?(?:[/?#][^\s\\]*)?|mailto:[^\s\\]+)$`)

// outside: target is on another site, and says no address of the wiki's
// (a translator's "?u=https://…").
func (sr *shareRender) outside(target string) bool {
	plain, err := url.PathUnescape(target)
	if err != nil {
		plain = target
	}
	return shareOutsideRE.MatchString(target) && sr.Own.Neutral(target) == target && sr.Own.Neutral(plain) == plain
}
