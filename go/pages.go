// The wiki's pages as files: slugs and paths, listing,
// sharing mode, the link graph (link targets, backlinks, rewriting links on
// a rename), the task app's lists and home as pages declare them, url(),
// and what a request (Req) looks up once: its pages, tasks and lists, the
// counts kept for its user, whether it has Updates and an Inbox.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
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
// the request (server.newReq); it holds nothing of HTTP.
type Req struct {
	user       asker // who is asking (userOf): its Name "" without users
	sharing    bool
	stamp      string // taskFiles.Stamp of the user (tasksStamp)
	pinnedDone bool
	pinned     []ListInfo // the pinned lists (pinnedLists), once
	counts     *TaskCounts
	watchNews  *int       // watchCount, once
	files      []PageFile // iterPages, once
	stats      []pageStat // the same with their mtimes, once
	tasksTimes string     // tasksMtimes, once (tasksKey)
	slugs      map[string]bool
	lists      map[string]ListInfo
	open       []*Task // openTasks, once
	openRead   bool
	recent     []*Task // recentClosed, once
	recentRead bool
	tasksPlace string // the view /tasks shows (tasksPage): where its Tasks links go
	// asked: what the views ask of the request (requestFacts); nil for a
	// Req made without one (a tool's, a test's).
	asked *requestFacts
}

// pageFiles: iterPages, once per request (rq nil: listed now).
func (rq *Req) pageFiles(wk *Wiki) []PageFile {
	if rq == nil {
		return wk.iterPages()
	}
	if rq.files == nil {
		rq.files = wk.iterPages()
		if rq.files == nil {
			rq.files = []PageFile{}
		}
	}
	return rq.files
}

// openTasks: the open tasks the request's user sees, read once per request
// (rq nil: read now, shared ones only): the Tasks links' counts, the task
// places and a page's linked tasks all go by them, and reading them is
// reading and parsing the task files whole.
// recentClosed: the closed tasks of this month and the last that have news
// for the request's user (recentUpdates), read once a request.
func (rq *Req) recentClosed(wk *Wiki) []*Task {
	if rq == nil {
		return nil
	}
	if !rq.recentRead {
		rq.recent, rq.recentRead = wk.recentUpdates(rq.user), true
	}
	return rq.recent
}

func (rq *Req) openTasks(wk *Wiki) []*Task {
	if rq == nil {
		return wk.taskFiles.Open(asker{})
	}
	if !rq.openRead {
		rq.open, rq.openRead = wk.taskFiles.Open(rq.user), true
	}
	return rq.open
}

// pageStat: a page's file and its mtime when the page was listed.
type pageStat struct {
	PageFile
	Mtime time.Time
}

// pageStats: every page with its file's mtime, once per request (rq nil:
// now), so that a search's indexes look at each file once between them. A
// page whose file is gone meanwhile is left out.
func (rq *Req) pageStats(wk *Wiki) []pageStat {
	if rq != nil && rq.stats != nil {
		return rq.stats
	}
	files := rq.pageFiles(wk)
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

// slugSet: every page's slug (slugSet), once per request.
func (rq *Req) slugSet(wk *Wiki) map[string]bool {
	if rq == nil {
		return wk.slugSet()
	}
	if rq.slugs == nil {
		rq.slugs = map[string]bool{}
		for _, p := range rq.pageFiles(wk) {
			rq.slugs[p.Slug] = true
		}
	}
	return rq.slugs
}

// taskLists: taskLists for the user asking, once per request.
func (rq *Req) taskLists(wk *Wiki) map[string]ListInfo {
	if rq == nil {
		return wk.taskLists(asker{})
	}
	if rq.lists == nil {
		rq.lists = wk.taskLists(rq.user)
	}
	return rq.lists
}

// requestFacts: what the views ask of the request a Req was made from,
// without the request: what it says plainly (its host, its path), read
// when the Req is made, and what is asked when a view asks (whether a
// session holds, a cookie), by functions the web sets.
type requestFacts struct {
	host, path string                           // the request's Host and URL.Path
	signedIn   func() bool                      // it comes with a session that holds (server.isSignedIn)
	cookie     func(name string) (string, bool) // the value of its cookie name, if it has one
}

// who: the user asking, "" for none (rq nil: Zonewiki itself, which has no
// private tasks of its own).
func (rq *Req) who() asker {
	if rq == nil {
		return asker{}
	}
	return rq.user
}

// isProtected: the home page, a user's private home and a group's home, never renamed or deleted.
func (wk *Wiki) isProtected(slug string) bool {
	return slug == "index" || wk.isPrivateHome(slug) || wk.isGroupHome(slug)
}

// safePath is the page's file when it is inside the wiki and not in a
// folder iterPages skips (_assets, _tasks, .leaf, .git …: no pages there,
// so no route reads or writes a .md file there); "" otherwise.
//
// It is the file the slug names and no other, so that what a route opens
// is what placeOf judged (the slug, cleaned): nothing on the way to it is
// a symlink (a link would take a shared page's name to another user's
// page, or out of the wiki: a link is no page, as iterPages skips it), and
// the file system reads the name as it is written: no '\', which Windows
// takes for a folder's end, no name ending in '.' or ' ', which it drops,
// no ':' and none of its devices' names (pagePart), and no short 8.3 name or other case that it would find
// another folder by (the path resolved is the path asked for).
//
// Nor for a name with a control character or a backslash
// (mdtext.BadNameRune) or a double quote at its start: a line break in a
// name started a commit message's next line, where git reads trailers
// ("Assistant: Claude"), and git quotes such a name where it lists files
// (cleanPath hides it).
func (wk *Wiki) safePath(slug string) string {
	if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
		return ""
	}
	clean := path.Clean(slug)
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		if part == ".." || !pagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return ""
		}
	}
	target := filepath.Join(wk.wikiRoot(), filepath.FromSlash(clean+".md"))
	if resolvePath(target) != target {
		return ""
	}
	// A link that leads nowhere resolves to itself: a write would go through it.
	if st, err := os.Lstat(target); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return ""
	}
	return target
}

// pagePart: name can be a folder's or a page's in a slug: the file system
// reads it as written (safePath), on every system a wiki's files may be
// copied or cloned to. So no ':' either, which on Windows names a stream
// inside another file (git can't check such a file out there).
func pagePart(name string) bool {
	return plainPart(name) && !strings.ContainsRune(name, ':')
}

// nameRefused says why pagePart refuses a part of slug that a person may
// well have typed (a ':' or a device's name), ok false when it is none of
// those: what a page's routes and an assistant's tools answer in place of a
// bare "Bad Request". It speaks only of the name asked for.
func nameRefused(slug string) (why said, ok bool) {
	for _, part := range strings.Split(slug, "/") {
		switch {
		case deviceName(part):
			return msgPageNameDevice.with(part), true
		case strings.ContainsRune(part, ':'):
			return msgPageNameColon.with(part), true
		}
	}
	return why, false
}

// plainPart: name is a file's or folder's own on every system: no '\\', no
// end in '.' or ' ' (which Windows drops), and not one of Windows' devices
// (deviceName). An upload's name is held to this (uploadNamed), a page's to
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
// the start, but a test may set another), which safePath finds pages in;
// kept in wikiRoots.
func (wk *Wiki) wikiRoot() string {
	wk.wikiRoots.Lock()
	defer wk.wikiRoots.Unlock()
	if wk.wikiRoots.data != wk.cfg.Data || wk.wikiRoots.root == "" {
		wk.wikiRoots.data, wk.wikiRoots.root = wk.cfg.Data, resolvePath(wk.cfg.Data)
	}
	return wk.wikiRoots.root
}

// relInside: p relative to root, ok false when p is outside root.
func relInside(root, p string) (string, bool) {
	rel, err := filepath.Rel(root, p)
	// ".." and what starts with "../", with the system's separator (Rel
	// gives "..\\x" on Windows, which a test for "../" let through).
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// resolvePath: p cleaned, its symlinks followed as far as the path exists.
func resolvePath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir, base := filepath.Split(p)
	if dir == "" || filepath.Clean(dir) == p {
		return p
	}
	return filepath.Join(resolvePath(filepath.Clean(dir)), base)
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// readText: a file's text, its line ends as "\n".
func readText(p string) (string, error) {
	b, err := os.ReadFile(p)
	return newlines(string(b)), err
}

// newlines: "\r\n" and "\r" as "\n" (in files and git's output), so a page
// saved on Windows reads the same.
func newlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// writeText writes a page (its folders made), atomically (atomicfile.Write):
// the search, the semantic index's worker and git never read half a page.
func writeText(p, text string) error { return atomicfile.Write(p, text) }

// currentText is the page's text, nil when the file isn't there.
func currentText(path string) (*string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := newlines(string(b))
	return &s, nil
}

// PageFile is a page's file and slug.
type PageFile struct{ Path, Slug string }

// iterPages lists every page, skipping _* folders (assets, the tasks) and
// hidden ones (.zone, .git), which it doesn't walk into, and what safePath
// opens no page by: a symlink (to a file or a folder; whoever reads the
// list reads its files), a name the file system wouldn't read as written.
func (wk *Wiki) iterPages() []PageFile {
	wk.pageWalks.Add(1)
	var out []PageFile
	root := wk.cfg.Data
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p != root && d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), "_") || strings.HasPrefix(d.Name(), ".") || !pagePart(d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".md") && pagePart(strings.TrimSuffix(d.Name(), ".md")) {
			rel, _ := filepath.Rel(root, p)
			out = append(out, PageFile{p, strings.TrimSuffix(filepath.ToSlash(rel), ".md")})
		}
		return nil
	})
	return out
}

func (wk *Wiki) sortedPages() []PageFile { return sortPages(wk.iterPages()) }

// sortPages sorts pages by slug, in place.
func sortPages(pages []PageFile) []PageFile {
	sort.Slice(pages, func(i, j int) bool { return pages[i].Slug < pages[j].Slug })
	return pages
}

func (wk *Wiki) allSlugs() []string {
	var out []string
	for _, p := range wk.sortedPages() {
		out = append(out, p.Slug)
	}
	return out
}

// sameNamePages: the pages rq's user sees (and sharing mode shows) whose
// last part is slug's, slug itself aside: what a link to the missing page
// slug may have meant ([[foo]] for journal/foo, [[old/foo]] for new/foo).
// Links are paths from the root and never resolve by a name alone, so this
// only helps to fix one (the editor's Did you mean). At most limit, by slug.
func (wk *Wiki) sameNamePages(rq *Req, slug string, limit int) []string {
	name := path.Base(slug)
	var out []string
	for _, p := range rq.pageFiles(wk) {
		if p.Slug != slug && path.Base(p.Slug) == name && !wk.hiddenPage(rq, p.Slug) {
			out = append(out, p.Slug)
		}
	}
	sort.Strings(out)
	return out[:min(limit, len(out))]
}

func (wk *Wiki) slugSet() map[string]bool {
	out := map[string]bool{}
	for _, p := range wk.iterPages() {
		out[p.Slug] = true
	}
	return out
}

// Quicknote is a note in the list.
type Quicknote struct {
	Slug, Title, Date string
	ts                time.Time
}

// listQuicknote: every note, newest first (in sharing mode without
// those not for sharing): the wiki's top level, or with users only the top
// of the user's private folder (inQuicknote).
func (wk *Wiki) listQuicknote(rq *Req) []Quicknote {
	folders := []string{""}
	if own := wk.privateFolder(rq.user); own != "" {
		folders = []string{own}
	}
	var notes []Quicknote
	for _, folder := range folders {
		prefix := ""
		if folder != "" {
			prefix = folder + "/"
		}
		entries, _ := os.ReadDir(filepath.Join(wk.cfg.Data, filepath.FromSlash(folder)))
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".md") || e.Type()&fs.ModeSymlink != 0 {
				continue // a link is no note, as it is no page (safePath)
			}
			slug := prefix + strings.TrimSuffix(name, ".md")
			m := quicknoteRE.FindStringSubmatch(slug)
			if m == nil || !wk.inQuicknote(rq.user, slug) || wk.hiddenPage(rq, slug) {
				continue
			}
			ts, err := time.ParseInLocation("2006-01-02_15-04-05", m[1], wk.zone())
			if err != nil {
				continue
			}
			title, _ := wk.pageMeta(filepath.Join(wk.cfg.Data, filepath.FromSlash(slug)+".md"), slug)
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

// isNoshare: a page the noshare setting names: in a noshare folder, or with a
// noshare tag in its frontmatter.
func (wk *Wiki) isNoshare(slug string) bool {
	low := strings.ToLower(slug)
	s := wk.settings()
	for _, f := range s.NoshareFolder {
		if strings.HasPrefix(low, f) || low == f[:len(f)-1] {
			return true
		}
	}
	if len(s.NoshareTags) == 0 {
		return false
	}
	p := wk.safePath(slug)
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
	if text, err := readText(p); err == nil {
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

// hiddenPage: a page to leave out of this response: another user's private
// page (canSee), or sharing mode is on and the page is not for sharing.
func (wk *Wiki) hiddenPage(rq *Req, slug string) bool {
	return rq != nil && (!wk.canSee(rq.user, slug) || rq.sharing && wk.isNoshare(slug))
}

// pageTaskRefs: the ids of the tasks a page refers to with [[task:…]],
// those user sees.
func (wk *Wiki) pageTaskRefs(user asker, content string) map[string]bool {
	masked, _ := mdtext.MaskCode(content)
	var refs []string
	for _, m := range taskRefRE.FindAllStringSubmatch(masked, -1) {
		refs = append(refs, strings.ToLower(m[1]))
	}
	out := map[string]bool{}
	for _, t := range wk.resolveTaskRefs(user, refs) {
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
// kept as written.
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

// pageLinkTargets: every slug a page links to (wikilinks, markdown links),
// not in code or math, which show them as text (mdtext.MaskCode).
func pageLinkTargets(content, slug string) map[string]bool {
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
	// their titles in place (visitorSkips).
	taskRefs bool
}

// pageTasksEmbeds: the params of each [[tasks: …]] on a page, outside code.
func pageTasksEmbeds(content string) []TasksParams {
	masked, _ := mdtext.MaskCode(content)
	var out []TasksParams
	for i, m := range tasksRE.FindAllStringSubmatch(masked, -1) {
		p := parseTasksParams(embedArgs(m))
		p.src = &embedSrc{i, embedArgs(m)}
		out = append(out, p)
	}
	return out
}

// TaskList is an embed that names a list ([[tasks: list=<name>]]): the
// name as written (cleaned) and the embed's params.
type TaskList struct {
	Name   string
	Params TasksParams
}

// embedsLists: those of a page's embeds that name a list.
func embedsLists(embeds []TasksParams) []TaskList {
	var out []TaskList
	for _, p := range embeds {
		if name := cleanList(p.Get("list")); name != "" {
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
	content := newlines(strings.ToValidUTF8(string(b), "�"))
	// A clone: the title is a piece of content, and would keep the whole file in memory.
	entry := pageMetaEntry{st.ModTime(), strings.Clone(mdtext.PageTitle(content, slug)), pageLinkTargets(content, slug), pageTasksEmbeds(content),
		taskRefRE.MatchString(content)}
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
	if since := wk.now().Sub(wk.metaPruned); since >= 0 && since < time.Minute { // not if the clock went back
		return
	}
	wk.metaPruned = wk.now()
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

// pageMeta: a page's title and outgoing link targets, cached by mtime.
func (wk *Wiki) pageMeta(p, slug string) (string, map[string]bool) {
	e := wk.pageMetaEntryOf(p, slug)
	return e.title, e.targets
}

// listPages: the pages with an embed of the list the request's user names
// ref that the request may show, A–Z by title (the Backlinks of
// /tasks?list=).
func (rq *Req) listPages(wk *Wiki, ref string) []PageRef {
	lists := rq.taskLists(wk)
	list, ok := resolveList(ref, lists)
	var out []PageRef
	for _, p := range rq.pageFiles(wk) {
		if !ok || wk.hiddenPage(rq, p.Slug) {
			continue
		}
		e := wk.pageMetaEntryOf(p.Path, p.Slug)
		for _, l := range embedsLists(e.embeds) {
			if shown, ok := wk.listOnPage(l.Name, p.Slug, rq.who(), lists); ok && shown.Ref == list.Ref {
				out = append(out, PageRef{p.Slug, e.title})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

// pinnedLists: the user's pinned lists (pinnedLists), once per request.
func (rq *Req) pinnedLists(wk *Wiki) []ListInfo {
	if rq == nil {
		return wk.pinnedLists(asker{}, wk.taskLists(asker{}))
	}
	if !rq.pinnedDone {
		rq.pinned, rq.pinnedDone = wk.pinnedLists(rq.user, rq.taskLists(wk)), true
	}
	return rq.pinned
}

// keptCounts: the counts of the place key for the request's user, counted
// by count when what was kept is no longer true.
func (rq *Req) keptCounts(wk *Wiki, key string, count func() TaskCounts) TaskCounts {
	user := rq.who()
	// The stamp before the count: a write between the two gives counts kept
	// under a stamp that is no longer the files', which are then counted anew.
	stamp, day, set := rq.tasksStamp(wk)+itoa(int(wk.seenVersion(user.Name))), isoDay(wk.today()), wk.settings()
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

// tasksStamp: taskFiles.Stamp of the request's user, looked up once a
// request.
func (rq *Req) tasksStamp(wk *Wiki) string {
	if rq == nil {
		return wk.taskFiles.Stamp(asker{})
	}
	if rq.stamp == "" {
		rq.stamp = wk.taskFiles.Stamp(rq.user) + "."
	}
	return rq.stamp
}

// hasUpdates: the request's user has Updates to show (hasUpdates): not in
// sharing mode, where what others wrote to them isn't shown.
func (rq *Req) hasUpdates(wk *Wiki) bool {
	return wk.hasUpdates(rq.who()) && !(rq != nil && rq.sharing)
}

// listHidden: in sharing mode a list that is not for sharing shows nowhere
// in the switcher.
func (rq *Req) listHidden(l ListInfo) bool { return rq != nil && rq.sharing && l.NoShare }

// hasInbox: the user has an Inbox to show: anyone without users; with users
// who may write tasks (a viewer makes none), and not in sharing mode, where
// what is private isn't shown.
func (rq *Req) hasInbox(wk *Wiki) bool {
	user := rq.who()
	if user.Name == visitor {
		return false
	}
	if wk.inboxOwner(user).Shared() {
		return true
	}
	return wk.mayWriteTasksAt(user, wk.ownerPlace(wk.inboxOwner(user))) == nil && !(rq != nil && rq.sharing)
}

// placeHref: where a view of the list switcher is, if the user sees it now
// ("" if not: a list deleted or no longer theirs to see, one left out in
// sharing mode, the Inbox where they have none).
func (rq *Req) placeHref(wk *Wiki, place string) string {
	switch place {
	case "mine":
		return mineHref
	case "all":
		return "/tasks"
	case inboxRef:
		if rq.hasInbox(wk) {
			return listHref(inboxRef)
		}
		return ""
	}
	if ref, ok := strings.CutPrefix(place, "list:"); ok {
		if l, ok := resolveList(ref, rq.taskLists(wk)); ok && l.Ref == ref && !rq.listHidden(l) {
			return listHref(l.Ref)
		}
	}
	return ""
}

// signedIn: the request rq was made from comes with a session that holds,
// asked now (isSignedIn); false for a Req made without a request.
func (rq *Req) signedIn() bool {
	if rq.asked == nil {
		return false
	}
	return rq.asked.signedIn()
}

// allBacklinkCounts: how many pages link to each slug, of those the
// request may see (rq nil: all).
func (wk *Wiki) allBacklinkCounts(rq *Req) map[string]int {
	counts := map[string]int{}
	for _, p := range rq.pageFiles(wk) {
		if wk.hiddenPage(rq, p.Slug) {
			continue
		}
		_, targets := wk.pageMeta(p.Path, p.Slug)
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

// findBacklinks: the pages with a link to slug, A–Z by title.
func (wk *Wiki) findBacklinks(slug string) []PageRef { return wk.findBacklinksIn(wk.iterPages(), slug) }

// findBacklinksIn: findBacklinks among pages.
func (wk *Wiki) findBacklinksIn(pages []PageFile, slug string) []PageRef {
	var out []PageRef
	for _, p := range pages {
		if p.Slug == slug {
			continue
		}
		title, targets := wk.pageMeta(p.Path, p.Slug)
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

// mdLinkMisses: the markdown links in content (code aside) that lead to no
// page: each link as written → the slug it resolves to. External links,
// anchors, folders (a trailing /), files (another extension) and Zonewiki's own
// _folders and views are not checked.
func mdLinkMisses(content, slug string, slugs map[string]bool) map[string]string {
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

// rewritePageLinks points every link to oldSlug in text at newSlug. With a
// section (a heading's text), links without an #anchor of their own point
// at that heading of newSlug (a note appended to a page is that
// section now). Wikilinks and markdown links (relative, .md, /page/) keep
// their style, anchor and title; relative hrefs are recomputed from
// source's folder. Code is left alone. A wikilink that names its page
// keeps its words where not every reader of source sees newSlug
// (keepWords).
func (wk *Wiki) rewritePageLinks(text, oldSlug, newSlug, source, section string) string {
	return wk.rewriteLinksSeenBy(text, oldSlug, newSlug, source, section, wk.placeOf(source))
}

// rewriteLinksSeenBy: rewritePageLinks for a text that those who see
// readers' place read, which needn't be source's: a task's (taskReaders).
func (wk *Wiki) rewriteLinksSeenBy(text, oldSlug, newSlug, source, section string, readers place) string {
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

// updateReferences rewrites links to oldSlug in every page and task
// after a rename (to a section of newSlug: rewritePageLinks); returns the
// files it changed, for the rename's commit, and what failed (linkErrors).
func (wk *Wiki) updateReferences(oldSlug, newSlug, section string) ([]string, error) {
	var modified []string
	var errs []error
	for _, p := range wk.iterPages() {
		content, err := readText(p.Path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if n := wk.rewritePageLinks(content, oldSlug, newSlug, p.Slug, section); n != content {
			if err := writeText(p.Path, n); err != nil {
				errs = append(errs, err)
			} else {
				modified = append(modified, p.Path)
			}
		}
	}
	changed, err := wk.renamePageRefs(func(owner Owner, text string) string {
		return wk.rewriteLinksSeenBy(text, oldSlug, newSlug, "", section, wk.taskReaders(owner))
	})
	return append(modified, changed...), linkErrors(append(errs, err))
}

// keepWords: l, a wikilink m re-pointed, with the words m showed as its
// label when it has none and not everyone who sees readers' place (where
// the link is written) sees its new page: to them a link to a page they
// don't see is plain text (wikilinker), which would otherwise be its new
// path, a page's name in a place they don't see (a page moved into a
// group's folder, or renamed there).
func (wk *Wiki) keepWords(l wikilink, m string, readers place) wikilink {
	if l.hasLabel || readers.within(wk, wk.placeOf(l.page)) {
		return l
	}
	_, _, words := mdtext.SplitWikilink(m[2 : len(m)-2])
	l.label, l.hasLabel = words, true
	return l
}

// taskReaders: the place of those who see the tasks of owner's files: a
// user's private ones, a group's, or the shared ones (everyone's)
// (ownerPlace).
func (wk *Wiki) taskReaders(owner Owner) place { return wk.ownerPlace(owner) }

// linkErrors: what failed while links were re-pointed (nil: nothing), as
// linksLeft: the move itself is done and committed with the links that
// were, the others still point at the old name.
func linkErrors(errs []error) error {
	if err := errors.Join(errs...); err != nil {
		return &linksLeft{err}
	}
	return nil
}

// linksLeft: a move is done, but not every link to it could be re-pointed
// (a page that can't be read or written). Not a failure: the routes go on
// as after a move (it is logged), the MCP tools say so (partly). What it
// says names no file: the page that kept its link may be one its reader
// doesn't see (another user's private page), so which it is, and why, is
// for Zonewiki's log alone (errDetail).
type linksLeft struct{ err error }

func (e *linksLeft) Error() string {
	return "not every link to it could be re-pointed (check_links finds them)"
}

func (e *linksLeft) Unwrap() error { return e.err }

// errDetail: err as the log says it: links left with what failed and
// where, anything else as it says itself.
func errDetail(err error) string {
	if l := (*linksLeft)(nil); errors.As(err, &l) {
		return l.Error() + ": " + l.err.Error()
	}
	return err.Error()
}

// partly: err without the links a move left (logged, and said in note);
// the error it is otherwise.
func partly(err error) (note string, _ error) {
	var l *linksLeft
	if errors.As(err, &l) {
		logf("%s", errDetail(l))
		return "\nNote: " + l.Error() + ".", nil
	}
	return "", err
}

// notYoursFolder: what is said of a folder a page can't go to because its
// place isn't the user's: another user's folder, or a group's they aren't in
// (which says nothing of whether there is such a group).
func (wk *Wiki) notYoursFolder(slug string) said {
	if inGroupsFolder(strings.ToLower(path.Clean(slug))) && wk.settings().Users != nil {
		return msgFolderGroupNotYours.with()
	}
	return msgFolderUserNotYours.with()
}

// moveSure: what the door has asked already, of a move that changes who
// sees a page (docs/spec/users.md, Who may move a page to other readers):
// wider, that more people will see it; narrower, that some no longer will.
// A door that hasn't asked gets the question back (askError) and asks.
type moveSure struct{ wider, narrower bool }

// sure: nothing is left to ask (what Zonewiki itself moves, and an assistant's
// move to more people, which its user asked for).
var sure = moveSure{wider: true, narrower: true}

// narrowedBy, widenedBy: of the moves (old → new slug), the old slugs of the
// pages that would be seen by fewer people (place.within: someone who sees
// the page now wouldn't: a shared page into a private or a group's folder,
// a group's page into a private folder or another group's that doesn't
// include its own), and of those that would be seen by more, A–Z.
func (wk *Wiki) narrowedBy(moves map[string]string) []string {
	var out []string
	for _, o := range sortedKeys(moves) {
		if !wk.placeOf(o).within(wk, wk.placeOf(moves[o])) {
			out = append(out, o)
		}
	}
	return out
}

func (wk *Wiki) widenedBy(moves map[string]string) []string {
	var out []string
	for _, o := range sortedKeys(moves) {
		if from, to := wk.placeOf(o), wk.placeOf(moves[o]); from != to && from.within(wk, to) {
			out = append(out, o)
		}
	}
	return out
}

// checkReaders: the moves (old → new slug) as far as they change who sees
// the pages, for user. **To more people: whoever may write, asked first. To
// fewer: an admin, or whoever shared the page while nobody else changed it
// (mayNarrow), asked first; anyone else is refused.** One rule for a
// rename, a folder's move, Share…, a note's move and an assistant's
// rename_page; what the door asked already is in sure.
func (wk *Wiki) checkReaders(user asker, moves map[string]string, sure moveSure) error {
	if narrow := wk.narrowedBy(moves); len(narrow) > 0 {
		for _, o := range narrow {
			if !wk.mayNarrow(user, o, moves[o]) {
				return refuseSaid(refusedInvalid, wk.narrowRefused(narrow, moves))
			}
		}
		if !sure.narrower {
			return &askError{wk.narrowAsk(narrow, moves)}
		}
	}
	if wide := wk.widenedBy(moves); len(wide) > 0 && !sure.wider {
		return &askError{wk.widenAsk(wide, moves)}
	}
	return nil
}

// mayNarrow: user may move the page old to newSlug, where fewer people see
// it: an admin, who moves it only where they may write themselves
// (checkTarget: a group they are in, their own folder); or whoever put it
// where it is, while nobody else has changed it since (tookBack). In a
// wiki without an admin (from before roles) only the latter: nobody stood
// for the others there before either.
func (wk *Wiki) mayNarrow(user asker, old, newSlug string) bool {
	return wk.settings().isAdmin(user.Name) || wk.tookBack(user, old, newSlug)
}

// tookBackFirst: how many of a page's commits tookBack reads first; only
// when those are all the user's, and none of them moved the page, does it
// read the rest.
const tookBackFirst = 50

// tookBack: the page old is user's to take back to newSlug: every commit of
// it since it came to where it is (the move that shared it, or its first
// commit) is theirs, nothing of anyone else's is in it uncommitted, and
// newSlug's place is the one it came from or wider: the mistake of a
// minute ago is undone, and nobody's work is taken from them. The commits
// are read back to that move or that first commit, however many there are:
// a stretch of the user's own commits, however long, proves nothing about
// those before it (fifty edits of their own would make anyone's page theirs).
func (wk *Wiki) tookBack(user asker, old, newSlug string) bool {
	path := wk.safePath(old)
	if path == "" || !wk.cfg.GitEnabled {
		return false
	}
	draft := wk.draftAuthor(path)
	if draft != "" && draft != user.Name {
		return false
	}
	entries := wk.gitLog(path, tookBackFirst)
	if len(entries) == 0 {
		return draft == user.Name // not in git yet: theirs if they are who wrote it
	}
	if len(entries) == tookBackFirst {
		if ours, decided := wk.tookBackFrom(user, entries, newSlug); decided {
			return ours
		}
		entries = wk.gitLog(path, 0) // all theirs so far: the rest decides
	}
	ours, _ := wk.tookBackFrom(user, entries, newSlug)
	return ours
}

// tookBackFrom: tookBack's answer from a page's commits, newest first, as
// far as they go: decided false when one isn't user's or the move here
// isn't one to take back to newSlug, true for that move; undecided when
// every commit is user's and none moved the page, which is theirs only if
// these are all its commits (made here by them, and theirs alone since).
func (wk *Wiki) tookBackFrom(user asker, entries []GitEntry, newSlug string) (ours, decided bool) {
	for i, e := range entries {
		if e.Author != user.Name {
			return false, true
		}
		if i+1 < len(entries) && entries[i+1].Path != e.Path {
			// This commit moved it here, from there.
			return wk.placeOf(strings.TrimSuffix(entries[i+1].Path, ".md")).within(wk, wk.placeOf(newSlug)), true
		}
	}
	return true, false
}

// namesOr: names in a row, the first most of them and how many more
// ("anna, bo and 12 others"), the value of a text's %s: the names alone
// are no words of any language and stay a nameList, the more a text of the
// catalog. No names are none ("").
func namesOr(names []string, most int) fmt.Stringer {
	if len(names) > most {
		return msgNamesAndOthers.with(strings.Join(names[:most], ", "), len(names)-most)
	}
	return nameList(strings.Join(names, ", "))
}

// nameList: names in a row (anna, bo), or a single name, as the value of a
// text's %s where another value of the same %s is a said: what names say
// is themselves, in any language.
type nameList string

func (n nameList) String() string { return string(n) }

// narrowAsk, widenAsk, narrowRefused: what a move to other readers says
// before it is made, and what it says to who may not make it.
func (wk *Wiki) narrowAsk(narrow []string, moves map[string]string) said {
	o := narrow[0]
	from, to := wk.placeOf(o), wk.placeOf(moves[o])
	what := msgQuoted.with(o)
	if len(narrow) > 1 {
		what = msgMovePages.with(len(narrow), o)
	}
	lost := wk.losers(from, to)
	if len(lost) == 0 {
		// Nobody loses it today (the same people see both places), but who comes later will.
		return msgMoveNarrowAskNobody.with(what, wk.placeWho(to), wk.placeWho(from))
	}
	return msgMoveNarrowAsk.with(namesOr(lost, 3), what, wk.placeWho(to))
}

func (wk *Wiki) widenAsk(wide []string, moves map[string]string) said {
	o := wide[0]
	what := msgQuoted.with(o)
	if len(wide) > 1 {
		what = msgMovePages.with(len(wide), o)
	}
	return msgMoveWidenAsk.with(what, wk.placeWho(wk.placeOf(moves[o])), wk.placeWho(wk.placeOf(o)))
}

func (wk *Wiki) narrowRefused(narrow []string, moves map[string]string) said {
	o := narrow[0]
	from, to := wk.placeOf(o), wk.placeOf(moves[o])
	what := msgMoveNarrowerOne.with(moves[o], o)
	if len(narrow) > 1 {
		what = msgMoveNarrowerMany.with(len(narrow), o)
	}
	if lost := wk.losers(from, to); len(lost) > 0 {
		return msgMoveNarrowRefusedLosers.with(what, namesOr(lost, 3))
	}
	return msgMoveNarrowRefused.with(what)
}

// rebaseLinks re-points the links in text, written by page source, for a
// page now at newSource and for pages that moved (moves: old → new slug).
// Every relative link still reaches the same page or file from where the
// page is now; wikilinks name pages, so only their targets change.
func (wk *Wiki) rebaseLinks(text, source, newSource string, moves map[string]string) string {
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
		return wk.keepWords(l, m, wk.placeOf(newSource)).String()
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
		return m.prefix + relHref(newTarget, sourceDir, isMd) + m.rest
	})
	return mdtext.UnmaskCode(text, stash)
}

// rewriteMovedLinks: after the pages in moves are at their new paths, point
// the links to them at the new slugs (pages and tasks) and re-base the
// moved pages' own links. Returns the files that changed, and what failed
// (linkErrors): a file that can't be written doesn't stop the others.
func (wk *Wiki) rewriteMovedLinks(moves map[string]string) ([]string, error) {
	inverse := map[string]string{}
	for o, n := range moves {
		inverse[n] = o
	}
	var modified []string
	var errs []error
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			modified = append(modified, p)
		}
	}
	for _, p := range wk.iterPages() {
		source := p.Slug
		if o, ok := inverse[p.Slug]; ok {
			source = o
		}
		content, err := readText(p.Path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if n := wk.rebaseLinks(content, source, p.Slug, moves); n != content {
			if err := writeText(p.Path, n); err != nil {
				errs = append(errs, err)
			} else {
				add(p.Path)
			}
		}
	}
	changed, err := wk.renamePageRefs(func(owner Owner, text string) string {
		for _, o := range sortedKeys(moves) {
			text = wk.rewriteLinksSeenBy(text, o, moves[o], "", "", wk.taskReaders(owner))
		}
		return text
	})
	for _, c := range changed {
		add(c)
	}
	return modified, linkErrors(append(errs, err))
}

// folderChoice: a folder as a field suggests it: its path, and for the
// user's private folder and their groups' the place's name ("👥 dev").
type folderChoice struct{ Path, Label string }

// folderChoices: pageFolders, with the user's own places first and named:
// their private folder and the folders of their groups, then what is in
// them, then the wiki's folders, each A–Z. What is typed and saved is the
// path all the same.
func (wk *Wiki) folderChoices(rq *Req) []folderChoice {
	var own, wiki []folderChoice
	for _, f := range wk.pageFolders(rq) {
		p := wk.placeOf(f + "/x")
		switch {
		case f == p.folder() && (p.own(wk, rq.who()) || p.forMembers()):
			own = append(own, folderChoice{f, folderLabel(p, f)})
		case p.shared():
			wiki = append(wiki, folderChoice{Path: f})
		case p.folder() == "":
			// private/ or groups/ itself: what is put there no one sees.
		default:
			own = append(own, folderChoice{Path: f})
		}
	}
	return append(own, wiki...)
}

// pageFolders: the folders that hold pages, A–Z, for filing a note
// (hidden pages don't name theirs in sharing mode).
func (wk *Wiki) pageFolders(rq *Req) []string {
	set := map[string]bool{}
	for _, p := range wk.iterPages() {
		if wk.hiddenPage(rq, p.Slug) {
			continue
		}
		parts := strings.Split(p.Slug, "/")
		parts = parts[:len(parts)-1]
		for i := 1; i <= len(parts); i++ {
			set[strings.Join(parts[:i], "/")] = true
		}
	}
	// The folders of the user's groups are there before a page is.
	if rq != nil && !rq.sharing {
		for _, p := range wk.groupPlaces(rq.user) {
			set[p.folder()] = true
		}
	}
	// groups/ itself is no place for a page: what is put there no one sees.
	if wk.settings().Users != nil {
		delete(set, groupsFolder())
	}
	return sortedKeys(set)
}

// pageFromInput: the slug a page field names: a slug, /page/<slug> (an
// #anchor dropped) or the page's name.
func (wk *Wiki) pageFromInput(raw string) string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "/page/")
	raw, _, _ = strings.Cut(raw, "#")
	raw = strings.Trim(raw, "/")
	if raw != "" {
		if p := wk.safePath(raw); p != "" && exists(p) {
			return raw
		}
	}
	return mdtext.ToSlug(raw)
}

// cleanFolder: a folder argument as a slug prefix: "/page/tickets/",
// "tickets/" and "tickets" all become "tickets". "" means the whole wiki.
func cleanFolder(s string) string {
	s = strings.TrimSpace(s)
	if _, after, found := strings.Cut(s, "/page/"); found {
		s = after
	}
	return strings.Trim(s, "/")
}

func (wk *Wiki) fmtDate(t time.Time) string { return t.In(wk.zone()).Format("2006-01-02") }
