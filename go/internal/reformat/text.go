// The format's rewrite of a page's or a task's text for the new layout
// (design-6c section 3): the stage's hook. Page links here (6c2a);
// uploads, tasks and embeds are 6c2b's.

package reformat

import (
	"path"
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
// links rewritten by the plan pl: each wikilink and each markdown link
// to a page ("/page/x", "x.md", "x"; pages.PageHref), outside code and
// not escaped by a backslash (pages.WalkUnescapedLinks), is resolved as
// the old layout reads it from oldRel (a wikilink's name first as
// written where the old head has that file: OldFile), its rel laid out
// by pl.Moved and written from where the page goes (place.Convert): a
// link to a page of the same space inside it, one to another space's,
// or above its space's top, from the top ([[/main/x]], "/page/main/x").
// A link that already names that page from there stays as written. One
// that resolves to nothing, to an orphan, or that the new layout can't
// write is left as written and reported in Left (a wikilink whole, a
// markdown link by its href), never changed. Task embeds, anchors alone,
// external links, files and Zonewiki's own "_" pages are no page links:
// as written, not reported. Uploads' links are 6c2b's.
func Text(pl *Plan, oldRel, text string) (string, TextReport) {
	newRel, ok := pl.Moved(oldRel)
	if !ok {
		return text, TextReport{} // an orphan's: kept in the archive alone, never laid out
	}
	from, _ := place.FromPage(place.OneStore, oldRel)
	to, _ := place.FromPage(place.SpaceStores, newRel) // the zero From where it can't be: every link left
	r := linkRewrite{pl: pl, from: from, to: to, convert: place.Convert(from, to, pl.Moved)}
	out := pages.WalkUnescapedLinks(text, r.wikilink, r.href)
	return out, r.report
}

// linkRewrite: Text's rewrite of one text's links, from (the old layout,
// at the page's old rel) to (the new, at its new one), and what it did.
type linkRewrite struct {
	pl       *Plan
	from, to place.From
	convert  place.Converter
	report   TextReport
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
	if rel, ok := place.ResolveLink(r.from, page, oldIsPage); ok {
		if newRel, ok := r.pl.Moved(rel); ok {
			if same, ok := place.ResolveLink(r.to, page, newIsPage); ok && same == newRel {
				return m
			}
		}
	}
	written, ok := r.convert.Link(page, oldIsPage)
	if !ok {
		r.report.Left = append(r.report.Left, m)
		return m
	}
	l.Page = written + escapes
	r.report.Rewritten++
	return l.String()
}

// href: Text's answer for one markdown link's href, as written: the href
// to write and true, or false where it stays as written.
func (r *linkRewrite) href(href string) (string, bool) {
	if !pages.PageHref(href) {
		return "", false
	}
	if strings.HasSuffix(href, "/") {
		return r.folderHref(href)
	}
	rel, _, ok := place.ResolveHref(r.from, href)
	if ok && strings.HasPrefix(rel, "_") {
		return "", false // Zonewiki's own folders and views (MdLinkMisses)
	}
	if ok {
		if newRel, laid := r.pl.Moved(rel); laid {
			if same, _, ok := place.ResolveHref(r.to, href); ok && same == newRel {
				return "", false
			}
		}
	}
	out, ok := r.convert.Href(href)
	if !ok {
		r.report.Left = append(r.report.Left, href)
		return "", false
	}
	r.report.Rewritten++
	return out, true
}

// folderHref: href's answer for "/page/<folder>/", a link to a folder:
// the folder laid out as a folder, not as a page (a private space's bare
// folder is that space's top, not a page in its user's home), written
// "/page/<new folder>/". Left and reported where the folder is no one
// folder of the new layout (an orphan's; one holding another space's
// folder, as a user's holds their private spaces) or the new layout
// refuses it from the page (another space's folder: place.RefusesHref).
func (r *linkRewrite) folderHref(href string) (string, bool) {
	folder := path.Clean(strings.TrimPrefix(href, "/page/"))
	if strings.HasPrefix(folder, "_") {
		return "", false // Zonewiki's own folders and views (MdLinkMisses)
	}
	newFolder, ok := r.pl.Moved(folder)
	if key, old, _, own := r.pl.moved(folder + "/page"); own && old == folder {
		newFolder, ok = key, true // a space's own folder: its store's whole
	}
	out := "/page/" + newFolder + "/"
	switch {
	case ok && out == href:
		return "", false
	case !ok || r.pl.holdsSpace(folder) || place.RefusesHref(r.to, out):
		r.report.Left = append(r.report.Left, href)
		return "", false
	}
	r.report.Rewritten++
	return out, true
}
