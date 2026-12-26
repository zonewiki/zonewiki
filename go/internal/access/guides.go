// What a guide is: the wiki's guide (the page wiki-guide), a folder's
// AGENTS.md or CLAUDE.md, and the files they pull in with a line
// "@other.md". Who may change one is guidepages.go's (GuidePage); what the
// assistants read of them, and the check before a write, mcpguides.go's.

package access

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// GuideSlug: the user's guide for keeping this wiki, a page like any other.
// Its text is part of the instructions a client gets when it connects.
// Open to the doors: a constant: the page an assistant's instructions are
// read from.
//
//zone:door
const GuideSlug = "wiki-guide"

// GuideFiles: the names of a folder's guide, lowercase (AGENTS.md and
// CLAUDE.md in any case): written by who writes a guide where it is
// (GuideRefused), and what read_guides hands out.
var GuideFiles = map[string]bool{"agents.md": true, "claude.md": true}

// A line "@other.md" in a guide stands for that file's text (Claude Code's
// import), relative to the guide's folder, nested this deep at most.
// Open to the doors: an assistant's guide is put together by the lines this
// matches; it is matched with, never changed.
//
//zone:door
var ImportRE = regexp.MustCompile(`^@(` + mdtext.NonSpaceClass + `+\.md)$`)

// ImportDepth: how deep the files a guide imports (ImportRE) may import
// again, so that two that import each other end.
const ImportDepth = 3

// WikiGuidePulls: the pages the wiki's guide pulls in (a line "@other.md"
// in wiki-guide, the AGENTS.md or CLAUDE.md at the top, or a page they
// pull in, ImportDepth deep), by their paths from the wiki without .md, as
// spelled once links are followed: those in the main space's folder alone
// (InMainFolder), as a guide pulls in only pages of its own place, and a
// page it pulls in is the guide's place then (PlaceOf). Looked up at most
// once a second, and anew after a write of a guide or of a page a guide
// pulls in (ForgetGuideReadings); the one reading of them, which PlaceOf,
// the write check (guidePage) and what an assistant is given of the
// wiki's guide (WikiGuideReading) all ask.
func (ac *Access) WikiGuidePulls() map[string]bool { return ac.WikiGuideReading().slugs }

// keptReading: a reading of what guides pull in, kept for a second, a
// failed one too, or until it is forgotten; its own lock.
type keptReading struct {
	mu      sync.Mutex
	at      time.Time // when it was read; zero: never, or forgotten
	reading GuideReading
}

// get: the reading kept, or where it is older than a second or forgotten
// what read gives, handed the last one, under the lock.
func (k *keptReading) get(read func(last GuideReading) GuideReading) GuideReading {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.at.IsZero() || time.Since(k.at) >= time.Second {
		k.reading = read(k.reading)
		k.at = time.Now()
	}
	return k.reading
}

// last: the last reading, however old, forgotten or not.
func (k *keptReading) last() GuideReading {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.reading
}

// forget: the next get reads anew; last still gives the reading.
func (k *keptReading) forget() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.at = time.Time{}
}

// ForgetGuideReadings: the readings of what the guides pull in, the
// wiki's (wikiPulls) and the spaces' (spacePulls), read anew at their next
// ask where one of the files written (paths, absolute, resolved) is a
// guide's or one a guide pulls in: so the write check and what an
// assistant is given of the guides change together, at once.
func (ac *Access) ForgetGuideReadings(paths []string) {
	root := guideRootOf(ac.WikiRoot())
	wikiReading, spacesReading := ac.wikiPulls.last(), ac.spacePulls.last()
	for _, p := range paths {
		name := filepath.Base(p)
		if GuideFiles[strings.ToLower(name)] || filepath.Dir(p) == root && GuideAtTop(name) ||
			wikiReading.Counts(p) || spacesReading.Counts(p) {
			ac.wikiPulls.forget()
			ac.spacePulls.forget()
			return
		}
	}
}

// GuideReading: one reading of what guides pull in (PullsNearestFirst):
// from which files, what each pulls in, at which step. What the write
// check counts as the guides' (WikiGuideReading, SpaceGuidesReading) and what
// an assistant is given of them (mcpguides.go's guideText), so the two
// are the same pages.
// Open to the doors: the type of a reading of guides, as a door is handed
// it.
//
//zone:door
type GuideReading struct {
	starts map[string]bool
	steps  map[string]int
	pulls  func(from, target string) bool
	// slugs: the pages the wiki's guide pulls in, by their paths from the
	// wiki without .md, as PlaceOf asks them; nil in the spaces' reading.
	slugs map[string]bool
	// unlisted, failedIn: the reading may have missed what a guide pulls
	// in: where the guides' listing failed, every place's (unlisted, its
	// error); where a file a guide pulls in couldn't be read, its place's
	// (failedIn; a guide pulls in only pages of its own). Fewer pulls are
	// fewer readers, but fewer guarded pages: a write it could be about is
	// refused (writesUnread).
	// A folder the listing couldn't go into is its place's (failedIn)
	// and that of every place below it (unlistedIn, lower case: a
	// user's folder holds their private spaces'), and so is a part of the
	// wiki that couldn't be listed (keepListing); a page it skipped (no
	// regular file) is no guide anyone is given, and none of these.
	unlisted   error
	failedIn   map[place.Place]bool
	unlistedIn []string
	// missed: what the guides' listing left out and why, and why it was
	// made part by part (keepListing, keep), for the log; "" where the
	// whole wiki was listed.
	missed string
}

// unread: the reading may have missed what a guide of p pulls in.
func (r GuideReading) unread(p place.Place) bool {
	folder, ok := p.Folder()
	below := func(f string) bool { return ok && strings.HasPrefix(folder+"/", f+"/") }
	return r.unlisted != nil || r.failedIn[p] || slices.ContainsFunc(r.unlistedIn, below)
}

// unreadAny: the reading may have missed what some guide pulls in.
func (r GuideReading) unreadAny() bool {
	return r.unlisted != nil || len(r.failedIn) > 0 || len(r.unlistedIn) > 0
}

// Reads: the lines of file (absolute, resolved) are read for what they
// pull in: a start's, and a file's pulled in before the last step.
// Open to the doors: it says which files' lines a guide's text follows, as
// the write check does.
//
//zone:door
func (r GuideReading) Reads(file string) bool {
	step, ok := r.steps[file]
	return r.starts[file] || ok && step < ImportDepth
}

// Counts: target (absolute, resolved) is pulled in, one of the guides'
// pages as the check counts them: what an assistant is given in a guide's
// place (guideText) is only that.
// Open to the doors: it keeps a guide's text to the pages the write check
// counts.
//
//zone:door
func (r GuideReading) Counts(target string) bool {
	_, ok := r.steps[target]
	return ok
}

// Pulls: a line of from (one Reads reads) that names target
// (PullTarget) pulls it in, as the check counts it.
// Open to the doors: it keeps a guide's text to the lines the write check
// follows.
//
//zone:door
func (r GuideReading) Pulls(from, target string) bool { return r.pulls(from, target) }

// WikiGuideReading: how the wiki's guide is read (GuideReading): from its
// files at the top all at once, pulling in pages of the main space's
// folder; what the check counts as its, kept a second (wikiPulls).
// Open to the doors: an assistant is given of the wiki's guide what this
// counts, no more.
//
//zone:door
func (ac *Access) WikiGuideReading() GuideReading {
	return ac.wikiPulls.get(func(GuideReading) GuideReading { return ac.wikiGuideReading(nil) })
}

// wikiGuideReading: WikiGuideReading read now, not kept, as it would be
// with the files of over (each by its path as SafePath gives it) holding
// the text over gives (nil: not there), what a write would make of it
// (GuidePullsRefused): its files at the top of the main space's folder (guideRootOf),
// its pulls inside that folder (guidePullable). The pulled pages are kept
// by their paths from the wiki (slugs), as PlaceOf asks them.
func (ac *Access) wikiGuideReading(over map[string]*string) GuideReading {
	// Its pulls are of the main space's folder alone; PlaceOf would ask
	// this reading (WikiGuidePulls).
	main := func(string) place.Place { return place.Everyone() }
	wiki, r := ac.WikiRoot(), guideReader{ac: ac, placeOf: main}
	root := guideRootOf(wiki)
	textOf := func(file string) (string, bool) {
		if text, ok := over[file]; ok {
			return Deref(text), text != nil
		}
		return r.text(wiki, file)
	}
	tops := map[string]bool{}
	atTop := func(slug string) bool { return guideAtTop(slug) }
	r.keep(ac.wikiPages().Names(context.Background(), storage.In(place.MainFolder()), func(slug string) bool {
		if atTop(slug) {
			tops[filepath.Join(wiki, filepath.FromSlash(slug)+".md")] = true
		}
		return true
	}), atTop)
	for file := range over {
		if filepath.Dir(file) == root && GuideAtTop(filepath.Base(file)) {
			tops[file] = true // one a write makes (a page renamed to wiki-guide)
		}
	}
	// Read inside the main space's folder (Data/main),
	// so a pull climbing out of it is none, the rel then the wiki's again.
	pulls := func(_, target string) bool {
		rel, inside := pagefiles.RelInside(root, target)
		return inside && guidePullable(place.MainFolder()+"/"+filepath.ToSlash(rel))
	}
	steps := PullsNearestFirst(root, slices.Collect(maps.Keys(tops)), textOf, pulls)
	reading := r.reading(tops, steps, pulls)
	reading.slugs = map[string]bool{}
	for file := range steps {
		rel, _ := pagefiles.RelInside(wiki, file)
		reading.slugs[slugOfRel(rel)] = true
	}
	return reading
}

// guideRootOf: the folder of the wiki's guide (absolute, wiki resolved):
// the main space's, wiki/main. A store's folder is no link.
func guideRootOf(wiki string) string {
	return filepath.Join(wiki, filepath.FromSlash(place.MainFolder()))
}

// GuideAtTopNow: the page slug is one of the wiki's guide's own files at
// the top of the main space's folder (main/wiki-guide: guideAtTop).
func (ac *Access) GuideAtTopNow(slug string) bool { return guideAtTop(slug) }

// guideAtTop: the page slug (its path from the wiki, without .md) is one
// of the wiki's guide's own files (GuideAtTop) at the top of the main
// space's folder: "main/wiki-guide", as spelled.
func guideAtTop(slug string) bool {
	name, ok := strings.CutPrefix(slug, place.MainFolder()+"/")
	return ok && !strings.Contains(name, "/") && GuideAtTop(name+".md")
}

// guidePullable: rel (slash-separated, from the wiki) lies where the
// wiki's guide may pull a page in from: as spelled, a clean rel in main's
// store (place.CleanStoreOf, as PlaceOf reads it) whose rel inside it is
// pullableIn. By its names alone, as the guide's reading (WikiGuidePulls)
// can't ask PlaceOf.
func guidePullable(rel string) bool {
	key, inner, ok := place.CleanStoreOf(rel)
	return ok && key == place.MainFolder() && pullableIn(inner)
}

// guideReader: one reading's reads of the store (wikiGuideReading,
// spaceGuidesReading), and those that failed: a guide's listing or a
// file that couldn't be read is no proof it pulls in nothing.
type guideReader struct {
	ac         *Access
	placeOf    func(slug string) place.Place // the place a file a guide pulls in is of
	unlisted   error
	failedIn   map[place.Place]bool
	unlistedIn []string
	missed     string
}

// reading: the reading of starts, the steps they pull in at and pulls,
// with what r couldn't read: both readings and their tests build it here.
func (r *guideReader) reading(starts map[string]bool, steps map[string]int, pulls func(from, target string) bool) GuideReading {
	return GuideReading{starts: starts, steps: steps, pulls: pulls,
		unlisted: r.unlisted, failedIn: r.failedIn, unlistedIn: r.unlistedIn, missed: r.missed}
}

// text: the text of the page whose file is file (absolute, resolved, in
// the wiki's folder root), false where it isn't there, can't be a page's
// file (storage.NoPageFile) or can't be read, the latter kept by its place
// (failedIn).
func (r *guideReader) text(root, file string) (string, bool) {
	rel, ok := pagefiles.RelInside(root, file)
	slug, md := strings.CutSuffix(filepath.ToSlash(rel), ".md")
	if !ok || !md {
		return "", false
	}
	text, _, err := r.ac.wikiPages().Read(context.Background(), slug)
	switch {
	case errors.Is(err, storage.ErrNotExist) || storage.NoPageFile(err):
		return "", false
	case err != nil:
		oplog.Logf("a guide's page couldn't be read: %v", err)
		r.failed(r.placeOf(slug))
		return "", false
	}
	return text, true
}

// keepListing: the spaces' guides listed by list, the whole wiki at once
// or, where that fails (or skipped an entry it doesn't name), each part by
// itself (EveryPart): what a part's listing says is kept (keep), and one
// that failed leaves its place unread (unlistedIn), no other's; every
// place is where the parts can't be told, or others are there once they
// were listed (one that came meanwhile was listed by nobody). Why is kept
// in missed, for the log.
func (r *guideReader) keepListing(list func(storage.Scope) error, guide func(slug string) bool) {
	whole := list(storage.Whole())
	if whole == nil || namesAllSkipped(whole) {
		r.keep(whole, guide)
		return
	}
	r.missed = fmt.Sprintf("the guides are listed space by space, the whole wiki couldn't be: %v", whole)
	parts, err := r.ac.EveryPart()
	for _, folder := range parts {
		err := list(storage.Under(folder))
		if err == nil || namesAllSkipped(err) {
			r.keep(err, guide)
			continue
		}
		r.missed += fmt.Sprintf("; those in %s couldn't be: %v", folder, err)
		r.unlistedIn = append(r.unlistedIn, strings.ToLower(folder))
	}
	if err == nil {
		var now []string
		if now, err = r.ac.EveryPart(); err == nil && !slices.Equal(now, parts) {
			err = errPartsChanged
		}
	}
	if err != nil {
		r.missed += fmt.Sprintf("; every space's count as unread: %v", err)
		r.unlisted = cmp.Or(r.unlisted, err)
	}
}

// errPartsChanged: why a listing by the parts is none of the wiki.
var errPartsChanged = errors.New("the spaces changed while they were listed")

// namesAllSkipped: err is a listing's skip that names every entry it left
// out (storage.Skipped's Folders and Pages), all else handed out.
func namesAllSkipped(err error) bool {
	sk, ok := storage.SkippedOf(err)
	return ok && len(sk.Folders)+len(sk.Pages) == len(sk.Entries)
}

// keep: err, the guides' listing's, whose guides are the pages guide
// tells: a folder it skipped may hide a guide of its place or of one below
// it (GuideReading), a page it skipped by a guide's name is its place's
// guide unread, another page none; a listing that failed as a whole, or
// skipped an entry it doesn't name (storage.Skipped's Pages), any place's.
// It is kept in missed, for the log: who keeps the reading says it once,
// not at each reading.
func (r *guideReader) keep(err error, guide func(slug string) bool) {
	if err == nil {
		return
	}
	if r.missed != "" {
		r.missed += "; "
	}
	r.missed += fmt.Sprintf("the guides couldn't all be listed: %v", err)
	if !namesAllSkipped(err) {
		r.unlisted = cmp.Or(r.unlisted, err)
		return
	}
	sk, _ := storage.SkippedOf(err)
	for _, f := range sk.Folders {
		r.failed(r.ac.PlaceIn(f))
		r.unlistedIn = append(r.unlistedIn, strings.ToLower(f))
	}
	for _, slug := range sk.Pages {
		if guide(slug) {
			r.failed(r.placeOf(slug))
		}
	}
}

// failed: a read of p's guides failed.
func (r *guideReader) failed(p place.Place) {
	if r.failedIn == nil {
		r.failedIn = map[place.Place]bool{}
	}
	r.failedIn[p] = true
}

// PullsNearestFirst: the files the guide files starts (absolute, resolved,
// in the wiki's folder root) pull in with their lines "@other.md"
// (PullTarget), each with the step it is read at: 1 for a file a start
// pulls in, 2 for one that one pulls in, and so on; 0 for a start another
// pulls in. Read breadth first: the starts, then what they pull in, and so
// on, each file read where it is nearest to a start, ImportDepth steps at
// most (a file at the last step is pulled in, its lines aren't read). So a
// file's lines are read or not by how near a guide pulls it in, never by
// the order the files are read in, and taking a file away (a delete, a
// move, a line removed) can only make the guides pull in less: every file
// is as near as before or farther. text: a file's text, false when it
// isn't there; pulls: whether the line of the file from may pull in target
// (a guide pulls in only pages of its own place). The one reading of what
// a guide pulls in: the wiki's guide's (WikiGuideReading), the spaces'
// (SpaceGuidesReading), and what an assistant is given of them.
func PullsNearestFirst(root string, starts []string, text func(file string) (string, bool), pulls func(from, target string) bool) map[string]int {
	steps := map[string]int{}
	start := map[string]bool{}
	for _, s := range starts {
		start[s] = true
	}
	queued := maps.Clone(start)
	level := slices.Sorted(maps.Keys(start))
	for depth := 0; depth < ImportDepth && len(level) > 0; depth++ {
		var next []string
		for _, file := range level {
			t, ok := text(file)
			if !ok {
				continue
			}
			for _, line := range mdtext.SplitLines(t) {
				m := ImportRE.FindStringSubmatch(strings.TrimSpace(mdtext.LineBody(line)))
				if m == nil {
					continue
				}
				target, ok := PullTarget(root, file, m[1])
				if !ok || !pulls(file, target) {
					continue
				}
				if _, ok := steps[target]; !ok && start[target] {
					steps[target] = 0
				} else if !ok {
					steps[target] = depth + 1
				}
				if !queued[target] {
					queued[target] = true
					next = append(next, target)
				}
			}
		}
		level = next
	}
	return steps
}

// PullTarget: the file a line "@spec" in the guide file guide pulls in
// (both in the wiki's folder root, resolved), and ok; not ok for a spec
// that pulls nothing: one that holds a ?, #, [, ( or % (a link's text, an
// address or an escape, never a file's path as the guide's writer sees
// it), or one that leaves root at any step, even to come back
// ("../wiki/x.md", "a/../../wiki/x.md"). A link's re-spelling (a rename,
// a tag's) then never turns a line into a pull of another page: what
// pulls in a page names it plainly.
func PullTarget(root, guide, spec string) (string, bool) {
	if strings.ContainsAny(spec, "?#[(%") {
		return "", false
	}
	dir, ok := pagefiles.RelInside(root, filepath.Dir(guide))
	if !ok {
		return "", false
	}
	depth := 0 // how deep in root the line is at
	if dir != "." {
		depth = len(strings.Split(filepath.ToSlash(dir), "/"))
	}
	for _, part := range strings.Split(filepath.ToSlash(spec), "/") {
		switch part {
		case "", ".":
		case "..":
			if depth--; depth < 0 {
				return "", false
			}
		default:
			depth++
		}
	}
	return pagedisk.ResolvePath(filepath.Join(filepath.Dir(guide), spec)), true
}

// GuideAtTop: name is the file of one of the wiki's guide's own at the
// wiki's top (wiki-guide, AGENTS.md, CLAUDE.md), in any case, as PlaceOf
// takes them (where file names don't tell case apart, Wiki-Guide.md is
// wiki-guide.md): what WikiGuidePulls starts from, and the wiki's guides
// an assistant is given (mcpguides.go), so a page that is the guide's has
// its pulls read, asked and given.
func GuideAtTop(name string) bool {
	return strings.EqualFold(name, GuideSlug+".md") || GuideFiles[strings.ToLower(name)]
}

// Deref: what text points at, "" for nil.
func Deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// GuidePullsRefused: why user may not write the files over (each by its
// path as SafePath gives it, with the text it is to hold; nil: gone), if
// not: the write would have the wiki's guide pull in a page it doesn't pull
// in now (wikiGuideReading) that user doesn't see and write where the page is
// without it (placeApart: the main space's, for a page of its folder). A
// page the guide pulls in becomes the guide's, which every user reads, so
// an admin outside the main space would read any of its pages by a line in
// the guide. Refused as a page that isn't there, whether it is there or
// not. Asked of all an operation writes at once, by LandFiles, the one
// door every page write goes through, so a page written on the way (a link
// re-pointed by a rename, a tag's rename, a note's append) is asked as the
// page the operation is for. Only what this write adds is asked: a line a
// guide holds already, one written by hand on disk too, stays. Who is in
// the main space and writes there may pull in any page the guide may (all
// of the main space's folder), and a write of no file the guide reads
// (one of its own at the top, or a page it pulls in) adds nothing.
// While what the guide pulls in can't all be read, now or after the write,
// a write of any page it might pull in (mayBeGuides) is refused as unread.
// One that mends the unread page itself is asked by what it then pulls in:
// what the page pulled in before can't be told, so a line for a page user
// doesn't see is refused as if new, by its name: without it the write
// passes, and who writes in the main space may write it with it.
func (ac *Access) GuidePullsRefused(user Asker, over map[string]*string) error {
	if len(over) == 0 {
		return nil
	}
	if ac.writesMain(user) {
		return nil
	}
	before := ac.wikiGuideReading(nil)
	if !slices.ContainsFunc(slices.Collect(maps.Keys(over)), func(file string) bool { return ac.mayBeGuides(before, file) }) {
		return nil
	}
	after := ac.wikiGuideReading(over)
	if before.unreadAny() {
		before = ac.wikiGuideReading(nil) // readable again meanwhile, or over's own to mend
	}
	for _, slug := range after.nearestFirst(ac.WikiRoot()) {
		if p := ac.placeApart(slug); !before.slugs[slug] && !(ac.Sees(p, user) && ac.Writes(p, user)) {
			return refusal.RefuseAs(refusal.RefusedNotFound, MsgNoPage, slug)
		}
	}
	if after.unreadAny() { // asked last: before the names, it would tell a page that can't be read from one that isn't there
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgGuideUnread)
	}
	return nil
}

// mayBeGuides: the wiki's guide as r read it reads file (absolute,
// resolved), one of its own at the top or a page it pulls in; or may, where
// r may have missed what it pulls in: any page it could (guidePullable).
func (ac *Access) mayBeGuides(r GuideReading, file string) bool {
	if filepath.Dir(file) == guideRootOf(ac.WikiRoot()) && GuideAtTop(filepath.Base(file)) {
		return true
	}
	rel, ok := pagefiles.RelInside(ac.WikiRoot(), file)
	return ok && (r.slugs[slugOfRel(rel)] || r.unreadAny() && guidePullable(filepath.ToSlash(rel)))
}

// nearestFirst: the pages the wiki's guide pulls in (slugs), those fewest
// steps from it first: the first one a write adds is named in a line its
// writer wrote or reads, one further on maybe only in a page they don't see.
func (r GuideReading) nearestFirst(wiki string) []string {
	files := slices.SortedFunc(maps.Keys(r.steps), func(a, b string) int {
		return cmp.Or(cmp.Compare(r.steps[a], r.steps[b]), cmp.Compare(a, b))
	})
	for i, file := range files {
		rel, _ := pagefiles.RelInside(wiki, file)
		files[i] = slugOfRel(rel)
	}
	return files
}

// slugOfRel: the page whose file is rel (from the wiki), as slugs has it.
func slugOfRel(rel string) string { return strings.TrimSuffix(filepath.ToSlash(rel), ".md") }

// writesMain: user is in the main space and writes there, so may have
// the wiki's guide pull in any page it may (GuidePullsRefused).
func (ac *Access) writesMain(user Asker) bool {
	main := place.Everyone()
	return ac.Sees(main, user) && ac.Writes(main, user)
}

// GuidePullRefused: GuidePullsRefused of one file, path, to hold text:
// asked of the page a note's append writes before its dialog's question
// (CheckAppend), so the refusal is said before the append is tried; the
// append's write asks again of all it writes (LandFiles).
func (ac *Access) GuidePullRefused(user Asker, path, text string) error {
	return ac.GuidePullsRefused(user, map[string]*string{path: &text})
}

// MovePullsRefused: GuidePullsRefused of the pages moved (a slug and its
// new one, as a rename or a folder's move takes them): each page's text at
// its new path, none at its old. Asked by the moves' checks, so that such
// a move is refused before its question is asked (Pages.checkReaders) or the
// guides are; the move's write asks it again with the links it re-points
// (MoveWithLinks).
// A page that can't be read can't be asked: the move is refused for who
// GuidePullsRefused asks at all.
func (ac *Access) MovePullsRefused(user Asker, moved map[string]string) error {
	over := map[string]*string{}
	for slug := range moved {
		if from := ac.PagePathKey(slug); from != "" {
			over[from] = nil
		}
	}
	var unread error
	for slug, to := range moved {
		from, dest := ac.PagePathKey(slug), ac.PagePathKey(to)
		if from == "" || dest == "" {
			if ac.unjudged(slug) || ac.unjudged(to) {
				unread = errors.New("the store couldn't say what is at its name")
			}
			continue
		}
		text, _, err := ac.wikiPages().Read(context.Background(), path.Clean(slug))
		switch {
		case err == nil:
			over[dest] = &text
		case !errors.Is(err, storage.ErrNotExist):
			unread = err
		}
	}
	if err := ac.GuidePullsRefused(user, over); err != nil || unread == nil || ac.writesMain(user) {
		return err
	}
	oplog.Logf("a moved page couldn't be read for the guides' check: %v", unread)
	return refusal.RefuseAs(refusal.RefusedReadOnly, msgGuideUnread)
}
