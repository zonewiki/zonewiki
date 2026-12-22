// Links resolved and written under the layout of the time: a wikilink's
// page, a markdown link's href, from the text they are written in
// (design-6b). Under OneStore every answer is the one the wiki gave
// before (mdtext.LinkSlug, pagefiles.LinkTarget and RelHref); under
// SpaceStores a link is its space's: a bare one in the text's own space,
// a "/"-led one in the space it names first.

package place

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskmodel"
)

// From: where a text's links are resolved from, under its layout: the
// space it is in (its store's key) and the folders below that space's
// top it is in. Made by FromPage, FromSpace or FromNowhere only: the
// zero From (a field never set) resolves no link and writes none, in
// either layout, so that nothing resolves from the top by default.
type From struct {
	set    bool
	layout StoreLayout
	key    string // the space's store key (StoreOf); "" under OneStore
	spaced bool   // a space is known: every From under OneStore, none of FromNowhere's under SpaceStores
	dir    string // the folders the text is in, below the space's top, as its page's rel spells them
}

// personalSpaceName: the private space under a user's folder that is
// their personal space, where their own tasks are (OwnerSpace).
const personalSpaceName = "home"

// FromPage: the From of the page rel's text under l; false where the
// rel is no one's (StoreOf) or, under SpaceStores, spelled with an empty,
// "." or ".." name inside its space.
func FromPage(l StoreLayout, rel string) (From, bool) {
	key, inner, ok := StoreOf(l, rel)
	if !ok || l == SpaceStores && !cleanRel(inner) {
		return From{}, false
	}
	dir := inner[:max(strings.LastIndex(inner, "/"), 0)] // "" at the top
	return From{set: true, layout: l, key: key, spaced: true, dir: dir}, true
}

// FromSpace: the From of a text with no page that is kept in the space
// key (a task's note: OwnerSpace), at the space's top. Under OneStore the
// key is not asked: every text is the one store's, and such a text's
// links resolve from the wiki's top, as before. The zero From where key
// is no space's under SpaceStores, or l is no layout.
func FromSpace(l StoreLayout, key string) From {
	switch {
	case l == OneStore:
		return From{set: true, layout: l, spaced: true}
	case l == SpaceStores && IsStoreKey(key):
		return From{set: true, layout: l, key: key, spaced: true}
	}
	return From{}
}

// FromNowhere: the From of a text no space is known for (a link copied to
// be pasted anywhere). Under SpaceStores it resolves only links that name
// their space ("/dev/x", "/page/dev/x") and writes every link so; under
// OneStore it is the wiki's top.
func FromNowhere(l StoreLayout) From {
	switch l {
	case OneStore:
		return From{set: true, layout: l, spaced: true}
	case SpaceStores:
		return From{set: true, layout: l}
	}
	return From{}
}

// Layout: the layout f resolves under (OneStore for the zero From, which
// resolves nothing in either): a caller of f asks it here, so it never
// pairs f with a layout read elsewhere.
func (f From) Layout() StoreLayout { return f.layout }

// OwnerSpace: the space an owner's tasks are kept in under SpaceStores,
// the From of their texts: the shared owner's main, a user's their
// personal space (~/<user>/home), a private space's its own, a group's
// the space of its name; false for the zero Owner and an owner no space
// is (a name StoreOf refuses, a group called main).
func OwnerSpace(o taskmodel.Owner) (key string, ok bool) {
	g, group := o.Group()
	u, user := o.User()
	space, private := o.Space()
	switch {
	case o.Check() != nil:
		return "", false
	case o.Shared():
		return MainSpaceName, true
	case group && g != MainSpaceName:
		key = g
	case user && private && space != personalSpaceName:
		key = UserMark + "/" + u + "/" + space
	case user && !private:
		key = UserMark + "/" + u + "/" + personalSpaceName
	}
	if !IsStoreKey(key) {
		return "", false
	}
	return key, true
}

// FromOwner: the From of a task's text (its title, notes, comments) of
// the owner o: its space's top (OwnerSpace, FromSpace); under OneStore
// the wiki's top, as before; the zero From, which resolves nothing, where
// o has no space under SpaceStores.
func FromOwner(l StoreLayout, o taskmodel.Owner) From {
	key, _ := OwnerSpace(o)
	return FromSpace(l, key)
}

// LinkCandidates: the rels a wikilink's page part (trimmed, as LinkSlug
// takes it) may name from f, in order: the name as written (a file synced
// in, "Meeting Notes"), then its slug; once where they are one, none
// where the link resolves to nothing (ResolveLink).
func LinkCandidates(f From, page string) []string {
	written, slug, ok := linkRels(f, page)
	if !ok {
		return nil
	}
	var out []string
	for _, rel := range []string{written, slug} {
		if rel != "" && (len(out) == 0 || out[0] != rel) {
			out = append(out, rel)
		}
	}
	return out
}

// TargetRels: the rels a wikilink's page part (trimmed) is listed under
// as a page's target (its backlinks, pagefiles.PageLinkTargets), asking
// no page whether it is there, so a page's targets keep with its own text
// (cached by its stamp; design-6b M2). Under SpaceStores every candidate
// (LinkCandidates): where both pages are there, both list the link; under
// OneStore its slug alone, as before (none where nothing is left).
func TargetRels(f From, page string) []string {
	if f.set && f.layout == OneStore {
		if slug := mdtext.ToSlug(page); slug != "" {
			return []string{slug}
		}
		return nil
	}
	return LinkCandidates(f, page)
}

// InnerRel: the part of rel inside its space under f's layout (StoreOf),
// a suffix of rel: under OneStore all of it, under SpaceStores what
// follows the space's key. False from the zero From and where rel is no
// one's.
func InnerRel(f From, rel string) (string, bool) {
	if !f.set {
		return "", false
	}
	_, inner, ok := StoreOf(f.layout, rel)
	return inner, ok
}

// ResolveLink: the page a wikilink's page part (trimmed) names from f:
// the name as written where isPage has it, else its slug. Under OneStore
// LinkSlug's answer, from the top; under SpaceStores a bare link is in
// f's space (from its top, not the page's folder), a "/"-led one in the
// space its first names say (lowercased; the rest is slugged, never the
// space's key); false where it names no space, f knows none for a bare
// link, or nothing is left.
func ResolveLink(f From, page string, isPage func(rel string) bool) (rel string, ok bool) {
	written, slug, ok := linkRels(f, page)
	if !ok {
		return "", false
	}
	if written != "" && isPage(written) {
		return written, true
	}
	return slug, slug != ""
}

// linkRels: the written-name rel ("" where it can't be one) and the slug
// rel ("" where nothing is left) a wikilink's page names from f; false
// where it names none (ResolveLink).
func linkRels(f From, page string) (written, slug string, ok bool) {
	switch {
	case !f.set:
		return "", "", false
	case f.layout == OneStore:
		return page, mdtext.ToSlug(page), true
	case mdtext.TopLink(page):
		key, inner, ok := topLinkSpace(page)
		if !ok {
			return "", "", false
		}
		return spaceRels(key, inner)
	case f.spaced:
		return spaceRels(f.key, page)
	}
	return "", "", false
}

// spaceRels: linkRels' rels for the page part inner of the space key. A
// wikilink is a name, never a path that climbs: its written name is a
// candidate only where it is clean, and its slug drops any "..", so it
// stays in the space key ([[../x]] from dev is dev/x; decided in 6b1's
// review, round 1).
func spaceRels(key, inner string) (written, slug string, ok bool) {
	if cleanRel(inner) {
		written = key + "/" + inner
	}
	if s := mdtext.ToSlug(inner); s != "" {
		slug = key + "/" + s
	}
	return written, slug, written != "" || slug != ""
}

// topLinkSpace: the space a "/"-led wikilink's first names say (one name,
// or three after "~": "/~/alice/home/x"), each trimmed and lowercased,
// and the rest of the link as written; false where they are no space's or
// nothing follows.
func topLinkSpace(page string) (key, inner string, ok bool) {
	names := strings.Split(strings.TrimPrefix(strings.TrimSpace(page), "/"), "/")
	n := 1
	if strings.TrimSpace(names[0]) == UserMark {
		n = 3
	}
	if len(names) <= n {
		return "", "", false
	}
	for i := range n {
		names[i] = strings.ToLower(strings.TrimSpace(names[i]))
	}
	key = strings.Join(names[:n], "/")
	return key, strings.Join(names[n:], "/"), IsStoreKey(key)
}

// HrefForm: how a markdown link's href is written: relative to its
// text's folder, to the page's file (RelMd, "x.md") or bare (RelBare,
// "x"), or from the top (Abs, "/page/x").
type HrefForm int

const (
	// RelMd: relative to the text's folder, to the page's file ("../x.md").
	RelMd HrefForm = iota
	// RelBare: relative to the text's folder, without an extension ("../x").
	RelBare
	// Abs: from the top, the page's address ("/page/x").
	Abs
)

// ResolveHref: the page a markdown link's href leads to from f, and how
// it is written. It only resolves: which hrefs a caller leaves alone (a
// folder, a file of another extension, Zonewiki's own _folders) stays the
// caller's. False for an external href (a scheme, "//", "/" but
// "/page/", an anchor) and where nothing is left. Under OneStore
// pagefiles.LinkTarget's answer ("..": clamped at the top) or the rel
// after "/page/" as written; under SpaceStores a relative href is in f's
// space, ".." above its top refused, and "/page/" must name a space.
func ResolveHref(f From, href string) (rel string, form HrefForm, ok bool) {
	if !f.set {
		return "", RelBare, false
	}
	if rest, abs := strings.CutPrefix(href, "/page/"); abs {
		if f.layout == SpaceStores {
			if _, inner, ok := StoreOf(SpaceStores, rest); !ok || !cleanRel(inner) {
				return "", Abs, false
			}
		}
		return rest, Abs, rest != ""
	}
	if p, md := strings.CutSuffix(href, ".md"); md {
		if hasAnyPrefix(href, "http://", "https://", "//", "/") {
			return "", RelMd, false
		}
		rel, ok = resolvePath(f, p)
		return rel, RelMd, ok
	}
	if hasAnyPrefix(href, "http://", "https://", "//", "/", "#") || strings.Contains(href, ":") {
		return "", RelBare, false
	}
	rel, ok = resolvePath(f, href)
	return rel, RelBare, ok
}

// resolvePath: the rel a path relative to f's folder names, "." and ".."
// normalized (ResolveHref's step, after its rules): under OneStore ".."
// stops at the top, as before; under SpaceStores ".." above the space's
// top is refused, so is a name a browser may read as a climb
// (climbsInBrowser), and so is a path of FromNowhere. False where nothing
// is left.
func resolvePath(f From, p string) (string, bool) {
	rel, refused := walkPath(f, p)
	return rel, !refused && rel != ""
}

// walkPath: resolvePath's rel ("" where nothing is left: the space's top)
// and whether it is refused rather than resolved.
func walkPath(f From, p string) (rel string, refused bool) {
	if !f.set || !f.spaced {
		return "", true
	}
	var names, norm []string
	if f.dir != "" {
		names = strings.Split(f.dir, "/")
	}
	for _, name := range append(names, strings.Split(p, "/")...) {
		switch {
		case name == ".." && len(norm) > 0:
			norm = norm[:len(norm)-1]
		case f.layout == SpaceStores && (name == ".." || climbsInBrowser(name)):
			return "", true
		case name != ".." && name != "" && name != ".":
			norm = append(norm, name)
		}
	}
	rel = strings.Join(norm, "/")
	if f.layout == SpaceStores && rel != "" {
		rel = f.key + "/" + rel
	}
	return rel, false
}

// urlSchemeRE: an href that starts with a scheme, as a browser reads one.
var urlSchemeRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// RefusesHref: whether a reader's browser would take href, written in
// f's text, to a page f may not name, so that it is shown with no target
// (a markdown link as its text, a raw HTML href dropped). Never under
// OneStore, where every href goes where it always went (ResolveHref
// clamps). Else, with its query and fragment not asked and read as a
// browser reads it (tabs and line breaks dropped, the ends trimmed, a
// backslash a slash): an href with a scheme, an anchor alone or a path
// from the top that is no page's (percent-decoded and dot-normalized, as
// the server reads it: not "/page/…") is not refused; a path to a page
// from the top is refused where ResolveHref refuses it as written
// ("/page/" naming no space, a name a browser may read as a climb, a dot
// segment or an empty name, even one the browser would normalize to a
// page f may name: refused rather than guessed); a relative one where it
// climbs above f's
// space's top (walkPath), or f knows no space. A relative href to the
// space's top or a folder ("../" from dev/notes/p) is not refused, nor
// is the absolute one ending in "/" ("/page/dev/", ownFolder; another
// space's folder, or one without the "/", is), nor a name with an
// encoded slash ("..%2f..", one name to the browser; the server refuses
// its path, dotSegments). The
// zero From refuses every page's href (testdata/links.json, "refuses").
func RefusesHref(f From, href string) bool {
	if !RefusesAny(f) {
		return false
	}
	if i := strings.IndexAny(href, "?#"); i >= 0 {
		href = href[:i]
	}
	seen := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, href)
	seen = strings.ReplaceAll(strings.TrimFunc(seen, func(r rune) bool { return r <= ' ' }), `\`, "/")
	switch {
	case seen == "" || urlSchemeRE.MatchString(seen):
		return false
	case strings.HasPrefix(seen, "/"):
		decoded, err := url.PathUnescape(seen)
		if err != nil {
			decoded = seen
		}
		if clean := path.Clean(decoded); clean != "/page" && !strings.HasPrefix(clean, "/page/") {
			return false
		}
		if ownFolder(f, seen) {
			return false
		}
		_, _, ok := ResolveHref(f, seen)
		return !ok
	}
	_, refused := walkPath(f, href)
	return refused
}

// RefusesAny: whether RefusesHref may refuse an href from f: false for
// a From of OneStore, true for every other (the zero From's too), so a
// render under OneStore asks nothing (render.Env.Refuses nil) and stays
// as it was.
func RefusesAny(f From) bool { return !f.set || f.layout != OneStore }

// ownFolder: href, as RefusesHref reads it, is "/page/" and a folder of
// f's own space ending in "/" (its top "/page/dev/", or "/page/dev/a/"),
// spelled by clean names: a folder a relative href from f may name too.
func ownFolder(f From, href string) bool {
	folder, ok := strings.CutSuffix(strings.TrimPrefix(href, "/page/"), "/")
	if !ok || !strings.HasPrefix(href, "/page/") || !f.set || f.layout != SpaceStores || !f.spaced {
		return false
	}
	inner, in := strings.CutPrefix(folder, f.key+"/")
	return folder == f.key || in && cleanRel(inner)
}

// LinkFor: the page part of a wikilink to rel written in f's text, where
// written is the page part it replaces (a writer keeps its words). Under
// OneStore rel, "/"-led where written was; under SpaceStores the rel
// inside the space where rel is in f's and written wasn't "/"-led, else
// "/<key>/<inner>". "" where f or rel is no one's.
func LinkFor(f From, written, rel string) string {
	switch {
	case !f.set:
		return ""
	case f.layout == OneStore && mdtext.TopLink(written):
		return "/" + rel
	case f.layout == OneStore:
		return rel
	}
	key, inner, ok := StoreOf(f.layout, rel)
	switch {
	case !ok || !cleanRel(inner):
		return ""
	case f.spaced && key == f.key && !mdtext.TopLink(written):
		return inner
	}
	return "/" + key + "/" + inner
}

// HrefFor: a markdown link's href to rel from f in the form asked: a
// relative one from f's folder (pagefiles.RelHref's), or "/page/rel".
// Under SpaceStores a relative form only to a rel of f's own space, else
// "/page/rel". "" where f or rel is no one's.
func HrefFor(f From, rel string, form HrefForm) string {
	if !f.set {
		return ""
	}
	inner := rel
	if f.layout == SpaceStores {
		key, in, ok := StoreOf(f.layout, rel)
		if !ok || !cleanRel(in) {
			return ""
		}
		if !f.spaced || key != f.key {
			form = Abs
		}
		inner = in
	}
	switch form {
	case Abs:
		return "/page/" + rel
	case RelMd:
		return relPath(inner, f.dir) + ".md"
	}
	return relPath(inner, f.dir)
}

// Converter: links rewritten from one From to another, through a map of
// rels (6c's change of layout: Convert).
type Converter struct {
	from, to From
	moved    func(oldRel string) (string, bool)
}

// Convert: a Converter that resolves a link under from, maps its rel by
// moved (any rel, a page's or not; false: it has no place under to) and
// writes it under to.
func Convert(from, to From, moved func(oldRel string) (string, bool)) Converter {
	return Converter{from, to, moved}
}

// Link: a wikilink's page part rewritten (isPage: the pages under from);
// as written and false where it doesn't resolve, moved has no place for
// it or to can't write it.
func (c Converter) Link(page string, isPage func(rel string) bool) (string, bool) {
	rel, ok := ResolveLink(c.from, page, isPage)
	if !ok {
		return page, false
	}
	if rel, ok = c.moved(rel); !ok {
		return page, false
	}
	if out := LinkFor(c.to, page, rel); out != "" {
		return out, true
	}
	return page, false
}

// Href: a markdown link's href rewritten in its form where to can write
// that (HrefFor); as written and false as Link.
func (c Converter) Href(href string) (string, bool) {
	rel, form, ok := ResolveHref(c.from, href)
	if !ok {
		return href, false
	}
	if rel, ok = c.moved(rel); !ok {
		return href, false
	}
	if out := HrefFor(c.to, rel, form); out != "" {
		return out, true
	}
	return href, false
}

// IsStoreKey: key is a space's store key under SpaceStores, as spelled
// (main, a made space's name, ~/<user>/<space>), its folder in the wiki's
// (StoreFolder): the folders the store scans, an import places an
// archive's repositories at.
func IsStoreKey(key string) bool {
	k, _, ok := StoreOf(SpaceStores, key+"/x")
	return ok && k == key
}

// EndsInUserFolder: text ends in a user's folder and its slash, ~/<user>/,
// so that a name written after it is a private space's or a folder's of
// theirs, and no made space's.
func EndsInUserFolder(text string) bool {
	path, ok := strings.CutSuffix(text, "/")
	user := path[strings.LastIndex(path, "/")+1:]
	return ok && UserNameRE.MatchString(user) && strings.HasSuffix(path, UserMark+"/"+user)
}

// DashedKeyAnothers: whether key with dashes for its slashes, as an adopt
// names a folder it replaced, is another store's key so written as well:
// ~/a-b/c and ~/a/b-c are both ~-a-b-c. Never a made space's, whose key has
// no slash and begins as no private space's does.
func DashedKeyAnothers(key string) bool {
	names, private := strings.CutPrefix(key, UserMark+"/")
	if !private {
		return false
	}
	parts := strings.Split(strings.ReplaceAll(names, "/", "-"), "-")
	for i := 1; i < len(parts); i++ {
		other := UserMark + "/" + strings.Join(parts[:i], "-") + "/" + strings.Join(parts[i:], "-")
		if other != key && IsStoreKey(other) {
			return true
		}
	}
	return false
}

// cleanRel: rel names a file by names alone: none empty, "." or "..",
// nor one a browser may read as a climb (climbsInBrowser).
func cleanRel(rel string) bool {
	for name := range strings.SplitSeq(rel, "/") {
		if name == "" || name == "." || name == ".." || climbsInBrowser(name) {
			return false
		}
	}
	return true
}

// climbsInBrowser: a name of an href a browser may read as more names or
// as a dot segment, though it isn't "." or "..": one holding a backslash
// (a separator in an http URL), a percent-encoded dot (%2e, in any case),
// a tab or line break (dropped from a URL anywhere) or a space or control
// character at either end (trimmed from a URL's ends). Refused under
// SpaceStores, where a climb may leave the space.
func climbsInBrowser(name string) bool {
	if name != "" && (name[0] <= ' ' || name[len(name)-1] <= ' ') {
		return true
	}
	return strings.ContainsAny(name, "\\\t\n\r") || strings.Contains(strings.ToLower(name), "%2e")
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// relPath: target relative to the folder start, as filepath.Rel spells it
// on a system of "/" (pagefiles.RelPath, whose answers RelHref gave), or
// target where it can't be.
func relPath(target, start string) string {
	if start == "" {
		start = "."
	}
	base, targ := path.Clean(start), path.Clean(target)
	if targ == base {
		return "."
	}
	if base == "." {
		base = ""
	}
	if (base != "" && base[0] == '/') != (targ != "" && targ[0] == '/') {
		return target
	}
	b0, bi, t0 := firstDiffering(base, targ)
	switch {
	case base[b0:bi] == "..":
		return target
	case b0 == len(base):
		return targ[t0:]
	}
	up := ".." + strings.Repeat("/..", strings.Count(base[b0:], "/"))
	if t0 != len(targ) {
		up += "/" + targ[t0:]
	}
	return path.Clean(up)
}

// firstDiffering: where the first name base and targ differ in starts
// (base[b0:bi], targ[t0:]), as filepath.Rel walks them.
func firstDiffering(base, targ string) (b0, bi, t0 int) {
	ti := 0
	for {
		for bi < len(base) && base[bi] != '/' {
			bi++
		}
		for ti < len(targ) && targ[ti] != '/' {
			ti++
		}
		if targ[t0:ti] != base[b0:bi] {
			return b0, bi, t0
		}
		bi, ti = min(bi+1, len(base)), min(ti+1, len(targ))
		b0, t0 = bi, ti
	}
}
