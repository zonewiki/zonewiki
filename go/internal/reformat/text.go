// The format's rewrite of a page's or a task's text for the new layout
// (design-6c section 3): the stage's hook. Page links here (6c2a);
// uploads (uploads.go), tasks' texts, registries and lists' addresses
// (tasks.go) are 6c2b's.

package reformat

import (
	"net/url"
	"path"
	"strconv"
	"strings"

	"zonewiki/internal/mdtext"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
)

// TextReport: what Text did to a text: how many links it rewrote, and
// the links it left as written (unresolved, or to an orphan).
type TextReport struct {
	Rewritten int
	Left      []string
}

// Text: the text of the page at oldRel (slash-separated, relative to the
// wiki, as the old head names it) as the new layout needs it, its page
// links rewritten by the plan pl. Every link the render may take, outside
// code (pages.WalkFormatLinks: wikilinks not escaped, markdown and
// reference destinations, raw-HTML link attributes), that names a page
// ("/page/x", "x.md", "x"; pages.PageHref) or a folder ("…/"), also by
// the site's own address (the settings' base-url, written as the path),
// is resolved as the old layout reads it from oldRel (a wikilink's name
// first as written where the old head has that file), laid out by
// pl.Moved (a folder as a folder) and written from where the page goes
// (place.Convert): inside its space bare or relative, another space's or
// above its space's top from the top ([[/main/x]], "/page/main/x"). A
// link that already opens that page from there stays as written. One
// that resolves to nothing or to a page or folder the old head hasn't,
// to an orphan, or that the new layout can't write is left as written
// and reported in Left (a wikilink whole, another link by its
// destination), never changed. Task embeds, anchors alone, other sites,
// files and Zonewiki's own "_" pages are no page links: as written, not
// reported. Then a task's file's old address and the old absolute links
// to uploads (upload, taskUpload) and the addresses of lists in a renamed
// space (listsRenamed) are rewritten.
func Text(pl *Plan, oldRel, text string) (string, TextReport) {
	newRel, ok := pl.Moved(oldRel)
	if !ok {
		return text, TextReport{} // an orphan's: kept in the archive alone, never laid out
	}
	from, _ := place.FromPage(place.OneStore, oldRel)
	to, _ := place.FromPage(place.SpaceStores, newRel) // the zero From where it can't be: every link left
	key, _, _ := strings.Cut(newRel, "/")
	if sp, ok := pl.spaceOf(oldRel); ok {
		key = sp.Key
	}
	r := linkRewrite{pl: pl, from: from, to: to, convert: place.Convert(from, to, pl.Moved), newRel: newRel, newKey: key}
	return r.all(text, pl.textHome(oldRel))
}

// linkRewrite: Text's rewrite of one text's links, from (the old layout,
// at the page's old rel or a task's owner's) to (the new, at its new
// one), and what it did. newKey: the key of the text's space in the new
// layout; newRel: its page's new rel, "" for a task's text.
type linkRewrite struct {
	pl             *Plan
	from, to       place.From
	convert        place.Converter
	newRel, newKey string
	report         TextReport
}

// all: text with every link the format rewrites rewritten: pages', a
// task's file's, uploads' (uploads) and lists' addresses (listsRenamed,
// read in the space home).
func (r *linkRewrite) all(text string, home textHome) (string, TextReport) {
	out := pages.WalkFormatLinks(text, r.wikilink, r.href, r.unwritten)
	out = r.uploads(out)
	out = r.pl.listsRenamed(out, home, func(ref string) { r.left(ref) })
	return out, r.report
}

// wikilink: Text's answer for one wikilink m, as written.
func (r *linkRewrite) wikilink(m string) string {
	l := mdtext.ParseWikilink(m)
	page := strings.TrimRight(l.Page, `\`) // a table's escaped pipe ([[x\|X]]) stays escaped
	escapes := l.Page[len(page):]
	page = strings.TrimSpace(page)
	if page == "" || mdtext.TaskEmbed(page) {
		return m
	}
	oldIsPage := func(rel string) bool { return r.pl.OldFile(rel + ".md") }
	newIsPage := func(rel string) bool { return r.pl.newFile(rel + ".md") }
	rel, ok := place.ResolveLink(r.from, page, oldIsPage)
	if !ok || !oldIsPage(rel) {
		r.left(m) // to nothing, or to a page the old head hasn't
		return m
	}
	if newRel, ok := r.pl.Moved(rel); ok {
		if same, ok := place.ResolveLink(r.to, page, newIsPage); ok && same == newRel {
			return m
		}
	}
	written, ok := r.convert.Link(page, oldIsPage)
	if !ok {
		r.left(m)
		return m
	}
	l.Page = written + escapes
	r.report.Rewritten++
	return l.String()
}

// href: Text's answer for one link's destination, as written: the
// destination to write and true, or false where it stays as written. Its
// path is read percent-decoded, as the browser opens it (pathDecoded),
// and what is written encoded alike.
func (r *linkRewrite) href(href string) (string, bool) {
	raw, site := r.sitePath(href)
	dest, encode := pathDecoded(raw)
	out, ok := r.taskUpload(raw)
	if !ok {
		out, ok = r.rewrite(href, raw, dest, site)
		out = encode(out)
	}
	if ok && site && strings.HasPrefix(out, "/") {
		out = href[:len(href)-len(raw)] + out // by the site's address as written: an autolink or a bare URL stays one
	}
	return out, ok
}

// pathDecoded: dest with its %XX escapes decoded, and what writes a path
// with each byte that was escaped in dest escaped as it was written there
// (Big%20Idea stays so); dest as it is where it has none, an escape that
// doesn't decode, or an escaped "/" (which no page's name holds).
func pathDecoded(dest string) (string, func(string) string) {
	same := func(p string) string { return p }
	dec, err := url.PathUnescape(dest)
	if err != nil || dec == dest || strings.Contains(strings.ToUpper(dest), "%2F") {
		return dest, same
	}
	written := map[byte]string{}
	for i := strings.IndexByte(dest, '%'); i >= 0; i = strings.IndexByte(dest, '%') {
		esc := dest[i : i+3]
		b, _ := strconv.ParseUint(esc[1:], 16, 8)
		written[byte(b)] = esc
		dest = dest[i+3:]
	}
	return dec, func(p string) string {
		var b strings.Builder
		for i := 0; i < len(p); i++ {
			if esc, ok := written[p[i]]; ok {
				b.WriteString(esc)
			} else {
				b.WriteByte(p[i])
			}
		}
		return b.String()
	}
}

// rewrite: href's answer for raw, href's path (by the site's address
// where site), which names a page or folder as written, read as dest,
// raw decoded.
func (r *linkRewrite) rewrite(href, raw, dest string, site bool) (string, bool) {
	switch {
	case folderDest(raw):
		return r.folderHref(href, dest, site)
	case !pages.PageHref(raw):
		return "", false
	}
	rel, _, ok := place.ResolveHref(r.from, dest)
	if ok && strings.HasPrefix(rel, "_") {
		return "", false // Zonewiki's own folders and views (MdLinkMisses)
	}
	if !ok || !r.pl.OldFile(rel+".md") {
		return r.left(href)
	}
	if newRel, laid := r.pl.Moved(rel); laid && !site {
		if same, _, ok := place.ResolveHref(r.to, dest); ok && same == newRel {
			return "", false
		}
	}
	out, ok := r.convert.Href(dest)
	if !ok {
		return r.left(href)
	}
	r.report.Rewritten++
	return out, true
}

// sitePath: href as a path where it is by the site's own address (the
// settings' base-url; its scheme and host in any case, as a browser
// reads them), and whether it was; else href as it is.
func (r *linkRewrite) sitePath(href string) (string, bool) {
	base := r.pl.settings.BaseURL
	if base == "" || len(href) <= len(base) || href[len(base)] != '/' {
		return href, false
	}
	host := len(base) // the end of scheme and host: up to the path
	if i := strings.Index(base, "://"); i >= 0 {
		if j := strings.IndexByte(base[i+3:], '/'); j >= 0 {
			host = i + 3 + j
		}
	}
	if !strings.EqualFold(href[:host], base[:host]) || href[host:len(base)] != base[host:] {
		return href, false
	}
	return href[len(base):], true
}

// folderDest: dest (a path, up to any ?query or #fragment) names a
// folder of pages: "/page/<folder>/" or a relative path ending in "/";
// not "/page/" alone, another site's, nor another path from the top.
func folderDest(dest string) bool {
	return strings.HasSuffix(dest, "/") && dest != "/page/" && !strings.Contains(dest, ":") && !strings.HasPrefix(dest, "//") &&
		(!strings.HasPrefix(dest, "/") || strings.HasPrefix(dest, "/page/"))
}

// unwritten: href, which href rewrote, left as written all the same
// (raw HTML can't take what href answered): reported, not counted.
func (r *linkRewrite) unwritten(href string) {
	r.report.Rewritten--
	r.left(href)
}

// left: href left as written and reported.
func (r *linkRewrite) left(href string) (string, bool) {
	r.report.Left = append(r.report.Left, href)
	return "", false
}

// folderHref: href's answer for dest, a link to a folder ("/page/<folder>/",
// "notes/", "../"; by the site's address where site), resolved from the
// page's old folder: the folder laid out as a folder, not as a page (a
// private space's bare folder is that space's top, not a page in its
// user's home), written "/page/<new folder>/" where it doesn't still open
// as written. Left and reported where the old head has no such folder, it
// is no one folder of the new layout (an orphan's; one holding another
// space's folder, as a user's holds their private spaces, or the top) or
// the new layout refuses it from the page (another space's:
// place.RefusesHref).
func (r *linkRewrite) folderHref(href, dest string, site bool) (string, bool) {
	probe, _, ok := place.ResolveHref(r.from, dest+"page") // a name in the folder: the folder is its dir
	folder := strings.TrimSuffix(path.Dir(probe), ".")
	switch {
	case ok && strings.HasPrefix(folder, "_"):
		return "", false // Zonewiki's own folders and views (MdLinkMisses)
	case !ok || !r.pl.oldDir(folder) || r.pl.holdsSpace(folder):
		return r.left(href)
	}
	newFolder, ok := r.pl.Moved(folder)
	if key, old, _, own := r.pl.moved(path.Join(folder, "page")); own && old == folder {
		newFolder, ok = key, true // a space's own folder: its store's whole
	}
	if same, _, sameOK := place.ResolveHref(r.to, dest+"page"); ok && !site && sameOK && path.Dir(same) == newFolder {
		return "", false
	}
	out := "/page/" + newFolder + "/"
	if !ok || place.RefusesHref(r.to, out) {
		return r.left(href)
	}
	r.report.Rewritten++
	return out, true
}
