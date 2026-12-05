// The wiki's pages as files: slugs and paths, listing,
// sharing mode, the link graph (link targets, backlinks, rewriting links on
// a rename), the task app's lists and home as pages declare them, url(),
// and what a request (Req) looks up once: its pages, tasks and lists, the
// counts kept for its user, whether it has Updates and an Inbox.

package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/render"
)

// Req is what a response depends on besides the wiki: who asks, the
// sharing mode, what the views ask of the request (asked), and what is
// looked up once per request: the wiki's pages (one walk of its folders,
// however many parts of a page view list them), the task lists and the
// pinned lists they declare. A request that writes pages and then lists
// them would see the list from before: none does. The web makes it from
// the request (Server.newReq); it holds nothing of HTTP.
type Req struct {
	User       Asker  // who is asking (userOf): its Name "" without users
	Sharing    bool   // sharing mode: what shows other pages around the page is hidden, pages not for sharing left out
	stamp      string // TaskFiles.Stamp of the user (tasksStamp)
	pinnedDone bool
	pinned     []ListInfo  // the pinned lists (PinnedLists), once
	Counts     *TaskCounts // the Tasks links' counts, once (the web's taskCountsOnce)
	watchNews  *int        // WatchCount, once
	files      []PageFile  // IterPages, once
	stats      []pageStat  // the same with their mtimes, once
	tasksTimes string      // tasksMtimes, once (tasksKey)
	slugs      map[string]bool
	lists      map[string]ListInfo
	open       []*Task // OpenTasks, once
	openRead   bool
	recent     []*Task // recentClosed, once
	recentRead bool
	TasksPlace string // the view /tasks shows (tasksPage): where its Tasks links go
	// Asked: what the views ask of the request (RequestFacts); nil for a
	// Req made without one (a tool's, a test's).
	Asked *RequestFacts
}

// PageFiles: IterPages, once per request (rq nil: listed now).
func (rq *Req) PageFiles(wk *Wiki) []PageFile {
	if rq == nil {
		return wk.IterPages()
	}
	if rq.files == nil {
		rq.files = wk.IterPages()
		if rq.files == nil {
			rq.files = []PageFile{}
		}
	}
	return rq.files
}

// RecentClosed: the closed tasks of this month and the last that have news
// for the request's user (RecentUpdates), read once a request.
func (rq *Req) RecentClosed(wk *Wiki) []*Task {
	if rq == nil {
		return nil
	}
	if !rq.recentRead {
		rq.recent, rq.recentRead = wk.RecentUpdates(rq.User), true
	}
	return rq.recent
}

// OpenTasks: the open tasks the request's user sees, read once per request
// (rq nil: read now, shared ones only): the Tasks links' counts, the task
// places and a page's linked tasks all go by them, and reading them is
// reading and parsing the task files whole.
func (rq *Req) OpenTasks(wk *Wiki) []*Task {
	if rq == nil {
		return wk.TaskFiles.Open(Asker{})
	}
	if !rq.openRead {
		rq.open, rq.openRead = wk.TaskFiles.Open(rq.User), true
	}
	return rq.open
}

// pageStat: a page's file and its mtime when the page was listed.
type pageStat struct {
	PageFile
	Mtime time.Time
}

// PageStats: every page with its file's mtime, once per request (rq nil:
// now), so that a search's indexes look at each file once between them. A
// page whose file is gone meanwhile is left out.
func (rq *Req) PageStats(wk *Wiki) []pageStat {
	if rq != nil && rq.stats != nil {
		return rq.stats
	}
	files := rq.PageFiles(wk)
	out := make([]pageStat, 0, len(files))
	for _, p := range files {
		if st, err := os.Stat(p.Path); err == nil {
			out = append(out, pageStat{p, st.ModTime()})
		}
	}
	if rq != nil {
		rq.stats = out
	}
	return out
}

// SlugSet: every page's slug (SlugSet), once per request.
func (rq *Req) SlugSet(wk *Wiki) map[string]bool {
	if rq == nil {
		return wk.SlugSet()
	}
	if rq.slugs == nil {
		rq.slugs = map[string]bool{}
		for _, p := range rq.PageFiles(wk) {
			rq.slugs[p.Slug] = true
		}
	}
	return rq.slugs
}

// TaskLists: TaskLists for the user asking, once per request.
func (rq *Req) TaskLists(wk *Wiki) map[string]ListInfo {
	if rq == nil {
		return wk.TaskLists(Asker{})
	}
	if rq.lists == nil {
		rq.lists = wk.TaskLists(rq.User)
	}
	return rq.lists
}

// RequestFacts: what the views ask of the request a Req was made from,
// without the request: what it says plainly (its host, its path), read
// when the Req is made, and what is asked when a view asks (whether a
// session holds, a cookie), by functions the web sets.
type RequestFacts struct {
	Host, Path string                           // the request's Host and URL.Path
	SignedIn   func() bool                      // it comes with a session that holds (Server.isSignedIn)
	Cookie     func(name string) (string, bool) // the value of its cookie name, if it has one
}

// Who: the user asking, "" for none (rq nil: Zonewiki itself, which has no
// private tasks of its own).
func (rq *Req) Who() Asker {
	if rq == nil {
		return Asker{}
	}
	return rq.User
}

// IsProtected: the home page, a user's private home and a group's home, never renamed or deleted.
func (wk *Wiki) IsProtected(slug string) bool {
	return slug == "index" || wk.isPrivateHome(slug) || wk.isGroupHome(slug)
}

// SafePath is the page's file when it is inside the wiki and not in a
// folder IterPages skips (_assets, _tasks, .leaf, .git …: no pages there,
// so no route reads or writes a .md file there); "" otherwise.
//
// It is the file the slug names and no other, so that what a route opens
// is what PlaceOf judged (the slug, cleaned): nothing on the way to it is
// a symlink (a link would take a shared page's name to another user's
// page, or out of the wiki: a link is no page, as IterPages skips it), and
// the file system reads the name as it is written: no '\', which Windows
// takes for a folder's end, no name ending in '.' or ' ', which it drops,
// no ':' and none of its devices' names (pagePart), and no short 8.3 name or other case that it would find
// another folder by (the path resolved is the path asked for).
//
// Nor for a "~" anywhere but first in a user's folder in spaces/
// (UserMarkPlaced), where mdtext.ToSlug keeps it and nowhere else, and for
// a name with a control character or a backslash
// (mdtext.BadNameRune) or a double quote at its start: a line break in a
// name started a commit message's next line, where git reads trailers
// ("Assistant: Claude"), and git quotes such a name where it lists files
// (cleanPath hides it).
func (wk *Wiki) SafePath(slug string) string {
	if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
		return ""
	}
	clean := path.Clean(slug)
	if !UserMarkPlaced(clean) {
		return ""
	}
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		if part == ".." || !pagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return ""
		}
	}
	target := filepath.Join(wk.wikiRoot(), filepath.FromSlash(clean+".md"))
	if ResolvePath(target) != target {
		return ""
	}
	// A link that leads nowhere resolves to itself: a write would go through it.
	if st, err := os.Lstat(target); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return ""
	}
	return target
}

// pagePart: name can be a folder's or a page's in a slug: the file system
// reads it as written (SafePath), on every system a wiki's files may be
// copied or cloned to. So no ':' either, which on Windows names a stream
// inside another file (git can't check such a file out there).
func pagePart(name string) bool {
	return plainPart(name) && !strings.ContainsRune(name, ':')
}

// NameRefused says why pagePart refuses a part of slug that a person may
// well have typed (a ':' or a device's name), ok false when it is none of
// those: what a page's routes and an assistant's tools answer in place of a
// bare "Bad Request". It speaks only of the name asked for.
func NameRefused(slug string) (why said, ok bool) {
	for _, part := range strings.Split(slug, "/") {
		switch {
		case deviceName(part):
			return msgPageNameDevice.With(part), true
		case strings.ContainsRune(part, ':'):
			return msgPageNameColon.With(part), true
		}
	}
	return why, false
}

// TitleRefused: why title can't be the title of a page Zonewiki makes
// from it, its line "# title", if not: one with a line break
// (mdtext.HasLineBreak) would be a title and lines of its own.
func TitleRefused(title string) error {
	if mdtext.HasLineBreak(title) {
		return Refuse(msgPageTitleLines)
	}
	return nil
}

// plainPart: name is a file's or folder's own on every system: no '\\', no
// end in '.' or ' ' (which Windows drops), and not one of Windows' devices
// (deviceName). An upload's name is held to this (UploadNamed), a page's to
// pagePart.
func plainPart(name string) bool {
	return !strings.ContainsRune(name, '\\') && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") && !deviceName(name)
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

// wikiRoot: the wiki's folder, its symlinks followed (cfg.Data is so from
// the start, but a test may set another), which SafePath finds pages in;
// kept in wikiRoots.
func (wk *Wiki) wikiRoot() string {
	wk.wikiRoots.Lock()
	defer wk.wikiRoots.Unlock()
	if wk.wikiRoots.data != wk.Cfg.Data || wk.wikiRoots.root == "" {
		wk.wikiRoots.data, wk.wikiRoots.root = wk.Cfg.Data, ResolvePath(wk.Cfg.Data)
	}
	return wk.wikiRoots.root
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
func WriteText(p, text string) error { return atomicfile.Write(p, text) }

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

// IterPages lists every page, skipping _* folders (assets, the tasks) and
// hidden ones (.zone, .git), which it doesn't walk into, and what SafePath
// opens no page by: a symlink (to a file or a folder; whoever reads the
// list reads its files), a name the file system wouldn't read as written,
// a "~" anywhere but first in a user's folder (UserMarkPlaced).
func (wk *Wiki) IterPages() []PageFile {
	wk.PageWalks.Add(1)
	var out []PageFile
	wk.walkPages(func(p PageFile) { out = append(out, p) }, nil)
	return out
}

// walkPages: IterPages' walk, each page handed to page; and, when marked
// isn't nil, what it skips for a "~" alone (UserMarkPlaced) handed to
// marked, by its path as on disk: a page's file, or a folder's (with "/")
// that holds a page, nothing in it besides (StrayMarks).
func (wk *Wiki) walkPages(page func(PageFile), marked func(rel string)) {
	root := wk.Cfg.Data
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case strings.HasPrefix(d.Name(), "_") || strings.HasPrefix(d.Name(), ".") || !pagePart(d.Name()):
				return filepath.SkipDir
			case !UserMarkPlaced(rel):
				if marked != nil && holdsPage(p) {
					marked(rel + "/")
				}
				return filepath.SkipDir
			}
			return nil
		}
		slug, ok := strings.CutSuffix(rel, ".md")
		switch {
		case !ok || !pagePart(strings.TrimSuffix(d.Name(), ".md")):
		case UserMarkPlaced(slug):
			page(PageFile{p, slug})
		case marked != nil:
			marked(rel)
		}
		return nil
	})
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

// pagesToRewrite: the pages a change rewrites wherever they are, for
// whoever makes it (links re-pointed for a rename, a folder's move or a
// note appended; a tag or a list renamed in embeds): IterPages, but for
// what lies in private/ or groups/ from before spaces/ (inFormerFolders),
// which no one sees: written and committed, it would be read in the
// history by its former place's people. The move into spaces/ itself
// (upgrade_spaces.go) reads IterPages.
func (wk *Wiki) pagesToRewrite() []PageFile {
	return slices.DeleteFunc(wk.IterPages(), func(p PageFile) bool { return wk.inFormerFolders(p.Slug) })
}

// SortedPages: every page of the wiki (IterPages), by slug, whoever may see
// it: what shows them to someone asks first (CanSee).
func (wk *Wiki) SortedPages() []PageFile { return sortPages(wk.IterPages()) }

// sortPages sorts pages by slug, in place.
func sortPages(pages []PageFile) []PageFile {
	sort.Slice(pages, func(i, j int) bool { return pages[i].Slug < pages[j].Slug })
	return pages
}

// AllSlugs: every page's slug, sorted, whoever may see the page
// (SortedPages).
func (wk *Wiki) AllSlugs() []string {
	var out []string
	for _, p := range wk.SortedPages() {
		out = append(out, p.Slug)
	}
	return out
}

// SameNamePages: the pages rq's user sees (and sharing mode shows) whose
// last part is slug's, slug itself aside: what a link to the missing page
// slug may have meant ([[foo]] for journal/foo, [[old/foo]] for new/foo).
// Links are paths from the root and never resolve by a name alone, so this
// only helps to fix one (the editor's Did you mean). At most limit, by slug.
func (wk *Wiki) SameNamePages(rq *Req, slug string, limit int) []string {
	name := path.Base(slug)
	var out []string
	for _, p := range rq.PageFiles(wk) {
		if p.Slug != slug && path.Base(p.Slug) == name && !wk.HiddenPage(rq, p.Slug) {
			out = append(out, p.Slug)
		}
	}
	sort.Strings(out)
	return out[:min(limit, len(out))]
}

// SlugSet: every page's slug as a set, whoever may see the page: for whether
// a page is there, not for what to show.
func (wk *Wiki) SlugSet() map[string]bool {
	out := map[string]bool{}
	for _, p := range wk.IterPages() {
		out[p.Slug] = true
	}
	return out
}

// Quicknote is a note in the list.
type Quicknote struct {
	Slug, Title, Date string
	ts                time.Time
}

// ListQuicknote: every note, newest first (in sharing mode without
// those not for sharing): the wiki's top level, or with users only the top
// of the user's private folder (InQuicknote).
func (wk *Wiki) ListQuicknote(rq *Req) []Quicknote {
	folders := []string{""}
	if own := wk.PrivateFolder(rq.User); own != "" {
		folders = []string{own}
	}
	var notes []Quicknote
	for _, folder := range folders {
		prefix := ""
		if folder != "" {
			prefix = folder + "/"
		}
		entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder)))
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".md") || e.Type()&fs.ModeSymlink != 0 {
				continue // a link is no note, as it is no page (SafePath)
			}
			slug := prefix + strings.TrimSuffix(name, ".md")
			m := QuicknoteRE.FindStringSubmatch(slug)
			if m == nil || !wk.InQuicknote(rq.User, slug) || wk.HiddenPage(rq, slug) {
				continue
			}
			ts, err := time.ParseInLocation("2006-01-02_15-04-05", m[1], wk.Zone())
			if err != nil {
				continue
			}
			title, _ := wk.PageMeta(filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md"), slug)
			notes = append(notes, Quicknote{slug, title, ts.Format("2006-01-02 15:04"), ts})
		}
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].ts.After(notes[j].ts) })
	return notes
}

type noshareEntry struct {
	mtime  time.Time
	hidden bool
}

// IsNoshare: a page the noshare setting names: in a noshare folder, or with a
// noshare tag in its frontmatter.
func (wk *Wiki) IsNoshare(slug string) bool {
	s := wk.Settings()
	if wk.inNoshareFolder(slug) {
		return true
	}
	if len(s.NoshareTags) == 0 {
		return false
	}
	p := wk.SafePath(slug)
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	if err != nil {
		return false
	}
	wk.noshareMu.Lock()
	cached, ok := wk.noshareCache[slug]
	wk.noshareMu.Unlock()
	if ok && cached.mtime.Equal(st.ModTime()) {
		return cached.hidden
	}
	hidden := false
	if text, err := ReadText(p); err == nil {
		meta, _ := mdtext.ParseFrontmatter(text)
		for _, t := range meta.Tags {
			if s.NoshareTags[strings.ToLower(t)] {
				hidden = true
			}
		}
	}
	wk.noshareMu.Lock()
	wk.noshareCache[slug] = noshareEntry{st.ModTime(), hidden}
	wk.noshareMu.Unlock()
	return hidden
}

// HiddenPage: a page to leave out of this response: one the user doesn't
// find (CanFind: a page of a space they aren't in, the wiki's guide to who
// isn't in the main space), or sharing mode is on and the page is not for
// sharing. A page they open by its name asks CanSee and sharing mode
// alone (refusePage), as the wiki's guide is every user's to read.
func (wk *Wiki) HiddenPage(rq *Req, slug string) bool {
	return rq != nil && (!wk.CanFind(rq.User, slug) || rq.Sharing && wk.IsNoshare(slug))
}

// inNoshareFolder: slug is in a folder not for sharing (IsNoshare, its
// folders alone).
func (wk *Wiki) inNoshareFolder(slug string) bool {
	low := strings.ToLower(slug)
	for _, f := range wk.Settings().NoshareFolder {
		if strings.HasPrefix(low, f) || low == f[:len(f)-1] {
			return true
		}
	}
	return false
}

// pastNoshare: in sharing mode, the past of slug, a page nobody sees now
// (deleted, or in private/ or groups/ from before spaces/), is left out:
// its folder is not for sharing, by its name or by the name it became in
// spaces/ (FormerPathNow), or the page lying now where it became is not
// (IsNoshare of that page: its own tags). Nothing of a file lying at slug
// itself is read.
func (wk *Wiki) pastNoshare(slug string) bool {
	if wk.inNoshareFolder(slug) {
		return true
	}
	now, ok := FormerPathNow(slug)
	return ok && wk.IsNoshare(now)
}

// SeesPast: how rq's user reads the past of the page slug, for the doors
// that read nothing else (its versions, a version, a diff; Deleted Pages):
// shown, as a page they see now (HiddenPage), or only in its past (past),
// where the history keeps it in a place of theirs but they don't see what
// lies there now (CanSeeInHistory: what git holds in private/ and groups/
// from before spaces/). A page seen only in its past is read as one that
// isn't there: nothing of a file at its path is read for it, its tags
// neither (in sharing mode only its folder hides it, as a deleted page's,
// and what it became: pastNoshare).
func (wk *Wiki) SeesPast(rq *Req, slug string) (shown, past bool) {
	if wk.CanSee(rq.User, slug) {
		return !wk.HiddenPage(rq, slug), false
	}
	if !wk.CanSeeInHistory(rq.User, slug) || rq.Sharing && wk.pastNoshare(slug) {
		return false, false
	}
	return true, true
}

// PageTaskRefs: the ids of the tasks a page refers to with [[task:…]],
// those user sees.
func (wk *Wiki) PageTaskRefs(user Asker, content string) map[string]bool {
	masked, _ := mdtext.MaskCode(content)
	var refs []string
	for _, m := range TaskRefRE.FindAllStringSubmatch(masked, -1) {
		refs = append(refs, strings.ToLower(m[1]))
	}
	out := map[string]bool{}
	for _, t := range wk.ResolveTaskRefs(user, refs) {
		if t != nil {
			out[t.ID] = true
		}
	}
	return out
}

// resolveRelativeLink resolves a link target (without .md) against the
// source page's folder, ../ and ./ normalized; "" when nothing is left.
func resolveRelativeLink(href, source string) string {
	parts := strings.Split(source, "/")
	var norm []string
	for _, part := range append(parts[:len(parts)-1:len(parts)-1], strings.Split(href, "/")...) {
		switch {
		case part == "..":
			if len(norm) > 0 {
				norm = norm[:len(norm)-1]
			}
		case part != "" && part != ".":
			norm = append(norm, part)
		}
	}
	return strings.Join(norm, "/")
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// resolveMdLink: a relative .md link as a slug, "" when external.
func resolveMdLink(href, source string) string {
	if hasAnyPrefix(href, "http://", "https://", "//", "/") {
		return ""
	}
	return resolveRelativeLink(href[:len(href)-3], source)
}

// resolveBareLink: a bare relative link (no extension) as a slug, "" when external.
func resolveBareLink(href, source string) string {
	if hasAnyPrefix(href, "http://", "https://", "//", "/", "#") || strings.Contains(href, ":") {
		return ""
	}
	return resolveRelativeLink(href, source)
}

// linkTarget: the slug a relative markdown link from source leads to ("" when
// external), and whether it names the file (.md).
func linkTarget(href, source string) (string, bool) {
	if strings.HasSuffix(href, ".md") {
		return resolveMdLink(href, source), true
	}
	return resolveBareLink(href, source), false
}

// relHref: a relative link to target from the folder dir, as a .md link or bare.
func relHref(target, dir string, md bool) string {
	if md {
		return relPath(target, dir) + ".md"
	}
	return relPath(target, dir)
}

// wikilink is a [[…]] taken apart: its page, #section and |label, each
// kept as written. String puts it together again (fmt.Stringer).
type wikilink struct {
	page, section, label string
	hasSection, hasLabel bool
}

func parseWikilink(m string) wikilink {
	target, label, bar := strings.Cut(m[2:len(m)-2], "|")
	page, section, hash := strings.Cut(target, "#")
	return wikilink{page, section, label, hash, bar}
}

func (l wikilink) String() string {
	s := "[[" + l.page
	if l.hasSection {
		s += "#" + l.section
	}
	if l.hasLabel {
		s += "|" + l.label
	}
	return s + "]]"
}

const notSpace = `[^)#?\s\v\pZ\x{85}]`

// anyMdLinkRE: any markdown link's href, for link targets.
var anyMdLinkRE = regexp.MustCompile(`\[(?:[^\]]*)\]\((` + notSpace + `+)[^)]*\)`)

// PageLinkTargets: every slug a page links to (wikilinks, markdown links),
// not in code or math, which show them as text (mdtext.MaskCode).
func PageLinkTargets(content, slug string) map[string]bool {
	content, _ = mdtext.MaskCode(content)
	targets := map[string]bool{}
	for _, m := range mdtext.WikilinkRE.FindAllStringSubmatch(content, -1) {
		if page, _, _ := mdtext.SplitWikilink(m[1]); page != "" {
			targets[mdtext.ToSlug(page)] = true
		}
	}
	for _, m := range anyMdLinkRE.FindAllStringSubmatch(content, -1) {
		href := m[1]
		var resolved string
		if strings.HasPrefix(href, "/page/") {
			resolved = href[len("/page/"):] // absolute, as a rename re-points it
		} else {
			resolved, _ = linkTarget(href, slug)
		}
		if resolved != "" {
			targets[resolved] = true
		}
	}
	return targets
}

type pageMetaEntry struct {
	mtime   time.Time
	title   string
	targets map[string]bool
	embeds  []TasksParams
	// taskRefs: the page refers to tasks ([[task:…]]): search reads it with
	// their titles in place (VisitorSkips).
	taskRefs bool
}

// pageTasksEmbeds: the params of each [[tasks: …]] on a page, outside code.
func pageTasksEmbeds(content string) []TasksParams {
	masked, _ := mdtext.MaskCode(content)
	var out []TasksParams
	for i, m := range TasksRE.FindAllStringSubmatch(masked, -1) {
		p := ParseTasksParams(EmbedArgs(m))
		p.Src = &EmbedSrc{i, EmbedArgs(m)}
		out = append(out, p)
	}
	return out
}

// TaskList is an embed that names a list ([[tasks: list=<name>]]): the
// name as written (cleaned) and the embed's params.
type TaskList struct {
	Name   string      // the list, as list= names it, cleaned (CleanList)
	Params TasksParams // all of the embed's params, list= among them
}

// embedsLists: those of a page's embeds that name a list.
func embedsLists(embeds []TasksParams) []TaskList {
	var out []TaskList
	for _, p := range embeds {
		if name := CleanList(p.Get("list")); name != "" {
			out = append(out, TaskList{name, p})
		}
	}
	return out
}

func (wk *Wiki) pageMetaEntryOf(p, slug string) pageMetaEntry {
	st, err := os.Stat(p)
	if err != nil {
		wk.metaMu.Lock()
		delete(wk.metaCache, slug)
		wk.metaMu.Unlock()
		return pageMetaEntry{title: mdtext.SlugDisplayName(slug), targets: map[string]bool{}}
	}
	wk.metaMu.Lock()
	cached, ok := wk.metaCache[slug]
	wk.metaMu.Unlock()
	if ok && cached.mtime.Equal(st.ModTime()) {
		return cached
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return pageMetaEntry{title: mdtext.SlugDisplayName(slug), targets: map[string]bool{}}
	}
	content := Newlines(strings.ToValidUTF8(string(b), "�"))
	// A clone: the title is a piece of content, and would keep the whole file in memory.
	entry := pageMetaEntry{st.ModTime(), strings.Clone(mdtext.PageTitle(content, slug)), PageLinkTargets(content, slug), pageTasksEmbeds(content),
		TaskRefRE.MatchString(content)}
	wk.metaMu.Lock()
	wk.metaCache[slug] = entry
	wk.metaMu.Unlock()
	return entry
}

// prunePageMeta drops the cache's entries of pages that aren't among pages
// (every page, as just listed): without it each deleted or renamed page
// would stay for as long as Zonewiki runs. At most once a minute: it goes
// through every page.
func (wk *Wiki) prunePageMeta(pages []PageFile) {
	wk.metaMu.Lock()
	defer wk.metaMu.Unlock()
	if since := wk.Now().Sub(wk.metaPruned); since >= 0 && since < time.Minute { // not if the clock went back
		return
	}
	wk.metaPruned = wk.Now()
	there := make(map[string]bool, len(pages))
	for _, p := range pages {
		there[p.Slug] = true
	}
	for slug := range wk.metaCache {
		if !there[slug] {
			delete(wk.metaCache, slug)
		}
	}
}

// PageMeta: a page's title and outgoing link targets, cached by mtime.
func (wk *Wiki) PageMeta(p, slug string) (string, map[string]bool) {
	e := wk.pageMetaEntryOf(p, slug)
	return e.title, e.targets
}

// ListPages: the pages with an embed of the list the request's user names
// ref that the request may show, A–Z by title (the Backlinks of
// /tasks?list=).
func (rq *Req) ListPages(wk *Wiki, ref string) []PageRef {
	lists := rq.TaskLists(wk)
	list, ok := ResolveList(ref, lists)
	var out []PageRef
	for _, p := range rq.PageFiles(wk) {
		if !ok || wk.HiddenPage(rq, p.Slug) {
			continue
		}
		e := wk.pageMetaEntryOf(p.Path, p.Slug)
		for _, l := range embedsLists(e.embeds) {
			if shown, ok := wk.ListOnPage(l.Name, p.Slug, lists); ok && shown.Ref == list.Ref {
				out = append(out, PageRef{p.Slug, e.title})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// PinnedLists: the user's pinned lists (PinnedLists), once per request.
func (rq *Req) PinnedLists(wk *Wiki) []ListInfo {
	if rq == nil {
		return wk.PinnedLists(Asker{}, wk.TaskLists(Asker{}))
	}
	if !rq.pinnedDone {
		rq.pinned, rq.pinnedDone = wk.PinnedLists(rq.User, rq.TaskLists(wk)), true
	}
	return rq.pinned
}

// KeptCounts: the counts of the place key for the request's user, counted
// by count when what was kept is no longer true.
func (rq *Req) KeptCounts(wk *Wiki, key string, count func() TaskCounts) TaskCounts {
	user := rq.Who()
	// The stamp before the count: a write between the two gives counts kept
	// under a stamp that is no longer the files', which are then counted anew.
	stamp, day, set := rq.tasksStamp(wk)+Itoa(int(wk.seenVersion(user.Name))), IsoDay(wk.Today()), wk.Settings()
	wk.countsKept.Lock()
	kept := wk.countsKept.of[user.Name]
	if kept == nil || kept.stamp != stamp || kept.day != day || kept.set != set {
		kept = &userCounts{stamp: stamp, day: day, set: set, counts: map[string]TaskCounts{}}
		wk.countsKept.of[user.Name] = kept
	}
	c, ok := kept.counts[key]
	wk.countsKept.Unlock()
	if ok {
		return c
	}
	c = count()
	wk.countsKept.Lock()
	kept.counts[key] = c
	wk.countsKept.Unlock()
	return c
}

// tasksStamp: TaskFiles.Stamp of the request's user, looked up once a
// request.
func (rq *Req) tasksStamp(wk *Wiki) string {
	if rq == nil {
		return wk.TaskFiles.Stamp(Asker{})
	}
	if rq.stamp == "" {
		rq.stamp = wk.TaskFiles.Stamp(rq.User) + "."
	}
	return rq.stamp
}

// HasUpdates: the request's user has Updates to show (hasUpdates): not in
// sharing mode, where what others wrote to them isn't shown.
func (rq *Req) HasUpdates(wk *Wiki) bool {
	return wk.hasUpdates(rq.Who()) && !(rq != nil && rq.Sharing)
}

// ListHidden: in sharing mode a list that is not for sharing shows nowhere
// in the switcher.
func (rq *Req) ListHidden(l ListInfo) bool { return rq != nil && rq.Sharing && l.NoShare }

// HasInbox: the user has an Inbox to show: anyone without users; with users
// who may write tasks (a viewer makes none), and not in sharing mode, where
// what is private isn't shown.
func (rq *Req) HasInbox(wk *Wiki) bool {
	user := rq.Who()
	if user.Name == Visitor {
		return false
	}
	if wk.InboxOwner(user).Shared() {
		return true
	}
	return wk.MayWriteTasksAt(user, wk.OwnerPlace(wk.InboxOwner(user))) == nil && !(rq != nil && rq.Sharing)
}

// PlaceHref: where a view of the list switcher is, if the user sees it now
// ("" if not: a list deleted or no longer theirs to see, one left out in
// sharing mode, the Inbox where they have none).
func (rq *Req) PlaceHref(wk *Wiki, place string) string {
	switch place {
	case "mine":
		return MineHref
	case "all":
		return "/tasks"
	case InboxRef:
		if rq.HasInbox(wk) {
			return ListHref(InboxRef)
		}
		return ""
	}
	if ref, ok := strings.CutPrefix(place, "list:"); ok {
		if l, ok := ResolveList(ref, rq.TaskLists(wk)); ok && l.Ref == ref && !rq.ListHidden(l) {
			return ListHref(l.Ref)
		}
	}
	return ""
}

// SignedIn: the request rq was made from comes with a session that holds,
// asked now (isSignedIn); false for a Req made without a request.
func (rq *Req) SignedIn() bool {
	if rq.Asked == nil {
		return false
	}
	return rq.Asked.SignedIn()
}

// AllBacklinkCounts: how many pages link to each slug, of those the
// request may see (rq nil: all).
func (wk *Wiki) AllBacklinkCounts(rq *Req) map[string]int {
	counts := map[string]int{}
	for _, p := range rq.PageFiles(wk) {
		if wk.HiddenPage(rq, p.Slug) {
			continue
		}
		_, targets := wk.PageMeta(p.Path, p.Slug)
		for t := range targets {
			if t != p.Slug {
				counts[t]++
			}
		}
	}
	return counts
}

// PageRef is a page as {slug, title}.
type PageRef struct{ Slug, Title string }

// FindBacklinks: the pages with a link to slug, A–Z by title.
func (wk *Wiki) FindBacklinks(slug string) []PageRef { return wk.FindBacklinksIn(wk.IterPages(), slug) }

// FindBacklinksIn: FindBacklinks among pages.
func (wk *Wiki) FindBacklinksIn(pages []PageFile, slug string) []PageRef {
	var out []PageRef
	for _, p := range pages {
		if p.Slug == slug {
			continue
		}
		title, targets := wk.PageMeta(p.Path, p.Slug)
		if targets[slug] {
			out = append(out, PageRef{p.Slug, title})
		}
	}
	wk.prunePageMeta(pages)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// mdLinkRewriteRE: a markdown link, the prefix, the href up to any #anchor,
// ?query or title, and the rest inside the parentheses. Not an image's:
// RE2 has no lookbehind (?<!!): mdLinks checks for the "!".
var mdLinkRewriteRE = regexp.MustCompile(`^(\[[^\]]*\]\()(` + notSpace + `+)([^)]*\))`)

// mdLinkMatch is a markdown link found by mdLinks: its byte range and groups.
type mdLinkMatch struct {
	start, end         int
	prefix, href, rest string
}

// mdLinks finds the markdown links (not images) in text: from each "["
// not after "!", leftmost
// first, going on after a match's end.
func mdLinks(text string) []mdLinkMatch {
	var out []mdLinkMatch
	for i := 0; i < len(text); {
		j := strings.IndexByte(text[i:], '[')
		if j < 0 {
			break
		}
		i += j
		if i > 0 && text[i-1] == '!' {
			i++
			continue
		}
		m := mdLinkRewriteRE.FindStringSubmatchIndex(text[i:])
		if m == nil {
			i++
			continue
		}
		out = append(out, mdLinkMatch{i, i + m[1], text[i+m[2] : i+m[3]], text[i+m[4] : i+m[5]], text[i+m[6] : i+m[7]]})
		i += m[1]
	}
	return out
}

// replaceMdLinks rewrites each markdown link with fn (its text as written
// when fn returns it unchanged).
func replaceMdLinks(text string, fn func(m mdLinkMatch) string) string {
	var b strings.Builder
	last := 0
	for _, m := range mdLinks(text) {
		b.WriteString(text[last:m.start])
		b.WriteString(fn(m))
		last = m.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// MdLinkMisses: the markdown links in content (code aside) that lead to no
// page: each link as written → the slug it resolves to. External links,
// anchors, folders (a trailing /), files (another extension) and Zonewiki's own
// _folders and views are not checked.
func MdLinkMisses(content, slug string, slugs map[string]bool) map[string]string {
	text, _ := mdtext.MaskCode(content)
	misses := map[string]string{}
	for _, m := range mdLinks(text) {
		href := m.href
		var target string
		switch {
		case strings.HasPrefix(href, "/page/"):
			target = href[len("/page/"):]
		case hasAnyPrefix(href, "http://", "https://", "//", "/", "#") || strings.Contains(href, ":") || strings.HasSuffix(href, "/"):
			continue
		case strings.HasSuffix(href, ".md"):
			target = resolveMdLink(href, slug)
		case strings.Contains(href[strings.LastIndex(href, "/")+1:], "."):
			continue
		default:
			target = resolveBareLink(href, slug)
		}
		if target != "" && strings.HasPrefix(strings.Split(target, "/")[0], "_") {
			continue // Zonewiki's own folders and views
		}
		if target != "" && !slugs[target] {
			misses[text[m.start:m.end]] = target
		}
	}
	return misses
}

// posixDir is posixpath.dirname ("a" → "").
func posixDir(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return strings.TrimRight(p[:i], "/")
	}
	return ""
}

// relPath is posixpath.relpath(target, start) for slugs.
func relPath(target, start string) string {
	if start == "" {
		start = "."
	}
	rel, err := filepath.Rel(start, target)
	if err != nil {
		return target
	}
	return filepath.ToSlash(rel)
}

// RewritePageLinks points every link to oldSlug in text at newSlug. With a
// section (a heading's text), links without an #anchor of their own point
// at that heading of newSlug (a note appended to a page is that
// section now). Wikilinks and markdown links (relative, .md, /page/) keep
// their style, anchor and title; relative hrefs are recomputed from
// source's folder. Code is left alone. A wikilink that names its page
// keeps its words where not every reader of source sees newSlug
// (keepWords).
func (wk *Wiki) RewritePageLinks(text, oldSlug, newSlug, source, section string) string {
	return wk.rewriteLinksSeenBy(text, oldSlug, newSlug, source, section, wk.PlaceOf(source))
}

// rewriteLinksSeenBy: RewritePageLinks for a text that those who see
// readers' place read, which needn't be source's: a task's (TaskReaders).
func (wk *Wiki) rewriteLinksSeenBy(text, oldSlug, newSlug, source, section string, readers Place) string {
	text, stash := mdtext.MaskCode(text)
	text = mdtext.WikilinkRE.ReplaceAllStringFunc(text, func(m string) string {
		l := parseWikilink(m)
		if page := strings.TrimSpace(l.page); page == "" || page != oldSlug && mdtext.ToSlug(l.page) != oldSlug {
			return m
		}
		l.page = newSlug
		if !l.hasSection && section != "" {
			l.section, l.hasSection = section, true
		}
		return wk.keepWords(l, m, readers).String()
	})
	sourceDir := posixDir(source)
	anchor := ""
	if section != "" {
		anchor = "#" + render.SectionAnchor(section)
	}
	text = replaceMdLinks(text, func(m mdLinkMatch) string {
		rest := m.rest
		if !strings.HasPrefix(rest, "#") {
			rest = anchor + rest
		}
		if strings.HasPrefix(m.href, "/page/") {
			if m.href[len("/page/"):] == oldSlug {
				return m.prefix + "/page/" + newSlug + rest
			}
			return text[m.start:m.end]
		}
		target, isMd := linkTarget(m.href, source)
		if target != oldSlug || target == "" {
			return text[m.start:m.end]
		}
		return m.prefix + relHref(newSlug, sourceDir, isMd) + rest
	})
	return mdtext.UnmaskCode(text, stash)
}

// referenceWrites: what a note's append writes of the pages whose links to
// oldSlug follow it (to a section of newSlug: RewritePageLinks): each such
// page with its links re-pointed, from the text over gives it where it
// gives one (the page appended to; nil: the note, gone), for writeFiles;
// and the pages that couldn't be read. Only the pages of the places into
// says yes to are rewritten (linksInto), and of those no guide user
// doesn't write (guideRefused): its link stays. The tasks' links follow
// by taskReferences.
func (wk *Wiki) referenceWrites(user Asker, into func(Place) bool, oldSlug, newSlug, section string, over map[string]*string) ([]fileWrite, []error) {
	var files []fileWrite
	var errs []error
	for _, p := range wk.pagesToRewrite() {
		given, ok := over[p.Path]
		if !into(wk.PlaceOf(p.Slug)) || !ok && wk.guideRefused(user, p.Slug) {
			continue
		}
		content := deref(given)
		if ok && given == nil {
			continue
		}
		if !ok {
			var err error
			if content, err = ReadText(p.Path); err != nil {
				errs = append(errs, &fileErr{p.Path, err})
				continue
			}
		}
		if n := wk.RewritePageLinks(content, oldSlug, newSlug, p.Slug, section); n != content {
			files = append(files, fileWrite{path: p.Path, text: &n, mayFail: true})
		}
	}
	return files, errs
}

// taskReferences: how the links to oldSlug are rewritten in the tasks of
// the places into says yes to (to a section of newSlug, as
// referenceWrites the pages'; linksInto), for RenamePageRefs.
func (wk *Wiki) taskReferences(into func(Place) bool, oldSlug, newSlug, section string) func(owner Owner, text string) string {
	return func(owner Owner, text string) string {
		readers := wk.TaskReaders(owner)
		if !into(readers) {
			return text
		}
		return wk.rewriteLinksSeenBy(text, oldSlug, newSlug, "", section, readers)
	}
}

// linksInto: whether the links to moved pages (old → new slug) follow
// on the pages and in the tasks of a place: every reader of the place
// sees where the pages are now (Within each place they enter: one, for
// every move Zonewiki makes), so a link written there tells no reader of
// a place they don't see. A rename inside the main space follows in every
// user's personal space and in each space whose members all see the main
// space; a move into a space in it and in the personal spaces of who is
// in it, not in the space the page left. The mover's own personal space,
// which only they read, follows too. The rewrite is Zonewiki's, wherever
// a link follows: what the mover doesn't write is committed in
// Zonewiki's name, not theirs (commitRepointed); but a narrowed
// connection's (reachesLess) goes only into the places it sees: it
// writes nowhere its user didn't give it. A guide the mover doesn't
// write keeps its link (guideRefused, asked by the callers).
// Nothing is written where no one reads (readByNoOne). Elsewhere the links keep the old address
// (docs/spec/spaces.md, What a move does to links). Each place is asked
// once per move.
func (wk *Wiki) linksInto(mover Asker, moves map[string]string) func(Place) bool {
	var to []Place
	for _, n := range moves {
		if p := wk.PlaceOf(n); !slices.Contains(to, p) {
			to = append(to, p)
		}
	}
	return wk.followsInto(mover, to)
}

// followsInto: linksInto's rule for what is now in the places to (where
// moved pages are, where a renamed or moved list is): whether the text of
// a place names it there, written by mover's move or rename.
func (wk *Wiki) followsInto(mover Asker, to []Place) func(Place) bool {
	narrowed := wk.reachesLess(mover)
	seen := map[Place]bool{}
	return func(q Place) bool {
		in, ok := seen[q]
		if !ok {
			in = mover.Name != "" && q.Own(wk, mover) ||
				(!narrowed || q.Sees(wk, mover)) && !q.readByNoOne(wk) &&
					!slices.ContainsFunc(to, func(p Place) bool { return !q.Within(wk, p) })
			seen[q] = in
		}
		return in
	}
}

// keepWords: l, a wikilink m re-pointed, with the words m showed as its
// label when it has none and not everyone who sees readers' place (where
// the link is written) sees its new page: to them a link to a page they
// don't see is plain text (wikilinker), which would otherwise be its new
// path, a page's name in a place they don't see (a page moved into a
// group's folder, or renamed there).
func (wk *Wiki) keepWords(l wikilink, m string, readers Place) wikilink {
	if l.hasLabel || readers.Within(wk, wk.PlaceOf(l.page)) {
		return l
	}
	_, _, words := mdtext.SplitWikilink(m[2 : len(m)-2])
	l.label, l.hasLabel = words, true
	return l
}

// TaskReaders: the place of those who see the tasks of owner's files: a
// user's private ones, a group's, or the shared ones (everyone's)
// (OwnerPlace).
func (wk *Wiki) TaskReaders(owner Owner) Place { return wk.OwnerPlace(owner) }

// repointedApart: of the files a move or an append wrote (absolute
// paths), those of user's own commit (mine): the files of own (the
// pages it moves or appends to, the note it takes away), and the
// re-pointed pages and task files that lie where the pages are now (a
// place of to) and that user writes (a page CanWrite, a task file
// MayWriteTasksAt of its owner's place, which they see); and the others,
// by the place whose readers see them (a page's, a task file's owner's),
// in the order written, for Zonewiki's commits (commitRepointed): the
// mover's own personal space and the other spaces they write too. So the
// mover's commit holds what the move itself is (what it takes away where
// the pages were, what it puts where they are) and of the links only
// those beside the pages, which every reader of the new place sees:
// what one reader of a commit is told never hangs on which pages of
// another place linked.
func (wk *Wiki) repointedApart(user Asker, to []Place, own, files []string) (mine []string, theirs []placeFiles) {
	for _, f := range files {
		rel, ok := wk.WikiRel(f)
		if !ok || slices.Contains(own, f) {
			mine = append(mine, f)
			continue
		}
		p, isTasks := wk.placeOfFile(rel)
		writes := isTasks && wk.CanSeePath(user, rel) && wk.MayWriteTasksAt(user, p) == nil ||
			!isTasks && wk.CanWrite(user, strings.TrimSuffix(rel, ".md"))
		if writes && slices.Contains(to, p) {
			mine = append(mine, f)
			continue
		}
		i := slices.IndexFunc(theirs, func(t placeFiles) bool { return t.place == p })
		if i < 0 {
			theirs, i = append(theirs, placeFiles{place: p}), len(theirs)
		}
		theirs[i].files = append(theirs[i].files, f)
	}
	return mine, theirs
}

// placeOfFile: the place whose readers see the file rel (its path from
// the wiki's folder, as git names it) that a move or an append re-points
// links on, or a list's op writes: a task file's or a registry's owner's
// (isTasks), a page's.
func (wk *Wiki) placeOfFile(rel string) (p Place, isTasks bool) {
	if owner, ok := wk.TaskFiles.FileOwner(rel); ok {
		return wk.OwnerPlace(owner), true
	}
	if owner, ok := wk.TaskFiles.ListsOwner(rel); ok {
		return wk.OwnerPlace(owner), true
	}
	return wk.PlaceOf(strings.TrimSuffix(rel, ".md")), false
}

// placesOf: the places of the slugs, each once (repointedApart's to).
func (wk *Wiki) placesOf(slugs ...string) []Place {
	var out []Place
	for _, s := range slugs {
		if p := wk.PlaceOf(s); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// placeFiles: files of one place (repointedApart).
type placeFiles struct {
	place Place
	files []string
}

// commitRepointed commits the files of theirs (repointedApart) as
// Zonewiki's, once the mover's own commit is made (never when it
// failed), one commit per place ("Re-point links to <to>", which names
// only where the pages went, a place every reader of those files sees:
// linksInto), so that every commit's files are seen alike by each
// reader: an undo of a commit, Changes in sharing mode, answer alike
// whether a page of another place linked or not, and no reader learns
// from one of Zonewiki's that another place's pages linked too. One that
// fails leaves its links on disk, uncommitted: said in the log, and to
// user only where they see the place (linksUncommitted); where they
// don't, their being told would be the bit the commits are apart for.
func (wk *Wiki) commitRepointed(user Asker, to string, theirs []placeFiles) error {
	if err := wk.commitApart(user, "Re-point links to "+to, theirs); err != nil {
		return &linksLeft{err: err, uncommitted: true}
	}
	return nil
}

// commitApart commits the files of theirs (repointedApart) as Zonewiki's,
// with message, which names nothing a reader of one of those places may
// not see, one commit per place, once the actor's own commit is made: so
// no commit holds files of a place only some of its readers see. One
// that fails leaves its files on disk, uncommitted, as they are read:
// said in the log, and returned (nil: none) only where user sees its
// place.
func (wk *Wiki) commitApart(user Asker, message string, theirs []placeFiles) error {
	var told []error
	for _, t := range theirs {
		err := wk.gitCommitQuiet("", message, t.files...)
		if err == nil {
			continue
		}
		Logf("%s: %v", message, err)
		if t.place.Sees(wk, user) {
			told = append(told, err)
		}
	}
	return errors.Join(told...)
}

// moreLinksLeft: linkErr (linkErrors, or nil) with more too (the links
// commitRepointed couldn't commit), as one linksLeft.
func moreLinksLeft(linkErr, more error) error {
	m := (*linksLeft)(nil)
	if !errors.As(more, &m) {
		return linkErr
	}
	l := (*linksLeft)(nil)
	if !errors.As(linkErr, &l) {
		return m
	}
	return &linksLeft{err: errors.Join(l.err, m.err), left: l.left, uncommitted: true}
}

// linkErrors: what failed while links were re-pointed (nil: nothing), as
// linksLeft: the move itself is done and committed, the links that were
// re-pointed with it or in Zonewiki's commits, the others still point at
// the old name. Each failure is logged; user is told only of those on a
// file of a place they see (fileErr), as of Zonewiki's commits that
// fail (commitRepointed): of one where they don't, their being told would
// say that a page or a task there linked.
func (wk *Wiki) linkErrors(user Asker, errs []error) error {
	var told []error
	for _, err := range leafErrors(errs) {
		Logf("re-pointing links: %v", err)
		var f *fileErr
		if errors.As(err, &f) {
			if rel, ok := wk.WikiRel(f.path); ok {
				if p, _ := wk.placeOfFile(rel); !p.Sees(wk, user) {
					continue
				}
			}
		}
		told = append(told, err)
	}
	if len(told) == 0 {
		return nil
	}
	return &linksLeft{err: errors.Join(told...), left: true}
}

// leafErrors: errs with each errors.Join taken apart, nils left out.
func leafErrors(errs []error) []error {
	var out []error
	for _, err := range errs {
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			out = append(out, leafErrors(j.Unwrap())...)
		} else if err != nil {
			out = append(out, err)
		}
	}
	return out
}

// fileErr: what kept the links on one file (path: absolute), a page or a
// task file, from being re-pointed or written: its place says whom
// linkErrors tells. As an error it says err.
type fileErr struct {
	path string
	err  error
}

func (e *fileErr) Error() string { return e.err.Error() }

// Unwrap: err, for errors.Is and errors.As.
func (e *fileErr) Unwrap() error { return e.err }

// linksLeft: a move is done, but not every link to it could be re-pointed
// (a page or a task file that can't be read or written, in a place its
// reader sees: linkErrors). Not a failure: the routes go on as after a
// move (it is logged), the MCP tools say so (partly). What it says names
// no file: which it is, and why, is for Zonewiki's log alone (errDetail). As an error it says only that
// links were left (left), or that links re-pointed in a place its reader
// sees aren't committed yet (uncommitted: commitRepointed), or both.
type linksLeft struct {
	err               error
	left, uncommitted bool
}

func (e *linksLeft) Error() string {
	const left, uncommitted = "not every link to it could be re-pointed (check_links finds them)",
		"links to it are re-pointed on pages you see but not committed yet (Uncommitted lists them)"
	switch {
	case e.left && e.uncommitted:
		return left + "; " + uncommitted
	case e.uncommitted:
		return uncommitted
	}
	return left
}

// Unwrap: what kept a link from being re-pointed, for errors.As and the log
// (errDetail).
func (e *linksLeft) Unwrap() error { return e.err }

// errDetail: err as the log says it: links left with what failed and
// where, anything else as it says itself.
func errDetail(err error) string {
	if l := (*linksLeft)(nil); errors.As(err, &l) {
		return l.Error() + ": " + l.err.Error()
	}
	return err.Error()
}

// Partly: err without the links a move left (said in note; each failure
// is logged where it is found: linkErrors, commitRepointed); the error it
// is otherwise.
func Partly(err error) (note string, _ error) {
	var l *linksLeft
	if errors.As(err, &l) {
		return "\nNote: " + l.Error() + ".", nil
	}
	return "", err
}

// NoOnesFolder: what is said of slug, a page or a folder no one may write
// whoever asks, by its name alone (keptNowhere): the name of spaces/
// itself, or private/ or groups/ at the top, where with users nothing is
// kept. It tells nothing of whether anything lies there. ok false for any
// other slug, which is a user's or a group's folder to the refusal.
func (wk *Wiki) NoOnesFolder(slug string) (why said, ok bool) {
	folder, spaces, ok := wk.keptNowhere(slug)
	switch {
	case !ok:
		return why, false
	case spaces:
		return msgFolderSpacesItself.With(folder), true
	}
	return msgFolderClosed.With(folder), true
}

// NotYoursFolder: what is said of a folder a page can't go to because its
// place isn't the user's: another user's folder, or a group's they aren't in
// (which says nothing of whether there is such a group); or what is no one's
// by its name alone, whoever asks (NoOnesFolder).
func (wk *Wiki) NotYoursFolder(slug string) said {
	if why, ok := wk.NoOnesFolder(slug); ok {
		return why
	}
	if InGroupFolder(strings.ToLower(path.Clean(slug))) && wk.Settings().Users != nil {
		return msgFolderGroupNotYours.With()
	}
	return msgFolderUserNotYours.With()
}

// checkReaders: the moves (old → new slug) as far as they take pages to
// another space (docs/spec/users.md, Who may move a page to another space):
// a move inside one space asks nothing; one between two is made only once
// the door has put the question (moveQuestion) and been told yes to it:
// yes, the digest of the question it put (AskError.Digest), "" for none.
// A question that is no longer the one asked (a member list changed, a
// role on it, a page put into the folder since) is asked again, even
// where its words stay the same, so a yes moves nothing it wasn't asked.
// Who may make it the door's own checks ask before, of both ends: whoever
// writes in the space the page leaves and in the one it enters (CanWrite of
// the old slug and of the new), with no further rule for a move to fewer
// people, an admin's too. So the question names nothing the asker doesn't
// see. One rule for a rename, a folder's move, Share…, a note's Move to wiki
// and an assistant's rename_page and file_note.
func (wk *Wiki) checkReaders(moves map[string]string, yes string) error {
	if ask := wk.moveQuestion(moves); ask != nil && yes != ask.Digest() {
		return ask
	}
	return nil
}

// QuestionDigest: what a yes to a move's question carries of it: the first
// 12 hex digits of the SHA-256 of its text, enough that a yes can't be
// guessed, and one to another question is none (checkReaders).
func QuestionDigest(question string) string {
	sum := sha256.Sum256([]byte(question))
	return hex.EncodeToString(sum[:6])
}

// ConfirmValue: the yes a door sends back to the question of a move to the
// name to: the name, # and the question's digest ("spaces/dev/plans#3fa1c2d4e5f6").
// A question with facts beyond its words is digested with them
// (AskError.Confirm).
func ConfirmValue(to, question string) string { return to + "#" + QuestionDigest(question) }

// SplitConfirm: the name and the digest a yes (ConfirmValue) carries; the
// digest "" when it carries none.
func SplitConfirm(confirm string) (name, digest string) {
	i := strings.LastIndexByte(confirm, '#')
	if i < 0 {
		return confirm, ""
	}
	return confirm[:i], confirm[i+1:]
}

// ConfirmedDigest: the digest a yes carries when it is to the name to; ""
// for none, or for a yes to another name.
func ConfirmedDigest(confirm, to string) string {
	if name, digest := SplitConfirm(confirm); name == to && to != "" {
		return digest
	}
	return ""
}

// moveQuestion: what a move to another space asks before it is made (nil
// for moves that all stay in their space): who will no longer see the
// pages and who will see them for the first time, by name (losers both
// ways), and the space they go to by its title and its member list as
// written (spaceWords), or that the same people see it there. A folder's
// move asks once, of all its pages: one sentence for each pair of spaces
// its pages leave and enter (by its first page A–Z), each naming its own
// pages and people. Its words name a few where there are many (the first
// page, "12 people", "10 entries") and no roles; its facts (moveFacts)
// name them all, so its yes is to them.
func (wk *Wiki) moveQuestion(moves map[string]string) *AskError {
	var all []*crossing
	for _, o := range SortedKeys(moves) {
		from, to := wk.PlaceOf(o), wk.PlaceOf(moves[o])
		if from == to {
			continue
		}
		i := slices.IndexFunc(all, func(c *crossing) bool { return c.from == from && c.to == to })
		if i < 0 {
			i = len(all)
			all = append(all, &crossing{from: from, to: to})
		}
		all[i].pages = append(all[i].pages, o)
	}
	if len(all) == 0 {
		return nil
	}
	ask := wk.crossingQuestion(all[0].from, all[0].to, all[0].pages)
	for _, c := range all[1:] {
		ask = msgMoveAskThen.With(ask, wk.crossingQuestion(c.from, c.to, c.pages))
	}
	return &AskError{said: ask, facts: wk.moveFacts(moves, all)}
}

// crossing: the pages (A–Z) of a move that leave the place from for to.
type crossing struct {
	from, to Place
	pages    []string
}

// moveFacts: what a move's question stands for, written out for its
// digest alone: every move (old → new slug, A–Z); for each crossing, who
// loses its pages and who gains them, every name A–Z; and the member list
// of each place pages leave or enter, every entry with its role. The
// question puts the same in words, short; a change to any of it changes
// its yes.
func (wk *Wiki) moveFacts(moves map[string]string, all []*crossing) string {
	var b strings.Builder
	for _, o := range SortedKeys(moves) {
		fmt.Fprintf(&b, "move %q %q\n", o, moves[o])
	}
	var places []Place
	for _, c := range all {
		b.WriteString(wk.crossingFacts(c.from, c.to))
		for _, p := range []Place{c.from, c.to} {
			if !slices.Contains(places, p) {
				places = append(places, p)
			}
		}
	}
	b.WriteString(wk.memberFacts(places...))
	return b.String()
}

// crossingFacts: who loses what leaves the place from for to and who gains
// it, every name A–Z, a line: a move's facts (moveFacts, spaceMoveQuestion).
func (wk *Wiki) crossingFacts(from, to Place) string {
	lose, gain := wk.losers(from, to), wk.losers(to, from)
	slices.Sort(lose)
	slices.Sort(gain)
	return fmt.Sprintf("crossing %v %v loses %q gains %q\n", from, to, lose, gain)
}

// memberFacts: the member list of each of places, every entry with its
// role, a line each: a move's facts (moveFacts, spaceMoveQuestion).
func (wk *Wiki) memberFacts(places ...Place) string {
	var b strings.Builder
	for _, p := range places {
		l, ok := p.members(wk)
		fmt.Fprintf(&b, "list %v %t", p, ok)
		for _, e := range l.entries {
			fmt.Fprintf(&b, " %d:%q:%d", e.who, e.name, e.role)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// crossingQuestion: moveQuestion's sentence of the pages (A–Z) that leave
// the space from for the space to. A sentence of who loses them names the
// space they leave too, so a folder's pages that leave several spaces for
// one are told apart.
func (wk *Wiki) crossingQuestion(from, to Place, pages []string) said {
	left, _, _ := wk.spaceWords(from)
	if len(pages) > 1 {
		return msgMoveAskKeptMany.With(wk.crossingSaid(from, to, msgMovePages.With(len(pages), pages[0]), true), left)
	}
	return msgMoveAskKept.With(wk.crossingSaid(from, to, msgQuoted.With(pages[0]), true), left)
}

// crossingSaid: the question of what (said) leaving the space from for the
// space to: who loses it, by name, and the space it leaves, or who gains
// it, or that the same people see it there, and the space it goes to by
// its title and its member list (spaceWords). A page's question (page,
// crossingQuestion) and a task's or a list's (spaceMoveQuestion) differ
// only in what a page's says more to who loses it: that links to it on
// pages they see lead to no page (crossingQuestion adds, for everyone,
// that a page's earlier versions stay with the space it leaves).
func (wk *Wiki) crossingSaid(from, to Place, what said, page bool) said {
	left, _, now := wk.spaceWords(from)
	title, list, sees := wk.spaceWords(to)
	losing, gaining := people(wk.losers(from, to)), people(wk.losers(to, from))
	switch {
	case losing != nil && gaining != nil:
		return msgSpaceMoveBoth.With(losing, what, left, gaining, title, sees)
	case losing != nil && page:
		return msgMoveAskLose.With(losing, what, left, title, sees)
	case losing != nil:
		return msgSpaceMoveLose.With(losing, what, left, title, sees)
	case gaining != nil:
		return msgMoveAskGain.With(what, list, title, now, gaining)
	}
	return msgMoveAskSame.With(what, title, sees, now)
}

// namesOr: names in a row, the first most of them and how many more
// ("anna, bo and 12 others"), the value of a text's %s: the names alone
// are no words of any language and stay a nameList, the more a text of the
// catalog. No names are none ("").
func namesOr(names []string, most int) fmt.Stringer {
	if len(names) > most {
		return msgNamesAndOthers.With(strings.Join(names[:most], ", "), len(names)-most)
	}
	return nameList(strings.Join(names, ", "))
}

// people: the people named, each once, A–Z, in a row ("anna, bo and
// carol"), more than eight by their number ("12 people"); nil for none.
func people(names []string) fmt.Stringer {
	slices.Sort(names)
	names = slices.Compact(names)
	switch {
	case len(names) == 0:
		return nil
	case len(names) > 8:
		return msgPeopleCount.With(len(names))
	}
	return namesAnd(names)
}

// namesAnd: names in a row, the last after "and" ("@dev and bob", "anna,
// bo and carol"), one name as it is.
func namesAnd(names []string) fmt.Stringer {
	if len(names) == 1 {
		return nameList(names[0])
	}
	return msgNamesAnd.With(nameList(strings.Join(names[:len(names)-1], ", ")), nameList(names[len(names)-1]))
}

// nameList: names in a row (anna, bo), or a single name, as the value of a
// text's %s where another value of the same %s is a said: what names say
// is themselves, in any language. String gives them as they are
// (fmt.Stringer).
type nameList string

func (n nameList) String() string { return string(n) }

// RebaseLinks re-points the links in text, written by page source, for a
// page now at newSource and for pages that moved (moves: old → new slug).
// Every relative link still reaches the same page or file from where the
// page is now, but one of a moved page to a page or file of a space not
// everyone who sees where it is now sees (its old space's; the main
// space's path names none), which keeps the words
// it had and leads to no page there, so its text names no space its
// readers may not see; wikilinks name pages, so only their targets change.
func (wk *Wiki) RebaseLinks(text, source, newSource string, moves map[string]string) string {
	text, stash := mdtext.MaskCode(text)
	text = mdtext.WikilinkRE.ReplaceAllStringFunc(text, func(m string) string {
		l := parseWikilink(m)
		key := strings.TrimSpace(l.page)
		old := key
		if _, ok := moves[key]; !ok {
			old = mdtext.ToSlug(key)
		}
		if _, ok := moves[old]; key == "" || !ok {
			return m
		}
		l.page = moves[old]
		return wk.keepWords(l, m, wk.PlaceOf(newSource)).String()
	})
	sourceDir := posixDir(newSource)
	text = replaceMdLinks(text, func(m mdLinkMatch) string {
		if strings.HasPrefix(m.href, "/page/") {
			if n, ok := moves[m.href[len("/page/"):]]; ok {
				return m.prefix + "/page/" + n + m.rest
			}
			return text[m.start:m.end]
		}
		target, isMd := linkTarget(m.href, source)
		if target == "" {
			return text[m.start:m.end]
		}
		newTarget := target
		if n, ok := moves[target]; ok {
			newTarget = n
		}
		if newSource == source && newTarget == target {
			return text[m.start:m.end]
		}
		if readers, to := wk.PlaceOf(newSource), wk.PlaceOf(newTarget); wk.HistoryPlaceOf(source+".md") != wk.HistoryPlaceOf(newSource+".md") &&
			!to.Shared() && !to.WikiGuide() && !readers.Within(wk, to) {
			// Moved to another place (not the upgrade's move to spaces/,
			// which keeps a page in its place), re-based it would name a
			// space not all its new readers see (../ops/sib): it keeps its
			// words, a link to no page there. A main-space page's path
			// (or the guide's) names no space: re-based, it leads there
			// for who sees it, as a wikilink does.
			return text[m.start:m.end]
		}
		return m.prefix + relHref(newTarget, sourceDir, isMd) + m.rest
	})
	return mdtext.UnmaskCode(text, stash)
}

// moveWithLinks moves the files of pairs (from, to), the pages of moves
// (old → new slug; paths: new slug → its file), points the links to them
// at the new slugs (pages and tasks) and re-bases the moved pages' own
// links, every page it writes asked at once (writeFiles), and takes along
// copies of the uploads the moved pages show (planUploads, shareUploads:
// written first, each moved page's links at its copies; taken: the copies,
// for the move's commit): err, a refusal (the uploads that can't go along
// among them) or a move or a copy that failed, moves and writes nothing,
// the copies made taken away again. Only
// the pages and tasks of the places whose readers all see where the
// moved pages are now are rewritten, and the mover's own personal space (linksInto): who
// reads anywhere else learns nothing of where they went. Others' drafts
// are committed first only in the files it writes, the moved pages and
// those whose links it re-points (othersFirst, writtenBy): a draft
// elsewhere in such a place isn't the move's to commit. A guide the mover
// doesn't write keeps its links (guideRefused). changed: the files whose
// links changed, which the caller commits apart, those the mover writes
// in their commit and the rest in Zonewiki's (repointedApart,
// commitRepointed); linkErr: what failed of those (linkErrors), as a file
// that can't be read or written doesn't stop the others. first is done
// once the write may be made, before anything moves (fileWrites.first).
func (wk *Wiki) moveWithLinks(user Asker, pairs [][2]string, moves, paths map[string]string, first func() error) (changed, taken []string, linkErr, err error) {
	plan, err := wk.planUploads(moves)
	if err != nil {
		return nil, nil, nil, err // the uploads the pages show can't go along: nothing is written
	}
	into := wk.linksInto(user, moves)
	var written []string
	for _, pr := range pairs {
		written = append(written, pr[0])
	}
	// Each page's links re-based from where it moves to, read before
	// anything moves, at the path it will be at.
	var files []fileWrite
	var errs []error
	for _, p := range wk.pagesToRewrite() {
		f, ok, err := wk.movedText(user, p, moves, paths, into, plan)
		switch {
		case err != nil:
			errs = append(errs, err)
		case ok:
			files = append(files, f)
			if f.path == p.Path {
				written = append(written, f.path)
			}
		}
	}
	rewrite := func(owner Owner, text string) string {
		readers := wk.TaskReaders(owner)
		if !into(readers) {
			return text
		}
		for _, o := range SortedKeys(moves) {
			text = wk.rewriteLinksSeenBy(text, o, moves[o], "", "", readers)
		}
		return text
	}
	written = append(written, wk.taskFilesRewritten(rewrite)...)
	first = wk.othersFirst(user, first, wk.writtenBy(written))
	// The moved pages that must be written come first: one that fails then
	// stops the rest before any other page is written (writeFiles).
	slices.SortStableFunc(files, func(a, b fileWrite) int { return cmpBool(!a.mayFail, !b.mayFail) })
	// No upload is written from here till the copies are in place (the
	// uploads' lock, after the task files' one, before CommitMu), so none
	// takes a copy's name meanwhile: one that came since the plan refuses
	// the move (shareUploads).
	wk.uploadMu.Lock()
	staged, err := shareUploads(plan)
	if err != nil {
		wk.uploadMu.Unlock()
		return nil, nil, nil, err
	}
	changed, failed, err := wk.writeFiles(user, fileWrites{moves: pairs, files: files, first: first, whole: true})
	if err != nil {
		staged.drop() // nothing moved: what was made for the copies goes too
		wk.uploadMu.Unlock()
		return nil, nil, nil, movedPageFailed(err, files, paths)
	}
	taken = staged.place()
	wk.uploadMu.Unlock()
	tasks, err := wk.RenamePageRefs(rewrite)
	for _, t := range tasks {
		if !slices.Contains(changed, t) {
			changed = append(changed, t)
		}
	}
	return changed, taken, wk.linkErrors(user, append(errs, failed, err)), nil
}

// cmpBool: a before b where a is true and b isn't, for a sort.
func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// movedPageFailed: err, a move's write's, as the mover is told it where
// a moved page that must show its copies couldn't be written (a fileErr of
// a file that isn't mayFail: writeFiles took the move back): which page,
// by its new slug (paths), the cause in the log. Any other err as it is.
func movedPageFailed(err error, files []fileWrite, paths map[string]string) error {
	var fe *fileErr
	if !errors.As(err, &fe) || !slices.ContainsFunc(files, func(f fileWrite) bool { return f.path == fe.path && !f.mayFail }) {
		return err
	}
	slug := fe.path
	for s, p := range paths {
		if p == fe.path {
			slug = s
		}
	}
	Logf("a moved page can't be written where it goes, the move is taken back: %v", err)
	return writeFailed(msgMovedPageNotWritten.With(slug).String(), errors.New("see Zonewiki's log"))
}

// movedText: what a move (moveWithLinks) writes of the page p: its links
// to the pages moved re-based, where every reader of where it is now sees
// where they went (into; a guide the mover doesn't write keeps its own),
// and for a page that moves, its lists kept (listsKept) and its links to
// the uploads it takes along pointing at their copies (plan, takenText): a
// write that must not fail then, or the page would show lists or files of
// the space it left. ok false: it stays as it is.
func (wk *Wiki) movedText(user Asker, p PageFile, moves, paths map[string]string, into func(Place) bool, plan uploadPlan) (fileWrite, bool, error) {
	newSlug, path := p.Slug, p.Path
	n, moving := moves[p.Slug]
	if moving {
		newSlug, path = n, paths[n]
	}
	rebase := into(wk.PlaceOf(newSlug)) && (moving || !wk.guideRefused(user, p.Slug))
	if !rebase && !moving {
		return fileWrite{}, false, nil
	}
	content, err := ReadText(p.Path)
	if err != nil {
		return fileWrite{}, false, &fileErr{p.Path, err}
	}
	text := content
	if rebase {
		text = wk.RebaseLinks(content, p.Slug, newSlug, moves)
	}
	f := fileWrite{path: path, mayFail: true}
	if moving {
		if t := takenText(plan, p.Slug, wk.PlaceOf(p.Slug), wk.PlaceOf(newSlug), wk.listsKept(text, p.Slug, newSlug)); t != text {
			text, f.mayFail = t, false
		}
	}
	f.text = &text
	return f, text != content, nil
}

// listsKept: the text of a page that moves from slug to newSlug (or of a
// note appended to the page newSlug), so that it shows the lists it
// showed: where the space whose lists a plain name means changes
// (listsHome), an embed's plain name ([[tasks: list=todo]]) that named a
// list of the space it leaves becomes that list's address as the space it
// enters writes it (ListRefOn: main/todo, dev/todo), where every reader of
// newSlug sees that space (Within). Elsewhere it stays plain: an address
// would name a space to readers outside it, or (private/) a list of each
// reader's own. A name that named no list, an address with its space
// (read alike in every space) and a link's (read where there is no page)
// stay, and so does code (rewriteListRefs).
func (wk *Wiki) listsKept(text, slug, newSlug string) string {
	from, to := wk.listsHome(slug), wk.listsHome(newSlug)
	if from == to || !wk.PlaceOf(newSlug).Within(wk, wk.OwnerPlace(from)) {
		return text
	}
	reg := wk.TaskFiles.ReadLists(from)
	return rewriteListRefs(text, from, func(ref string, _ Owner, link bool) string {
		a := ParseListAddress(ref)
		if link || a.Space != "" || reg.Find(a.Name) == nil {
			return ref
		}
		return ListRefOn(from, a.Name, to)
	})
}

// FolderChoice: a folder as a field suggests it: its path, and for the
// user's private folder and their groups' the place's name ("👥 dev").
type FolderChoice struct{ Path, Label string }

// FolderChoices: pageFolders, with the user's own places first and named:
// their private folder and the folders of their groups, then what is in
// them, then the wiki's folders, each A–Z. What is typed and saved is the
// path all the same.
func (wk *Wiki) FolderChoices(rq *Req) []FolderChoice {
	var own, wiki []FolderChoice
	for _, f := range wk.pageFolders(rq) {
		p := wk.PlaceOf(f + "/x")
		switch {
		case f == p.Folder() && (p.Own(wk, rq.Who()) || p.ForMembers()):
			own = append(own, FolderChoice{f, folderLabel(p, f)})
		case p.Shared():
			wiki = append(wiki, FolderChoice{Path: f})
		case p.Folder() == "":
			// spaces/ itself, or private/ or groups/: what is put there no one sees.
		default:
			own = append(own, FolderChoice{Path: f})
		}
	}
	return append(own, wiki...)
}

// pageFolders: the folders that hold pages, A–Z, for filing a note
// (hidden pages don't name theirs in sharing mode).
func (wk *Wiki) pageFolders(rq *Req) []string {
	set := map[string]bool{}
	for _, p := range wk.IterPages() {
		if wk.HiddenPage(rq, p.Slug) {
			continue
		}
		parts := strings.Split(p.Slug, "/")
		parts = parts[:len(parts)-1]
		for i := 1; i <= len(parts); i++ {
			set[strings.Join(parts[:i], "/")] = true
		}
	}
	// The folders of the user's groups are there before a page is.
	if rq != nil && !rq.Sharing {
		for _, p := range wk.SpacePlaces(rq.User) {
			set[p.Folder()] = true
		}
	}
	// spaces/ itself is no place for a page: what is put there no one sees.
	if wk.Settings().Users != nil {
		delete(set, SpacesFolder())
	}
	return SortedKeys(set)
}

// PageFromInput: the slug a page field names: a slug, /page/<slug> (an
// #anchor dropped) or the page's name.
func (wk *Wiki) PageFromInput(raw string) string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "/page/")
	raw, _, _ = strings.Cut(raw, "#")
	raw = strings.Trim(raw, "/")
	if raw != "" {
		if p := wk.SafePath(raw); p != "" && Exists(p) {
			return raw
		}
	}
	return mdtext.ToSlug(raw)
}

// CleanFolder: a folder argument as a slug prefix: "/page/tickets/",
// "tickets/" and "tickets" all become "tickets". "" means the whole wiki.
func CleanFolder(s string) string {
	s = strings.TrimSpace(s)
	if _, after, found := strings.Cut(s, "/page/"); found {
		s = after
	}
	return strings.Trim(s, "/")
}

// FmtDate: the day of t in the wiki's timezone (Zone), as YYYY-MM-DD.
func (wk *Wiki) FmtDate(t time.Time) string { return t.In(wk.Zone()).Format("2006-01-02") }
