// Package pagefiles is the pages as files, below the wiki: a page's file
// and path and the checks that keep it inside the wiki (ResolvePath,
// RelInside), page names a person may type (NameRefused, TitleRefused),
// link targets and the walk of the pages, the [[tasks: …]] embeds a page
// holds, upload names and how a folder of files moves, a folder's listing,
// and the error of a write that failed part way. Pure code on paths, text
// and files: it asks no wiki and no one's access; the wiki decides who may
// reach a path before it calls in here (package content's pages.go, uploads.go,
// pageops.go).
//
// This file: a page's file and path, page names, link targets, the walk.

package pagefiles

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// PageStat: a page's file, its mtime and its stamp when the page was
// listed (the stamp says whether it changed, the mtime is shown).
type PageStat struct {
	PageFile
	Mtime time.Time
	At    storage.Stamp
}

// RequestFacts: what the views ask of the request a Req was made from,
// without the request: what it says plainly (its host, its path), read
// when the Req is made, and what is asked when a view asks (whether a
// session holds, a cookie), by functions the web sets.
type RequestFacts struct {
	Host, Path string                           // the request's Host and URL.Path
	HTTPS      bool                             // the browser's connection is https (the web's isHTTPS)
	SignedIn   func() bool                      // it comes with a session that holds (Server.isSignedIn)
	Cookie     func(name string) (string, bool) // the value of its cookie name, if it has one
}

// PagePart: name can be a folder's or a page's in a slug: the file system
// reads it as written (SafePath), on every system a wiki's files may be
// copied or cloned to. So no ':' either, which on Windows names a stream
// inside another file (git can't check such a file out there).
func PagePart(name string) bool {
	return plainPart(name) && !strings.ContainsRune(name, ':')
}

// NameRefusedIn says why PagePart refuses a part of slug that a person may
// well have typed (a ':' or a device's name), ok false when it is none of
// those: what a page's routes and an assistant's tools answer in place of a
// bare "Bad Request". It speaks only of the name asked for: a "~" where
// the layout l's UserMarkPlaced has none (spaces/~alice/x under OneStore,
// where a user's folder was before spaces/~/) says where a personal
// space's pages are, not whether there is such a user.
func NameRefusedIn(l place.StoreLayout, slug string) (why said.Said, ok bool) {
	parts := strings.Split(slug, "/")
	for i, part := range parts {
		switch {
		case deviceName(part):
			return msgPageNameDevice.With(part), true
		case strings.ContainsRune(part, ':'):
			return msgPageNameColon.With(part), true
		case strings.Contains(part, place.UserMark) && !l.UserMarkPlaced(strings.Join(parts[:i+1], "/")):
			return msgPageNameTilde.With(slug, l.UserFolder("<name>")), true
		}
	}
	return why, false
}

// UnsafeRefusal: why SafePath refuses name (a page's slug, or a folder's
// to move or import into), as a refusal: what NameRefused says of a name
// a person may have typed, else that it is in a folder of Zonewiki's own
// or a hidden one (msgPageHiddenFolder; quoted: with the name as Go
// quotes it, msgPageHiddenFolderQuoted); a "~" judged under the layout l.
func UnsafeRefusal(l place.StoreLayout, name string, quoted bool) error {
	switch why, ok := NameRefusedIn(l, name); {
	case ok:
		return refusal.RefuseSaid(refusal.RefusedInvalid, why)
	case quoted:
		return refusal.Refuse(msgPageHiddenFolderQuoted, name)
	}
	return refusal.Refuse(msgPageHiddenFolder, name)
}

// TitleRefused: why title can't be the title of a page Zonewiki makes
// from it, its line "# title", if not: one with a line break
// (mdtext.HasLineBreak) would be a title and lines of its own.
func TitleRefused(title string) error {
	if mdtext.HasLineBreak(title) {
		return refusal.Refuse(msgPageTitleLines)
	}
	return nil
}

// plainPart: name is a file's or folder's own on every system: no '\\', no
// end in '.' or ' ' (which Windows drops), not one of Windows' devices
// (deviceName), and none a store keeps for itself in a space's folder as
// any file system reads it (storage.NameRules.CleanRel: .git, GIT~1,
// .g\u200cit), which the store would refuse at its place, a question of it
// read as nothing there. An upload's name is held to this (UploadNamed), a
// page's to PagePart.
func plainPart(name string) bool {
	return !strings.ContainsRune(name, '\\') && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") && !deviceName(name) &&
		storage.NameRules{BelowTop: true}.CleanRel(name)
}

// deviceName: Windows reads name as a device, not a file: con, prn, aux,
// nul, com0-9, lpt0-9 (and their superscript digits), conin$, conout$, in
// any case, alone or before a dot ("nul.md", "aux.tar.gz"), spaces before
// the dot dropped. A write to one is lost or waits for a port.
func deviceName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	base = strings.TrimRight(base, " ")
	if len(base) < 3 || len(base) > 7 {
		return false
	}
	switch base = strings.ToLower(base); base {
	case "con", "prn", "aux", "nul", "conin$", "conout$":
		return true
	}
	if strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt") {
		switch base[3:] {
		case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
			return true
		}
	}
	return false
}

// RelInside: p relative to root, ok false when p is outside root.
func RelInside(root, p string) (string, bool) {
	rel, err := filepath.Rel(root, p)
	// ".." and what starts with "../", with the system's separator (Rel
	// gives "..\\x" on Windows, which a test for "../" let through).
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// ResolvePath: p cleaned, its symlinks followed as far as the path exists.
func ResolvePath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir, base := filepath.Split(p)
	if dir == "" || filepath.Clean(dir) == p {
		return p
	}
	return filepath.Join(ResolvePath(filepath.Clean(dir)), base)
}

// Exists: something is at the path p, a symlink's target included; false
// also where that can't be told (no permission, a broken symlink).
func Exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// IsDir: path is a folder, or a symlink to one; false where it can't be
// told.
func IsDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// ReadText: a file's text, its line ends as "\n".
func ReadText(p string) (string, error) {
	b, err := os.ReadFile(p)
	return Newlines(string(b)), err
}

// Newlines: "\r\n" and "\r" as "\n" (in files and git's output), so a page
// saved on Windows reads the same.
func Newlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// WriteText writes a page (its folders made), atomically (atomicfile.Write):
// the search, the semantic index's worker and git never read half a page.
// synced (ZONE_SYNC: Config.Sync): its bytes on disk before its rename
// (atomicfile.WriteSynced).
func WriteText(p, text string, synced bool) error {
	if synced {
		return atomicfile.WriteSynced(p, text)
	}
	return atomicfile.Write(p, text)
}

// CurrentText is the page's text, nil when the file isn't there.
func CurrentText(path string) (*string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := Newlines(string(b))
	return &s, nil
}

// PageFile is a page's file and slug.
type PageFile struct{ Path, Slug string }

// WalkPagesFolder: whether WalkPages goes into the folder at p (rel, its
// path in the wiki; name, its own) under the layout l: filepath.SkipDir
// where it doesn't, a "~" where l keeps no users' folders marked.
func WalkPagesFolder(l place.StoreLayout, p, rel, name, under string, marked func(rel string)) error {
	switch {
	case under != "" && !strings.HasPrefix(rel+"/", under+"/") && !strings.HasPrefix(under, rel+"/"):
		return filepath.SkipDir
	case strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") || !PagePart(name):
		return filepath.SkipDir
	case !l.UserMarkPlaced(rel):
		if marked != nil && holdsPage(p) {
			marked(rel + "/")
		}
		return filepath.SkipDir
	}
	return nil
}

// WalkPagesFile: the file at p (rel, its path in the wiki; name, its own)
// handed to page or marked as WalkPages does under the layout l;
// filepath.SkipAll where page ends the walk.
func WalkPagesFile(l place.StoreLayout, p, rel, name, under string, page func(PageFile) bool, marked func(rel string)) error {
	slug, ok := strings.CutSuffix(rel, ".md")
	switch {
	case !ok || !PagePart(strings.TrimSuffix(name, ".md")) || under != "" && !strings.HasPrefix(slug, under+"/"):
	case l.UserMarkPlaced(slug):
		if !page(PageFile{p, slug}) {
			return filepath.SkipAll
		}
	case marked != nil:
		marked(rel)
	}
	return nil
}

// holdsPage: the folder dir holds a page's file, in it or deeper, as
// IterPages would walk them but for the folder's name: no symlink, nothing
// in Zonewiki's own or hidden folders.
func holdsPage(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || p == dir:
		case d.Type()&fs.ModeSymlink != 0:
		case d.IsDir() && (strings.HasPrefix(d.Name(), "_") || strings.HasPrefix(d.Name(), ".")):
			return filepath.SkipDir
		case !d.IsDir() && strings.HasSuffix(d.Name(), ".md"):
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// SortPages sorts pages by slug, in place.
func SortPages(pages []PageFile) []PageFile {
	sort.Slice(pages, func(i, j int) bool { return pages[i].Slug < pages[j].Slug })
	return pages
}

// Quicknote is a note in the list.
type Quicknote struct {
	Slug, Title, Date string
	ModTime           time.Time
}

// NoshareEntry: whether a page is hidden by a noshare tag of its
// frontmatter (Hidden), as read from its file when the store stamped it
// At (IsNoshare's cache).
type NoshareEntry struct {
	At     storage.Stamp
	Hidden bool
}

// HasAnyPrefix: s starts with one of prefixes.
func HasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// ResolveMdLink: a relative link to a page's file (an href that ends in
// .md) as a slug, ".." stopping at the top; "" when external or nothing
// is left. The wiki's one store's answer (place.ResolveHref under
// place.OneStore), as LinkTarget's.
func ResolveMdLink(href, source string) string {
	rel, _ := LinkTarget(href, source)
	return rel
}

// ResolveBareLink: a bare relative link (no extension: an href that ends
// in .md is ResolveMdLink's) as a slug, as ResolveMdLink.
func ResolveBareLink(href, source string) string {
	rel, _ := LinkTarget(href, source)
	return rel
}

// LinkTarget: the slug a relative markdown link from source leads to ("" when
// external, "/page/…" too), and whether it names the file (.md). The
// wiki's one store's answer (place.ResolveHref under place.OneStore).
func LinkTarget(href, source string) (string, bool) {
	md := strings.HasSuffix(href, ".md")
	f, _ := place.FromPage(place.OneStore, source)
	if rel, form, ok := place.ResolveHref(f, href); ok && form != place.Abs {
		return rel, md
	}
	return "", md
}

// RelHref: a relative link to target from the folder dir, as a .md link or
// bare (place.HrefFor under place.OneStore, from a page in dir).
func RelHref(target, dir string, md bool) string {
	f, _ := place.FromPage(place.OneStore, dir+"/x")
	if md {
		return place.HrefFor(f, target, place.RelMd)
	}
	return place.HrefFor(f, target, place.RelBare)
}

// NotSpace: a character of a link's href in markdown, which ends at a
// space, a ")" or where a fragment or a query starts.
const NotSpace = `[^)#?\s\v\pZ\x{85}]`

// anyMdLinkRE: any markdown link's href, for link targets.
var anyMdLinkRE = regexp.MustCompile(`\[(?:[^\]]*)\]\((` + NotSpace + `+)[^)]*\)`)

// PageLinkTargets: every rel a page's text, read from f (its page's From),
// links to (wikilinks, markdown links), not in code or math, which show
// them as text (mdtext.MaskCode). Free of which pages are there, so the
// entry keeps with the page's own stamp (PageMetaEntry): a wikilink is
// listed under each of its rels (place.TargetRels), a markdown link under
// the one its href leads to (place.ResolveHref, "/page/rel" as written).
// A task embed names no page and lists none (mdtext.TaskEmbed). The
// entries are kept in memory alone (MetaCache), none on disk: what this
// lists holds from a start on.
func PageLinkTargets(content string, f place.From) map[string]bool {
	content, _ = mdtext.MaskCode(content)
	targets := map[string]bool{}
	for _, m := range mdtext.WikilinkRE.FindAllStringSubmatch(content, -1) {
		if page, _, _ := mdtext.SplitWikilink(m[1]); page != "" && !mdtext.TaskEmbed(strings.TrimSpace(page)) {
			for _, rel := range place.TargetRels(f, page) {
				targets[rel] = true
			}
		}
	}
	for _, m := range anyMdLinkRE.FindAllStringSubmatch(content, -1) {
		if rel, _, ok := place.ResolveHref(f, m[1]); ok {
			targets[rel] = true
		}
	}
	return targets
}

// PageMetaEntry: what the wiki keeps of a page once read, as of the text
// the store stamped At: its title, the pages it links to, what its embeds
// point to.
type PageMetaEntry struct {
	At storage.Stamp
	// Layout: the wiki's layout its Targets were resolved under: an entry
	// of another is stale (MetaAt), whatever its stamp.
	Layout  place.StoreLayout
	Title   string
	Targets map[string]bool
	// Refs: what the page's embeds point to, outside code (Kinds.Refs): the
	// lists of its [[tasks: …]], which ListPages reads.
	Refs []embeds.Ref
	// ForReaders: the page holds an embed of a kind whose words depend on
	// the reader ([[task:…]]), code included (Kinds.ForReaders): search
	// reads it with their words in place (VisitorSkips).
	ForReaders bool
	// summary: what a folder shows under its title (PageSummary), worked
	// out (summarized) only once a folder lists the page (FolderSummary):
	// the rest never reads it, and a start would pay it for every page.
	Summary    string
	Summarized bool
}

// PageTasksEmbeds: the params of each [[tasks: …]] on a page, outside code.
func PageTasksEmbeds(content string) []tasksyntax.TasksParams {
	masked, _ := mdtext.MaskCode(content)
	var out []tasksyntax.TasksParams
	for i, m := range tasksyntax.TasksRE.FindAllStringSubmatch(masked, -1) {
		p := tasksyntax.ParseTasksParams(tasksyntax.EmbedArgs(m))
		p.Src = &tasksyntax.EmbedSrc{Index: i, Raw: tasksyntax.EmbedArgs(m)}
		out = append(out, p)
	}
	return out
}

// PageRef is a page as {slug, title}.
type PageRef struct{ Slug, Title string }

// CmpBool: a before b where a is true and b isn't, for a sort.
func CmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// FolderChoice: a folder as a field suggests it: its path, and for the
// user's private folder and their groups' the place's name ("👥 dev").
type FolderChoice struct{ Path, Label string }

// CleanFolder: a folder argument as a slug prefix: "/page/tickets/",
// "tickets/" and "tickets" all become "tickets". "" means the whole wiki.
func CleanFolder(s string) string {
	s = strings.TrimSpace(s)
	if _, after, found := strings.Cut(s, "/page/"); found {
		s = after
	}
	return strings.Trim(s, "/")
}
