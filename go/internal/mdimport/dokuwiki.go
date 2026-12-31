// The DokuWiki source of an import (A DokuWiki in docs/spec/editor.md):
// its pages/ and media/ read as pages and files, a page's id as its slug,
// and what its links and media references mean. The text itself is
// dokusyntax.go's.

package mdimport

import (
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"zonewiki/internal/mdtext"
)

// dokuwiki: the source of a DokuWiki's data/ folder, or of a whole
// install holding one.
type dokuwiki struct {
	*planner
	fsys  fs.FS
	base  string // the folder holding pages/ and media/: "." or "data"
	notes []*note
	start *note             // pages/start.txt, the head of the folder's index page
	byID  map[string]*note  // a page by its id ("wiki:syntax"), the root's start too
	files map[string]string // a media file's id → its path
	// anchors: a page's headings by their anchors (sectionID), the first
	// of each, read once a page: a page may link to its sections many
	// times.
	anchors map[*note]map[string]string
}

// installCode: the folders of a whole DokuWiki install that hold its own
// code (a plugin's README.md is no note).
var installCode = map[string]bool{"lib": true, "inc": true, "vendor": true, "bin": true, "conf": true}

// dokuData: the folders of a DokuWiki's data/ beside pages/ whose .md
// files are no notes: media uploaded, and old versions of pages and media.
var dokuData = map[string]bool{"media": true, "media_attic": true, "attic": true}

// Look: what an import reads of a folder, told by its files' paths alone,
// so that an unpacking can leave the rest of a zip where it is.
type Look struct {
	// DokuWiki: the folder is a DokuWiki, of which only pages/ and media/
	// are read (Reads).
	DokuWiki bool
	// Attic: it holds the pages' older versions, which aren't read but
	// reported (Options.Attic).
	Attic bool
	base  string // a DokuWiki's folder holding pages/: "." or "data"
}

// LookAt: the Look of the folder holding files (slash-separated paths). It
// is a DokuWiki when it holds one's pages/ ("." its data/ folder zipped,
// "data" a whole install) with a .txt page, and no markdown note (.md)
// anywhere but in an install's own code or the DokuWiki's media and old
// versions: with one it is notes, its .txt files files.
func LookAt(files iter.Seq[string]) Look {
	data, install := dokuSeen{base: "."}, dokuSeen{base: "data"}
	for p := range files {
		data.see(p)
		install.see(p)
	}
	for _, s := range []dokuSeen{data, install} {
		if s.pages {
			return Look{DokuWiki: !s.notes, Attic: !s.notes && s.attic, base: s.base}
		}
	}
	return Look{}
}

// dokuSeen: what a folder's files say of a DokuWiki whose pages/ is in base.
type dokuSeen struct {
	base  string
	pages bool // a .txt page in pages/
	notes bool // a markdown note that is none of the DokuWiki's files
	attic bool // old versions in attic/
}

func (s *dokuSeen) see(p string) {
	top := topFolder(p)
	own := false // of an install's own code
	if s.base == "data" {
		own = installCode[top]
		in, ok := strings.CutPrefix(p, "data/")
		if top = ""; ok {
			top = topFolder(in)
		}
	}
	lower := strings.ToLower(p)
	s.pages = s.pages || top == "pages" && strings.HasSuffix(lower, ".txt")
	s.attic = s.attic || top == "attic"
	s.notes = s.notes || strings.HasSuffix(lower, ".md") && !own && !dokuData[top]
}

// topFolder: the first folder of a file's path, "" for one in none.
func topFolder(p string) string {
	top, _, in := strings.Cut(p, "/")
	if !in {
		return ""
	}
	return top
}

// Reads: whether an import reads what is at the path p of the folder: all
// of notes, a DokuWiki's pages/ and media/.
func (l Look) Reads(p string) bool {
	return !l.DokuWiki || within(p, path.Join(l.base, "pages")) || within(p, path.Join(l.base, "media"))
}

func within(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }

// dokuRoot: where fsys holds a DokuWiki's pages/, false when it is none
// (LookAt). The error is fsys's, never taken for "no DokuWiki".
func dokuRoot(fsys fs.FS) (string, bool, error) {
	var files []string
	err := fs.WalkDir(fsys, ".", func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return "", false, err
	}
	l := LookAt(slices.Values(files))
	return l.base, l.DokuWiki, nil
}

func newDokuWiki(fsys fs.FS, base string, p *planner) *dokuwiki {
	return &dokuwiki{planner: p, fsys: fsys, base: base, byID: map[string]*note{}, files: map[string]string{}, anchors: map[*note]map[string]string{}}
}

func (d *dokuwiki) kind() Source { return DokuWiki }

func (d *dokuwiki) top() *note { return d.start }

// read: the pages in pages/, the files in media/; attic/ (the pages'
// history) is said to be left out, the rest of the folder isn't looked at.
func (d *dokuwiki) read() ([]*note, []string, error) {
	if err := d.readPages(); err != nil {
		return nil, nil, err
	}
	files, err := d.readMedia()
	if err != nil {
		return nil, nil, err
	}
	if _, err := fs.Stat(d.fsys, path.Join(d.base, "attic")); err == nil || d.o.Attic {
		d.add(&d.rep.LeftOut, code(path.Join(d.base, "attic")+"/")+": the pages' older versions, their history in the DokuWiki")
	}
	return d.notes, files, nil
}

// dokuName: a file's or folder's name in a DokuWiki as its id has it
// (DokuWiki writes a letter beyond ASCII percent-encoded). One that
// would decode to a control sign or a line break (no id holds one) stays
// as written: the name is a page's title and its line on the index page.
func dokuName(base string) string {
	s, err := url.PathUnescape(base)
	if err != nil || strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || mdtext.LineBreak(r) }) >= 0 {
		return base
	}
	return s
}

func joinID(ns, name string) string {
	if ns == "" {
		return name
	}
	return ns + ":" + name
}

// nsOf: the namespace of a page's id ("wiki" of "wiki:syntax").
func nsOf(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return id[:i]
	}
	return ""
}

// dokuFolder: a namespace's folder in pages/, by its path: its id and
// its slug under Options.Folder.
type dokuFolder struct{ id, slug string }

// readPages walks pages/: each namespace becomes a folder, each page a
// note, a namespace's start page its folder's index.
func (d *dokuwiki) readPages() error {
	root := path.Join(d.base, "pages")
	folders := map[string]dokuFolder{root: {}}
	taken := map[string]bool{"n\x00\x00index": true} // the folder's index page
	return fs.WalkDir(d.fsys, root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		base, in := path.Base(p), folders[path.Dir(p)]
		switch {
		case strings.HasPrefix(base, ".") && e.IsDir():
			return fs.SkipDir
		case strings.HasPrefix(base, "."):
			return nil
		case e.IsDir():
			folders[p] = d.namespace(p, in, taken)
			return nil
		case !e.Type().IsRegular() || !strings.HasSuffix(base, ".txt"):
			d.add(&d.rep.LeftOut, fmt.Sprintf("%s: not a DokuWiki page", code(p)))
			return nil
		}
		return d.readPage(p, in, taken)
	})
}

// namespace: the folder p of namespace in; its start page, if it has
// one, takes the folder's index page's name before any other page.
func (d *dokuwiki) namespace(p string, in dokuFolder, taken map[string]bool) dokuFolder {
	name := dokuName(path.Base(p))
	part, why := d.part(name, "d\x00"+in.slug+"\x00", taken)
	f := dokuFolder{id: joinID(in.id, name), slug: joinSlug(in.slug, part)}
	if why != "" {
		d.add(&d.rep.Renamed, fmt.Sprintf("%s → %s (%s)", code(p+"/"), code(d.o.Folder+"/"+f.slug+"/"), why))
	}
	if _, err := fs.Stat(d.fsys, p+"/start.txt"); err == nil {
		taken["n\x00"+f.slug+"\x00index"] = true
	}
	return f
}

// dokuSource: a page's file as its text: without a byte order mark,
// lines ended by "\n", and the private-use signs the conversion marks
// what it holds aside with (U+E000 to U+E003) replaced, so no text is
// ever read as a mark.
func dokuSource(raw []byte) string {
	s := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r >= '\uE000' && r <= '\uE003' {
			return '\uFFFD'
		}
		return r
	}, s)
}

// readPage reads the page p in namespace in.
func (d *dokuwiki) readPage(p string, in dokuFolder, taken map[string]bool) error {
	raw, err := fs.ReadFile(d.fsys, p)
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(dokuName(path.Base(p)), ".txt")
	id := joinID(in.id, name)
	n := &note{src: p, listed: id, raw: dokuSource(raw), title: name}
	if h := firstDokuHeading(n.raw); h != "" {
		n.title = h
	}
	d.byID[id] = n
	// The start page is the file start.txt, as namespace looks for it: a
	// name decoded to "start" is another page.
	switch start := path.Base(p) == "start.txt"; {
	case start && in.id == "":
		n.slug, d.start = d.o.Folder+"/index", n
		if n.title == name {
			n.title = d.indexName()
		}
		return nil
	case start:
		n.slug = d.o.Folder + "/" + in.slug + "/index"
	default:
		part, why := d.part(name, "n\x00"+in.slug+"\x00", taken)
		n.slug = d.o.Folder + "/" + joinSlug(in.slug, part)
		if why != "" {
			d.add(&d.rep.Renamed, fmt.Sprintf("%s → %s (%s)", code(p), code(n.slug), why))
		}
	}
	d.notes = append(d.notes, n)
	return nil
}

// readMedia: the files in media/, each found by its media id.
func (d *dokuwiki) readMedia() ([]string, error) {
	root := path.Join(d.base, "media")
	var files []string
	err := fs.WalkDir(d.fsys, root, func(p string, e fs.DirEntry, err error) error {
		switch {
		case err != nil && p == root && errors.Is(err, fs.ErrNotExist):
			return fs.SkipAll // no media/; one that can't be read fails
		case err != nil:
			return err
		case strings.HasPrefix(path.Base(p), ".") && e.IsDir():
			return fs.SkipDir
		case e.IsDir() || strings.HasPrefix(path.Base(p), ".") || !e.Type().IsRegular():
			return nil
		}
		var parts []string
		for _, part := range strings.Split(strings.TrimPrefix(p, root+"/"), "/") {
			parts = append(parts, strings.ToLower(dokuName(part)))
		}
		d.files[strings.Join(parts, ":")] = p
		files = append(files, p)
		return nil
	})
	return files, err
}

// ---- what a link or a media reference means ----

var (
	dokuPartRE  = regexp.MustCompile(`[^\p{L}\p{N}_.-]+`)
	nonDigitsRE = regexp.MustCompile(`[^0-9]+`)
)

// deaccents: the Latin letters DokuWiki's deaccent (on by default)
// spells otherwise than without their marks.
var deaccents = map[rune]string{
	'ä': "ae", 'ö': "oe", 'ü': "ue", 'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th", 'ð': "dh",
	'ø': "o", 'ł': "l", 'đ': "d", 'ħ': "h", 'ŧ': "t", 'ƒ': "f", 'µ': "u",
}

// deaccent: s (lowercase) as DokuWiki's deaccent writes it: ä "ae", ß
// "ss", é "e"; a Latin letter loses its marks, other scripts stay.
func deaccent(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch d, ok := deaccents[r]; {
		case ok:
			b.WriteString(d)
		case r >= 0xC0 && r < 0x250:
			for _, c := range norm.NFD.String(string(r)) {
				if !unicode.Is(unicode.Mn, c) {
					b.WriteRune(c)
				}
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cleanPart: a part of an id as DokuWiki's cleanID makes it with its
// defaults: lowercase, deaccented, a space or another sign an id doesn't
// keep "_", "_", "." and "-" off its ends.
func cleanPart(part string) string {
	s := dokuPartRE.ReplaceAllString(deaccent(strings.ToLower(strings.TrimSpace(part))), "_")
	for strings.Contains(s, "__") {
		s = strings.ReplaceAll(s, "__", "_")
	}
	return strings.Trim(s, "_.-")
}

// dokuID: the id a link or a media reference written in the page id
// means, as DokuWiki resolves it with its defaults, and whether it means a
// namespace's start page (it ends with ":"). ";" parts an id as ":" does
// ("/" is no separator but a "_", useslash being off); one with "~" first
// is below the page itself, one with a ":" first from the root, one with
// "." first or with no ":" from the page's namespace, any other from the
// root; "." is that namespace, ".." its parent.
func dokuID(id, written string) (string, bool) {
	t := strings.ReplaceAll(strings.TrimSpace(written), ";", ":")
	if rest, ok := strings.CutPrefix(t, "~"); ok {
		t = id + ":" + rest
	}
	var parts []string
	if strings.HasPrefix(t, ".") || !strings.Contains(t, ":") {
		parts = strings.Split(nsOf(id), ":")
	}
	for _, part := range strings.Split(t, ":") {
		switch strings.TrimSpace(part) {
		case ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, cleanPart(part))
		}
	}
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, ":"), strings.HasSuffix(t, ":")
}

// page: the page id means, nil for none; a namespace's start (start) is
// its start page, else the page named as the namespace in it, else the
// page of the namespace's name beside it, as DokuWiki looks.
func (d *dokuwiki) page(id string, start bool) *note {
	if !start {
		return d.byID[id]
	}
	last := id[strings.LastIndex(id, ":")+1:]
	for _, try := range []string{joinID(id, "start"), joinID(id, last), id} {
		if n := d.byID[try]; n != nil && try != "" {
			return n
		}
	}
	return nil
}

// wouldBe: the slug a page of that id would have, for a link to none.
func (d *dokuwiki) wouldBe(id string, start bool) string {
	slug := d.o.Folder
	for _, part := range strings.Split(id, ":") {
		if s := mdtext.ToSlug(part); s != "" {
			slug += "/" + s
		}
	}
	if start {
		slug += "/index"
	}
	return slug
}

// sectionID: a heading as DokuWiki's anchor of it, as its sectionID
// makes it: the heading as an id (cleanPart's, ";" and ":" parting it)
// without its ":" and ".", digits, "_" and "-" off its start, or
// "section" and its digits when nothing is left ("1. Install v2.0"
// "install_v20", "42" "section42").
func sectionID(heading string) string {
	var kept []string
	for _, p := range strings.Split(strings.ReplaceAll(heading, ";", ":"), ":") {
		if c := cleanPart(p); c != "" {
			kept = append(kept, c)
		}
	}
	id := strings.ReplaceAll(strings.Join(kept, ""), ".", "")
	if s := strings.TrimLeft(id, "0123456789_-"); s != "" {
		return s
	}
	return "section" + nonDigitsRE.ReplaceAllString(id, "")
}

// heading: the heading of n that the anchor section names, as written
// (a Zonewiki wikilink finds a section by its heading); one n hasn't
// is the anchor with its "_" as spaces.
func (d *dokuwiki) heading(n *note, section string) string {
	anchors := d.anchors[n]
	if anchors == nil {
		anchors = map[string]string{}
		masked, held := mask(n.raw)
		for _, line := range mdtext.SplitLines(masked) {
			if g := dokuHeadingRE.FindStringSubmatch(mdtext.LineBody(line)); g != nil {
				h := headingText(g[2], held)
				if _, seen := anchors[sectionID(h)]; !seen {
					anchors[sectionID(h)] = h
				}
			}
		}
		d.anchors[n] = anchors
	}
	if h, ok := anchors[sectionID(section)]; ok {
		return h
	}
	return strings.ReplaceAll(strings.TrimSpace(section), "_", " ")
}

// ---- what links and media references become ----

var (
	externalRE  = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*://|www\.)`)
	emailRE     = regexp.MustCompile(`^(?:mailto:)?([\w.+-]+@[\w-]+(?:\.[\w-]+)+)$`)
	interwikiRE = regexp.MustCompile(`^([A-Za-z0-9.]+)>(.*)$`)
	widthRE     = regexp.MustCompile(`^(\d+)(?:x\d+)?$`)
)

// escapeURL: u with what would end a markdown link's or autolink's URL
// (a space or another control character, a parenthesis, an angle bracket,
// a "\" that would escape the sign after it) percent-encoded, and "`", which
// would open a code span where no link comes of it.
func escapeURL(u string) string {
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		if c := u[i]; c <= ' ' || c == 0x7f || strings.IndexByte("()<>\\`", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// interwikis: DokuWiki's stock shortcuts (its conf/interwiki.conf), the
// name put at {NAME} as it is, at {URL} encoded, else at the end encoded.
var interwikis = map[string]string{
	"wp": "https://en.wikipedia.org/wiki/{NAME}", "wpfr": "https://fr.wikipedia.org/wiki/{NAME}",
	"wpde": "https://de.wikipedia.org/wiki/{NAME}", "wpes": "https://es.wikipedia.org/wiki/{NAME}",
	"wppl": "https://pl.wikipedia.org/wiki/{NAME}", "wpjp": "https://ja.wikipedia.org/wiki/{NAME}",
	"wpru": "https://ru.wikipedia.org/wiki/{NAME}", "wpmeta": "https://meta.wikipedia.org/wiki/{NAME}",
	"doku": "https://www.dokuwiki.org/", "rfc": "https://tools.ietf.org/html/rfc", "man": "http://man.cx/",
	"amazon": "https://www.amazon.com/dp/{URL}", "amazon.de": "https://www.amazon.de/dp/{URL}",
	"amazon.uk": "https://www.amazon.co.uk/dp/{URL}", "paypal": "https://www.paypal.com/cgi-bin/webscr?cmd=_xclick&business=",
	"phpfn": "https://secure.php.net/{NAME}", "google": "https://www.google.com/search?q=",
	"google.de": "https://www.google.de/search?q=", "go": "https://www.google.com/search?q={URL}&btnI=lucky",
	"skype": "skype:{NAME}", "callto": "callto://{NAME}", "tel": "tel:{NAME}",
}

func interwikiURL(shortcut, name string) (string, bool) {
	tpl, ok := interwikis[strings.ToLower(shortcut)]
	switch {
	case !ok:
		return "", false
	case strings.Contains(tpl, "{NAME}"):
		return strings.ReplaceAll(tpl, "{NAME}", escapeURL(name)), true
	case strings.Contains(tpl, "{URL}"):
		return strings.ReplaceAll(tpl, "{URL}", url.QueryEscape(name)), true
	}
	return tpl + url.QueryEscape(name), true
}

// autolinkRE: the scheme of a URL markdown takes as an autolink ("<…>").
var autolinkRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]{1,31}:`)

// mdLinkTo: a markdown link to u; without a label an autolink, or, when its
// scheme makes none, one that shows u.
func mdLinkTo(u, label string) string {
	to := escapeURL(u)
	if label == "" {
		if autolinkRE.MatchString(u) {
			return "<" + to + ">"
		}
		label = escapeLabel(u)
	}
	return "[" + label + "](" + to + ")"
}

// linksToPage: whether a link's target is a page of the DokuWiki, not one
// elsewhere, a mail address, a shortcut or a Windows share.
func linksToPage(target string) bool {
	return !externalRE.MatchString(target) && !emailRE.MatchString(target) && !interwikiRE.MatchString(target) && !strings.HasPrefix(target, `\\`)
}

// link: what the link l in n becomes, its text read as linksToPage says: a
// link, or its text alone.
func (d *dokuwiki) link(n *note, l dokuRef) []dokuUnit {
	target, text := strings.TrimSpace(l.target), trimUnits(l.text)
	link := func(md string) []dokuUnit { return []dokuUnit{{otherUnit, md}} }
	if linksToPage(target) {
		return link(d.pageLink(n, l.as, target, joinUnits(text, labelText)))
	}
	label := joinUnits(text, linkText)
	if externalRE.MatchString(target) {
		if strings.HasPrefix(target, "www.") {
			target = "http://" + target
		}
		return link(mdLinkTo(target, label))
	}
	if g := emailRE.FindStringSubmatch(target); g != nil {
		return link(mdLinkTo("mailto:"+g[1], label))
	}
	if g := interwikiRE.FindStringSubmatch(target); g != nil {
		if u, ok := interwikiURL(g[1], g[2]); ok {
			return link(mdLinkTo(u, orElse(label, escapeLabel(g[2]))))
		}
		d.add(&d.rep.Lost, fmt.Sprintf("%s: %s, a link by a shortcut Zonewiki doesn't know, is its text", code(n.src), code(l.as)))
		return orText(text, g[1]+">"+g[2])
	}
	d.add(&d.rep.Lost, fmt.Sprintf("%s: %s, a link to a Windows share, is its text", code(n.src), code(l.as)))
	return orText(text, target)
}

// orText: units, else the text alt when there are none.
func orText(units []dokuUnit, alt string) []dokuUnit {
	if len(units) == 0 {
		return []dokuUnit{{textUnit, alt}}
	}
	return units
}

// orElse: s, else alt when s is "".
func orElse(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

// pageLink: a link to a page of the DokuWiki, [[ns:page#section|label]]
// (as).
func (d *dokuwiki) pageLink(n *note, as, target, label string) string {
	id, section, _ := strings.Cut(target, "#")
	section = strings.TrimSpace(section)
	to, own := n, strings.TrimSpace(id) == ""
	full, start := dokuID(n.listed, id)
	if !own {
		to = d.page(full, start)
	}
	if to == nil {
		d.add(&d.rep.Missing, fmt.Sprintf("%s: %s finds no page", code(n.src), code(as)))
		return d.linkTo(d.wouldBe(full, start), anchor(strings.ReplaceAll(section, "_", " ")), orElse(label, wikiLabel(strings.TrimSpace(id))))
	}
	title, at := to.title, ""
	if section != "" {
		h := mdtext.WikilinkBreakers.ReplaceAllString(d.heading(to, section), "")
		title, at = title+" › "+h, "#"+h
		if own {
			title = h
		}
	}
	return d.linkTo(to.slug, at, orElse(label, wikiLabel(title)))
}

// media: what the reference m in n to a file becomes: an image, or a link
// to the file; in the text of a link elsewhere (inLink) an image too, but
// another file its caption or its name, for a link holds no link. Spaces
// around the reference (its alignment) go; of its parameters after "?", a
// width stays, linkonly makes a link, the rest go. A file the DokuWiki
// hasn't is its caption and the path it was looked for at; a reference with
// no such path stays as written.
func (d *dokuwiki) media(n *note, m dokuRef, inLink bool) []dokuUnit {
	text := trimUnits(m.text)
	ref, params, _ := strings.Cut(strings.TrimSpace(m.target), "?")
	width, linkOnly := "", false
	for _, p := range strings.Split(params, "&") {
		if g := widthRE.FindStringSubmatch(p); g != nil && g[1] != "0" {
			width = g[1]
		}
		linkOnly = linkOnly || p == "linkonly"
	}
	name, src, ok := d.mediaFile(n, m.as, ref)
	image := isImage(name) && !linkOnly
	switch {
	case !ok && name == "":
		return m.fileText()
	case !ok:
		return missingFile(text, name)
	case inLink && !image:
		d.add(&d.rep.Lost, fmt.Sprintf("%s: %s, a file as a link's text, is its text", code(n.src), code(m.as)))
		return orText(text, name)
	}
	u := escapeURL(ref)
	if src != "" {
		if u, ok = d.fileURL(src); !ok {
			return m.fileText()
		}
	}
	caption := joinUnits(text, captionText)
	if !image {
		return []dokuUnit{{otherUnit, "[" + orElse(caption, escapeLabel(name)) + "](" + u + ")"}}
	}
	if width != "" {
		caption += "|" + width
	}
	return []dokuUnit{{otherUnit, "![" + caption + "](" + u + ")"}}
}

// missingFile: what stands for a file the DokuWiki hasn't: its caption and
// the path it was looked for at.
func missingFile(caption []dokuUnit, at string) []dokuUnit {
	if len(caption) > 0 {
		caption = append(caption, dokuUnit{textUnit, " "})
	}
	return append(caption, dokuUnit{textUnit, "(missing file: "}, dokuUnit{codeUnit, at}, dokuUnit{textUnit, ")"})
}

// mediaFile: the name of the file the media reference ref in n (as in the
// report) means, and its path, "" for one elsewhere. False for a file the
// DokuWiki hasn't (reported), with its path for the name (missingPath).
func (d *dokuwiki) mediaFile(n *note, as, ref string) (name, src string, ok bool) {
	if externalRE.MatchString(ref) {
		return path.Base(ref), "", true
	}
	id, _ := dokuID(n.listed, ref)
	src, ok = d.files[id]
	if !ok {
		d.add(&d.rep.Missing, fmt.Sprintf("%s: %s finds no file", code(n.src), code(as)))
		return missingPath(id, ref), "", false
	}
	return path.Base(src), src, true
}

// missingPath: the path in media/ of the file ref names by its id, "" when
// ref names none (its last part is empty: it would be the namespace). On one
// line: the namespace's part is its folder's name, as the zip has it.
func missingPath(id, ref string) string {
	last := ref[strings.LastIndexAny(ref, ":;")+1:]
	if cleanPart(last) == "" {
		return ""
	}
	return oneLine(strings.ReplaceAll(id, ":", "/"))
}
