// The links of a text in the old layout, resolved as the old wiki resolved
// them and written for the new one (place.From): a wikilink from the wiki's
// top, a markdown link from its page's folder, ".." stopping at the top.

package reformat

import (
	"slices"
	"strings"

	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
)

// oldFrom: where an old text's links are resolved from: the folders its
// page is in, below the wiki's top. Made by oldFromPage or oldFromTop: the
// zero oldFrom resolves no link.
type oldFrom struct {
	set bool
	dir string // as the page's rel spells them, "" the top
}

// oldFromPage: the oldFrom of the text of the page at rel.
func oldFromPage(rel string) oldFrom {
	return oldFrom{set: true, dir: rel[:max(strings.LastIndex(rel, "/"), 0)]}
}

// oldFromTop: the oldFrom of a text with no page (a task's, whoever's it
// is; a setting's link): the wiki's top.
func oldFromTop() oldFrom { return oldFrom{set: true} }

// resolveLink: the page a wikilink's page part (trimmed) names, from the
// top wherever it stands: the name as written where isPage has it, else
// its slug; false where nothing is left.
func (f oldFrom) resolveLink(page string, isPage func(rel string) bool) (rel string, ok bool) {
	if !f.set {
		return "", false
	}
	if page != "" && isPage(page) {
		return page, true
	}
	slug := mdtext.ToSlug(page)
	return slug, slug != ""
}

// resolveHref: the page a markdown link's href leads to, and how it is
// written: the rel after "/page/" as it stands, else a path from the
// page's folder. False for an external href (a scheme, "//", "/" but
// "/page/", an anchor) and where nothing is left.
func (f oldFrom) resolveHref(href string) (rel string, form place.HrefForm, ok bool) {
	if !f.set {
		return "", place.RelBare, false
	}
	if rest, abs := strings.CutPrefix(href, "/page/"); abs {
		return rest, place.Abs, rest != ""
	}
	form = place.RelBare
	p, md := strings.CutSuffix(href, ".md")
	if md {
		form = place.RelMd
	}
	external := func(prefix string) bool { return strings.HasPrefix(href, prefix) }
	if slices.ContainsFunc([]string{"http://", "https://", "/"}, external) ||
		!md && (strings.HasPrefix(href, "#") || strings.Contains(href, ":")) {
		return "", form, false
	}
	rel = f.path(p)
	return rel, form, rel != ""
}

// path: the rel the path p names from f's folder, "." and ".." normalized,
// ".." stopping at the top; "" where nothing is left.
func (f oldFrom) path(p string) string {
	var names []string
	for _, name := range strings.Split(f.dir+"/"+p, "/") {
		switch {
		case name == ".." && len(names) > 0:
			names = names[:len(names)-1]
		case name != ".." && name != "" && name != ".":
			names = append(names, name)
		}
	}
	return strings.Join(names, "/")
}

// linkConverter: an old text's links rewritten for the new layout: each
// resolved under from, its rel moved (any rel, a page's or not; false: it
// has no place in the new layout) and written under to.
type linkConverter struct {
	from  oldFrom
	to    place.From
	moved func(oldRel string) (string, bool)
}

// link: a wikilink's page part rewritten (isPage: the old head's pages); as
// written and false where it doesn't resolve, moved has no place for it or
// to can't write it.
func (c linkConverter) link(page string, isPage func(rel string) bool) (string, bool) {
	rel, ok := c.from.resolveLink(page, isPage)
	if ok {
		rel, ok = c.moved(rel)
	}
	if !ok {
		return page, false
	}
	if out := place.LinkFor(c.to, page, rel); out != "" {
		return out, true
	}
	return page, false
}

// href: a markdown link's href rewritten in its form where to can write
// that (place.HrefFor); as written and false as link.
func (c linkConverter) href(href string) (string, bool) {
	rel, form, ok := c.from.resolveHref(href)
	if ok {
		rel, ok = c.moved(rel)
	}
	if !ok {
		return href, false
	}
	if out := place.HrefFor(c.to, rel, form); out != "" {
		return out, true
	}
	return href, false
}
