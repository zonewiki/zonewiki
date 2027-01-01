// Several people on one page (docs/spec/editor.md, Several editors): who
// wrote a page's uncommitted text, so it is committed in their name before
// someone else's write to the page; the texts the editors started from
// (bases), and the three-way merge of a save onto a page that changed.

package pages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/textmerge"
)

// CommitOthersDraft: CommitOthersDrafts' step for the page at path: a
// draft another user than user wrote in (a writer other than user in its
// set) is committed first as the draft's ("Save <slug>": its last writer
// the author, the others co-writers), so it is in git under its writers
// whatever user's write (a rename re-pointing links, a move) does to it,
// and not in that write's commit. It is committed as typed: the file
// stays what the writers' editors hold. A draft user's alone stays
// uncommitted; an editor's save never comes here, it joins the draft
// (writeDraft). A commit that fails stops the write, as keepPending's
// does.
func (pg *Pages) CommitOthersDraft(ph shared.PagesHeld, user access.Asker, slug, path string) error {
	if err := pg.CheckHeld(ph, "CommitOthersDraft"); err != nil {
		return err
	}
	rel, ok := pg.WikiRel(path)
	if !ok {
		return nil
	}
	author, held, err := pg.othersDraft(ph, user, rel)
	if err != nil || !held {
		return shared.PendingUnknown(err)
	}
	return pg.commitOthersDraft(ph, user, author, slug, path)
}

// othersDraft: whether rel's uncommitted text is a draft another user than
// user wrote in (held), and its last writer (author), nothing written; an
// error where either can't be told, never "no draft".
func (pg *Pages) othersDraft(ph shared.PagesHeld, user access.Asker, rel string) (author string, held bool, err error) {
	d, err := pg.DraftHeld(ph, rel)
	if err != nil || lastOtherWriter(d.Writers, user.Name) == "" {
		return "", false, err
	}
	files, err := pg.UnversionedFiles(context.Background(), storage.UnversionedAsk{Rel: rel})
	return d.Writer(), len(files) > 0, err
}

// commitOthersDraft: CommitOthersDraft's commit of the draft of the page at
// path, author its last writer (othersDraft).
func (pg *Pages) commitOthersDraft(ph shared.PagesHeld, user access.Asker, author, slug, path string) error {
	rel, _ := pg.WikiRel(path)
	if err := pg.CommitThere(ph, author, commitwords.PageSaved.Say(slug), true, path); err != nil {
		if !pg.CanSeePath(user, rel) {
			return pg.unseenNotCommitted(err)
		}
		return pagefiles.NotCommittedFirst(fmt.Sprintf("%s's draft of %s", author, slug), err)
	}
	return nil
}

// unseenNotCommitted: what the writer is told when what another left
// uncommitted in a place the writer doesn't see couldn't be committed
// first (CommitOthersDrafts): that nothing was
// changed, not whose it is nor where (git's error, which names the file,
// is for the log alone).
func (pg *Pages) unseenNotCommitted(err error) error {
	oplog.Logf("committing another's uncommitted text first: %v", err)
	return pagefiles.NotCommittedFirst("what another user left uncommitted on a page whose links it would re-point", errors.New("see Zonewiki's log"))
}

// pendingOthers: what others left uncommitted in the files a write writes
// (pendingFirst), rels from the wiki's folder: the drafts Zonewiki knows
// another user wrote in, with their last writer (drafts), and the rest,
// whoever wrote it (unknown).
type pendingOthers struct {
	drafts  map[string]string
	unknown []string
}

// pendingIn: into o, what others than user left uncommitted in the files
// rels, all of one part of the wiki (shared.PartOf), nothing written; an
// error where that part can't say, o as it was. That part alone is asked:
// of each file's draft, and of what has no known writer where that
// matters (all but the main space: placesScope).
func (pg *Pages) pendingIn(ph shared.PagesHeld, user access.Asker, part string, rels []string, o *pendingOthers) error {
	drafts := map[string]string{}
	for _, rel := range rels {
		author, held, err := pg.othersDraft(ph, user, rel)
		if err != nil {
			return err
		}
		if held {
			drafts[rel] = author
		}
	}
	var unknown []string
	if part != place.MainFolder() {
		in := placesScope()
		if part != "" {
			in = storage.Under(part)
		}
		files, err := pg.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: in})
		if err != nil {
			return err
		}
		for _, f := range files {
			if _, held := drafts[f.Rel]; !held && slices.Contains(rels, f.Rel) {
				unknown = append(unknown, f.Rel)
			}
		}
	}
	maps.Copy(o.drafts, drafts)
	o.unknown = append(o.unknown, unknown...)
	return nil
}

// pendingFirst: what others than user left uncommitted in own and links
// (CommitOthersDrafts), asked part by part, nothing written (nothing
// without a history, which there is nothing to commit to); unasked: the
// parts that couldn't say, holding files of links alone, in a place user
// doesn't see (each logged). Any other that couldn't say is the error.
func (pg *Pages) pendingFirst(ph shared.PagesHeld, user access.Asker, own, links []string) (o pendingOthers, unasked []string, err error) {
	if !pg.Cfg.Caps.History {
		return o, nil, nil
	}
	o.drafts = map[string]string{}
	rels, needed := map[string][]string{}, map[string]bool{}
	for i, p := range slices.Concat(own, links) {
		rel, _ := pg.WikiRel(p)
		if part, ok := pg.PartOf(p); ok {
			rels[part] = append(rels[part], filepath.ToSlash(rel))
			needed[part] = needed[part] || i < len(own)
		}
	}
	for _, part := range slices.Sorted(maps.Keys(rels)) {
		slices.Sort(rels[part])
		err := pg.pendingIn(ph, user, part, slices.Compact(rels[part]), &o)
		switch {
		case err == nil:
		case needed[part] || part == "" || pg.Sees(pg.PlaceIn(part), user):
			return o, nil, shared.PendingUnknown(err)
		default:
			oplog.Logf("links in %s are left as they are: which files there have text not in git yet: %v", part, err)
			unasked = append(unasked, part)
		}
	}
	return o, unasked, nil
}

// lastOtherWriter: the last of a draft's writers who isn't user ("":
// none, the draft user's alone or no one's known).
func lastOtherWriter(writers []string, user string) string {
	for i := len(writers) - 1; i >= 0; i-- {
		if writers[i] != user {
			return writers[i]
		}
	}
	return ""
}

// CommitOthersDrafts: CommitOthersDraft for every file (absolute paths) a
// write that may change many is about to write (a rename re-pointing
// links, a folder move, an append), those of its own landing (own) and
// those whose links are re-pointed after it (links): each draft another
// user wrote in committed first, in its writers' names. A file the write
// doesn't write is left as it is, in a place it writes in too: committing
// it would be a write where its writer may not write, or of what isn't
// the write's. Only the parts of the wiki the files lie in are asked, all
// of them before anything is committed. One that can't say refuses the
// write (PendingUnknown), but where only links lie in it and user doesn't
// see its place: it is in unasked (its folder), logged, and the caller
// writes nothing there and tells nobody, as a refusal would say that a
// page there links here and that the space can't be read.
func (pg *Pages) CommitOthersDrafts(ph shared.PagesHeld, user access.Asker, own, links []string) (unasked []string, err error) {
	if err := pg.CheckHeld(ph, "CommitOthersDrafts"); err != nil {
		return nil, err
	}
	o, unasked, err := pg.pendingFirst(ph, user, own, links)
	if err != nil {
		return nil, err
	}
	for _, rel := range slices.Sorted(maps.Keys(o.drafts)) {
		if err := pg.commitOthersDraft(ph, user, o.drafts[rel], strings.TrimSuffix(rel, ".md"), filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			return nil, err
		}
	}
	return unasked, pg.commitUnknown(ph, user, o.unknown)
}

// commitUnknown: CommitOthersDrafts' step for the files rels, whose
// uncommitted text has no known writer.
func (pg *Pages) commitUnknown(ph shared.PagesHeld, user access.Asker, rels []string) error {
	// What Zonewiki didn't see saved (written on disk, or before a restart) has no
	// known author, but in a private folder the folder says whose it is: one
	// commit per owner.
	// In a group's folder it says whose it is not: what a writer who isn't in
	// the group would commit there is committed first, as Zonewiki's (one commit
	// per group), so no one's commit carries text they don't see.
	byOwner, byGroup := map[string][]string{}, map[string][]string{}
	for _, rel := range rels {
		p := pg.FilePlaceOf(rel)
		if owner := p.Author(); owner != "" && owner != user.Name {
			byOwner[owner] = append(byOwner[owner], rel)
		}
		if p.ForMembers() && !pg.Sees(p, user) {
			byGroup[p.LinkedFolder()] = append(byGroup[p.LinkedFolder()], rel)
		}
	}
	for _, folder := range slices.Sorted(maps.Keys(byGroup)) {
		files := byGroup[folder]
		msg := history.CommitMessage(files[0])
		if len(files) > 1 {
			msg = commitwords.FilesSaved.Say(strconv.Itoa(len(files)), folder)
		}
		paths := make([]string, len(files))
		for i, fp := range files {
			paths[i] = filepath.Join(pg.Cfg.Data, filepath.FromSlash(fp))
		}
		if err := pg.CommitThere(ph, "", msg, true, paths...); err != nil {
			return pg.unseenNotCommitted(err)
		}
	}
	for _, owner := range slices.Sorted(maps.Keys(byOwner)) {
		files := byOwner[owner]
		msg := history.CommitMessage(files[0])
		if len(files) > 1 {
			msg = commitwords.FilesSaved.Say(strconv.Itoa(len(files)), place.UserFolder(owner))
		}
		paths := make([]string, len(files))
		for i, fp := range files {
			paths[i] = filepath.Join(pg.Cfg.Data, filepath.FromSlash(fp))
		}
		if err := pg.CommitThere(ph, owner, msg, true, paths...); err != nil {
			if !pg.CanSeePath(user, files[0]) {
				return pg.unseenNotCommitted(err)
			}
			return pagefiles.NotCommittedFirst(fmt.Sprintf("%s's changes in their private folder", owner), err)
		}
	}
	return nil
}

// placesScope: the folders of the places others' files may lie in
// uncommitted (CommitOthersDrafts): all but the main
// space's folder.
func placesScope() storage.Scope {
	return storage.Whole().But(place.MainFolder())
}

// CommitFile commits the uncommitted file at rel (from the wiki's folder)
// alone, in the name of who wrote it if Zonewiki knows, else user's, with
// the message History's Commit gives it (CommitMessage): the web's Commit
// and Commit all. A file user doesn't see is refused as not there
// (CanSeePath), one they may not commit (MayCommit) as theirs to read
// only (ReadOnlyWhy), with nothing committed, whatever the caller asked.
func (pg *Pages) CommitFile(ph shared.PagesHeld, user access.Asker, rel string) error {
	if err := pg.CheckHeld(ph, "CommitFile"); err != nil {
		return err
	}
	if !pg.CanSeePath(user, rel) {
		return refusal.ErrNotFound
	}
	if !pg.MayCommit(user, rel) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, pg.ReadOnlyWhy(user, strings.TrimSuffix(rel, ".md")))
	}
	path := filepath.Join(pg.Cfg.Data, rel)
	author, err := pg.CommitAuthorOf(ph, path, user.Name)
	if err != nil {
		return shared.PendingUnknown(err)
	}
	return pg.CommitThere(ph, author, history.CommitMessage(rel), false, path)
}

// MayCommit: user may commit the uncommitted file at rel: a page they may
// write (a commit puts its text in the history under a name, so it is a
// write: not a guide's by an editor, CanWrite), any other file (uploads,
// task files) one of a place they write (Writes): who sees
// it there may read it alone. The web asks it for its buttons and its
// routes' answers, CommitFile again before it commits.
func (pg *Pages) MayCommit(user access.Asker, rel string) bool {
	if slug, page := strings.CutSuffix(rel, ".md"); page && (pg.PageNamed(slug) || pg.NameFor(user, slug) == access.NameUnjudged) {
		return pg.CanWrite(user, slug)
	}
	return pg.Writes(pg.FilePlaceOf(rel), user)
}

// DraftWriters: who wrote slug's text not yet in a version, as rq's user
// is told it (the page view's "alice's and bob's edits, not saved yet"):
// the draft's writers, the last writer last (storage.Unversioned.Writers;
// store.Visitor for a public wiki's visitor). None where nothing is told:
// to who doesn't see the page, no one signed in (no request or no
// user) or a visitor; to who doesn't read its past (toldWriters: the wiki's
// guide, outside the main space) their own name alone, where they are one;
// where no writer is noted (a hand edit; on git a draft from before a
// restart) and where the store can't say (no name rather than a guess).
// Whether the draft is ticks alone is the caller's (DraftOnlyTicks, kept
// by its change).
func (pg *Pages) DraftWriters(rq *shared.Req, slug string) []string {
	if rq == nil {
		return nil
	}
	user := rq.Who()
	if user.Name == "" || user.Name == store.Visitor || !pg.CanSee(user, slug) {
		return nil
	}
	d, err := pg.Draft(slug + ".md")
	if err != nil {
		return nil
	}
	if !pg.toldWriters(user, slug) {
		return slices.DeleteFunc(slices.Clone(d.Writers), func(name string) bool { return name != user.Name })
	}
	return d.Writers
}

// toldWriters: user is told who else writes the page slug, its draft's
// writers and who has its editor open: who sees it and reads its past
// (FindsPast), which would name them once the text is a version.
func (pg *Pages) toldWriters(user access.Asker, slug string) bool {
	return pg.CanSee(user, slug) && pg.FindsPast(pg.PlaceOf(slug), user)
}

// DraftOnlyTicks: the page at rel differs from its newest version by
// checkboxes ticked or unticked alone (render.OnlyTicksApart), so its
// draft is a tick, not typing. False for a page never in a version, one
// not there now, a text as its version has it, and a file that isn't a
// page; an error where the history or the page couldn't be read, never
// an answer in its place.
func (pg *Pages) DraftOnlyTicks(rel string) (bool, error) {
	slug, page := strings.CutSuffix(rel, ".md")
	if !page {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	_, h, err := pg.HistoryOfRel(rel) // its store's: a page in no store is none
	if errors.Is(err, storage.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	head, err := h.Head(ctx)
	if err != nil || head == "" {
		return false, err
	}
	was, err := h.TextAt(ctx, head, rel)
	if errors.Is(err, storage.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	now, err := pg.ReadPage(ctx, slug)
	if IsNoPage(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return render.OnlyTicksApart(was, now, oplog.Logf), nil
}

// Bases: the texts behind recent file hashes (mdtext.ContentHash), so a save that
// sends an older hash can be merged from the text it started from. Two
// lists, so a busy page's auto-saves don't push out the text an idle
// editor started from: the texts handed out (/edit, read_page, a
// conflict's answer) and the texts saves wrote. Each in memory, the most
// recent BaseCount, at most BaseBytes; a hash in neither (an old tab, a
// restart) can't be merged.
type baseList struct {
	mu    sync.Mutex
	Texts map[string]string
	order []string // oldest first
	size  int
}

var (
	// BaseCount: how many bases a merge keeps at most.
	// Open to the wiki's tests, which lower it.
	//
	//zone:door wiki_test
	BaseCount = 200
	// BaseBytes: how many bytes of bases a merge keeps at most.
	// Open to the wiki's tests, which lower it.
	//
	//zone:door wiki_test
	BaseBytes = 20 << 20
)

// keep: text as a base for later merges; returns its hash.
func (l *baseList) keep(text string) string {
	hash := mdtext.ContentHash(text)
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.Texts[hash]; ok {
		// The most recent again.
		l.order = append(slices.DeleteFunc(l.order, func(h string) bool { return h == hash }), hash)
		return hash
	}
	l.Texts[hash] = text
	l.order = append(l.order, hash)
	l.size += len(text)
	for len(l.order) > BaseCount || l.size > BaseBytes && len(l.order) > 1 {
		old := l.order[0]
		l.order = l.order[1:]
		l.size -= len(l.Texts[old])
		delete(l.Texts, old)
	}
	return hash
}

func (l *baseList) get(hash string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	text, ok := l.Texts[hash]
	return text, ok
}

// KeepBase: a text a save wrote; KeepGivenBase: one handed to an editor
// or an assistant. Both return its hash.
func (pg *Pages) KeepBase(text string) string { return pg.WrittenBases.keep(text) }

// KeepGivenBase: KeepBase for a text handed out to be changed (the editor's,
// read_page's), so that a save made from it is merged with what was saved
// since (BaseText).
func (pg *Pages) KeepGivenBase(text string) string { return pg.GivenBases.keep(text) }

// BaseText: the text behind hash, if Zonewiki still has it.
func (pg *Pages) BaseText(hash string) (string, bool) {
	if text, ok := pg.GivenBases.get(hash); ok {
		return text, true
	}
	return pg.WrittenBases.get(hash)
}

// MergeText merges two texts that both changed base, line by line: mine
// (the save) and theirs (the file as it is now), with textmerge's Merge3
// (the same merge with git or without). clean: no line changed on both
// sides; otherwise merged has git's conflict markers, mine labelled
// yours, theirs theirName. An error where a text is binary.
func (pg *Pages) MergeText(base, theirs, mine, theirName string) (merged string, clean bool, err error) {
	return textmerge.Merge3(mine, base, theirs, theirName)
}

// EditorSave is what the editor posts: the text, the file's hash as the
// editor loaded it, the section's range (when editing one), and the page's
// text now (nil: no file) with the stamp of that read (EditorRead), which
// the save's write rests on (its Expect).
// Open to the doors as a type they are handed.
//
//zone:door
type EditorSave struct {
	Slug, Text, FileHash string
	LeftBase             string // the base hash of the draft left the editor was offered (DropDraft's offered; "": none)
	Path                 string // the page's file, or the path its name has on a store that keeps none (PagePathKey)
	Start, End           int
	Section              bool
	Current              *string
	at                   storage.Stamp // the read Current came from
	// rests: the text sent is known to come from Current, so its write
	// joins the draft there (writeDraft); set only by pages' own checks
	// (ChangedSince, SpliceSent, MergeSave, OwnNewPage where the page
	// holds the save's text, TickRead), never
	// read from FileHash alone.
	rests bool
}

// EditorRead: the page slug as a save to it rests on: its path, its text
// now (nil: no file there; line ends as "\n") and the stamp of that read
// (the zero Stamp for none). A page the store can't read is an error,
// never "no file".
func (pg *Pages) EditorRead(slug string) (*EditorSave, error) {
	s := &EditorSave{Slug: slug, Path: pg.PagePathKey(slug)}
	text, at, err := pg.PageStore().Read(context.Background(), path.Clean(slug))
	switch {
	case errors.Is(err, storage.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		s.Current, s.at = &text, at
	}
	return s, nil
}

// TickRead: EditorRead for a checkbox's tick, which toggles the text
// read here, under the pages lock: so it rests on it (a draft there is
// joined, not committed first).
func (pg *Pages) TickRead(slug string) (*EditorSave, error) {
	s, err := pg.EditorRead(slug)
	if s != nil {
		s.rests = true
	}
	return s, err
}

// savesItsPage: s names its page by the path PagePathKey gives its slug
// (never "": a name no page has).
func (pg *Pages) savesItsPage(s *EditorSave) bool {
	return s.Path != "" && pg.PagePathKey(s.Slug) == s.Path
}

// OwnNewPage: the save s from a new page's editor (new=1, no hash yet)
// finds the page there, made by user's own save: it holds the save's text,
// or what it holds not yet in a version is user's (a signed-in user's:
// every visitor of a public wiki is the same one), as when the editor's
// pagehide save was sent while its first auto-save, which made the page,
// was on its way. Not a conflict, then: the save goes on from that text.
// A writer that can't be read is no proof: false (the conflict).
func (pg *Pages) OwnNewPage(s *EditorSave, user string) bool {
	if s.Current == nil {
		return false
	}
	if *s.Current == s.Text {
		s.rests = true
		return true
	}
	if user == "" || user == store.Visitor {
		return false
	}
	// Not resting on the text: the draft user wrote last in may hold
	// another's lines (keepUnlessJoined commits a shared one first).
	writer, err := pg.PathWriter(s.Path)
	return err == nil && writer == user
}

// ChangedMeanwhile: err says a save's page changed after the read it
// rested on (storage.ErrChanged), nothing written: the editor's conflict.
// A write that is in place all the same (pagefiles.WrittenAnyway) never
// is one.
func (pg *Pages) ChangedMeanwhile(err error) bool {
	return !pagefiles.WrittenAnyway(err) && errors.Is(err, storage.ErrChanged)
}

// ChangedSince: the page changed since the editor loaded it (whole-page
// edits). Where the editor's hash is the page's, the save rests on the
// text read (its write joins the draft there).
func (s *EditorSave) ChangedSince() bool {
	if s.FileHash == "" || s.Current == nil {
		return false
	}
	changed := mdtext.ContentHash(*s.Current) != s.FileHash
	s.rests = s.rests || !changed
	return changed
}

// SpliceSent: a section's save spliced into the page read
// (mdtext.SpliceSection of Text at Start-End, guarded by FileHash); ok
// false where the page changed since or the range is off. Spliced, the
// save rests on the text read.
func (s *EditorSave) SpliceSent() (content, hash string, start, end int, ok bool) {
	content, hash, start, end, ok = mdtext.SpliceSection(s.Current, s.FileHash, s.Start, s.End, s.Text)
	s.rests = s.rests || ok
	return content, hash, start, end, ok
}

// MergeOutcome: an editor's save merged with the file as it is now.
// Open to the doors as a type they are handed.
//
//zone:door
type MergeOutcome struct {
	Content    string // the merged file; not clean: with conflict markers
	Clean      bool   // no line changed on both sides
	Start, End int    // a section edit: the section's range in content
	By         string // whose change it met ("": not known)
	// The save's own text as a whole page (kept as a base) and, for a
	// section, its range there: an editor typed on meanwhile saves from it
	// next, and that save merges again.
	SentHash           string
	SentStart, SentEnd int
}

// MergeSave merges the editor's save s, made from the text at its hash,
// with the file as it is now: a whole page as it is, a section spliced
// into the text it came from first and merged as a whole page, its new
// range then the section whose heading line is the one the editor's text
// starts with. ok false when there is no merge to make: the file gone, the
// base no longer kept (an old tab, a restart), a text that won't merge
// (binary), or (clean) the section's heading not there
// exactly once.
func (pg *Pages) MergeSave(s *EditorSave, user access.Asker) (m MergeOutcome, ok bool) {
	if s.Current == nil || s.FileHash == "" {
		return m, false
	}
	base, kept := pg.BaseText(s.FileHash)
	if !kept {
		return m, false
	}
	mine := s.Text
	if s.Section {
		var spliced bool
		if mine, _, m.SentStart, m.SentEnd, spliced = mdtext.SpliceSection(&base, s.FileHash, s.Start, s.End, s.Text); !spliced {
			return m, false
		}
	}
	m.By = pg.OtherAuthor(s.Path, user.Name)
	label := m.By
	if label == "" {
		label = "theirs"
	}
	var err error
	if m.Content, m.Clean, err = pg.MergeText(base, *s.Current, mine, label); err != nil {
		return m, false
	}
	if s.Section && m.Clean {
		if _, m.Start, m.End, ok = render.FindSection(m.Content, 0, render.HeadingKey(mdtext.FirstLine(s.Text))); !ok {
			return m, false
		}
	}
	if m.Clean {
		m.SentHash = pg.KeepBase(mine)
		s.rests = true // merged onto the text read
	}
	return m, true
}

// OtherAuthor: who other than user changed path last, as far as Zonewiki
// knows: the draft's last writer other than user, else the last commit's
// author, or its last co-writer other than user where user is the author
// ("": none, Zonewiki, the draft or version user's alone, or its writers
// can't be read: the last commit's author may not have written the text
// pending).
func (pg *Pages) OtherAuthor(path, user string) string {
	// A public wiki's visitor learns no user's name ("theirs" in a merge).
	if user == store.Visitor {
		return ""
	}
	var writers []string
	if rel, ok := pg.WikiRel(path); ok {
		d, err := pg.Draft(rel)
		if err != nil {
			oplog.Logf("who wrote %s's text not in a version yet: %v", path, err) // not known: no name
			return ""
		}
		writers = d.Writers
	}
	if len(writers) > 0 {
		a := lastOtherWriter(writers, user)
		if a == "" {
			return ""
		}
		if a == store.Visitor {
			return people.VisitorAuthor // a public wiki's visitor, as their commits name them
		}
		return a
	}
	log, err := pg.GitLog(path, 1)
	if err != nil {
		oplog.Logf("who changed %s last: %v", path, err) // not known: no name
	}
	if len(log) == 0 {
		return ""
	}
	if !history.WrittenFor(user, log[0].Author, log[0].Email) {
		return log[0].Author
	}
	for _, w := range slices.Backward(log[0].With) {
		if w != user {
			return w // the user's version, part another's
		}
	}
	return ""
}

// Leaving a page in conflict: the editor's save on pagehide can't show a
// banner, and writing over the other's change would lose it. So its text
// is kept for its user, in .zone/drafts/<user>/<slug>.json (not a page,
// not in git, kept by the page's name on any store; "_" for an asker of
// no name), with the text it started from, and the user's next /edit of
// the page offers the banner's choices. A save of the page by the user
// takes it away; after leftDraftDays it goes on its own. LeftDraft: the
// file's text.
type LeftDraft struct {
	Content string    `json:"content"` // the whole page as the user left it
	Base    string    `json:"base"`    // the text the editor started from ("": not known)
	At      time.Time `json:"at"`
}

// leftDraftDays: how many days a draft a user left is kept; one older
// isn't offered (DraftLeft) and goes (DropDraft, LeaveDraft,
// CleanLeftDrafts).
const leftDraftDays = 30

// LeftDraftsDir: the folder of the drafts users left (one folder a user,
// a file a page), in Zonewiki's state folder; other packages' tests reach
// it by this rather than spell out its place.
func (pg *Pages) LeftDraftsDir() string { return pg.StatePath("drafts") }

// leftDraftPath: the file of user's draft of the page slug; ok false for
// a name no page has ("" among them): no draft is kept under it.
func (pg *Pages) leftDraftPath(user, slug string) (string, bool) {
	clean, ok := pg.SafeSlug(slug)
	if !ok || slug == "" {
		return "", false
	}
	if user == "" {
		user = "_"
	}
	return filepath.Join(pg.LeftDraftsDir(), user, filepath.FromSlash(clean+".json")), true
}

// errDraftNotKept: a draft LeaveDraft could not keep (wrapped).
var errDraftNotKept = errors.New("the text left could not be kept")

// LeaveDraft keeps content, user's unsaved text of the page slug, made
// from the text base, as their draft left behind, which their next edit
// of the page offers (DraftLeft). An earlier draft of theirs for the page
// is never lost to it: unless it is the new one's base or its text, the
// two are merged (withEarlierDraft: git's markers where their lines
// clash, both texts kept): read, merged and written under the page lock
// (ph), one at a time. An expired earlier one is written over, not merged. Not a visitor's: none is kept for one, as
// before (nil: the editor answers as it always did). Written whole into place (atomicfile): a
// write cut short leaves one text or the other, never a mix. An error
// where it isn't kept (a bad name, an earlier draft that
// won't merge with it, the write failed): the caller tells the
// editor, never as if kept.
func (pg *Pages) LeaveDraft(ph shared.PagesHeld, user, slug, content, base string) error {
	if err := pg.CheckHeld(ph, "LeaveDraft"); err != nil {
		return err
	}
	if user == store.Visitor {
		// Every visitor of a public wiki is the same one: a draft kept for
		// "them" would be shown to the next, and anyone could fill Zonewiki's
		// folder with them (it isn't counted by storage-max).
		return nil
	}
	p, ok := pg.leftDraftPath(user, slug)
	if !ok {
		return fmt.Errorf("%w: no page is named %q", errDraftNotKept, slug)
	}
	content, err := pg.withEarlierDraft(user, slug, content, base)
	if err == nil {
		b, _ := json.Marshal(LeftDraft{Content: content, Base: base, At: time.Now()})
		if err = os.MkdirAll(filepath.Dir(p), 0o700); err == nil {
			err = atomicfile.WriteOwnerOnly(p, string(b))
		}
	}
	if err != nil {
		oplog.Logf("could not keep the draft left in %s: %v", p, err)
		return fmt.Errorf("%w: %v", errDraftNotKept, err)
	}
	return nil
}

// withEarlierDraft: content, user's draft of slug to be kept, made from
// base, with their earlier one there merged in (none, or it is base or
// content: as it is), from base where the earlier one was made from it
// too, else both whole, every clash marked (textmerge's Mark2); an error
// where they won't merge (binary), the earlier one then not written over.
// One that doesn't parse isn't offered (DraftLeft) and is replaced, as
// before.
func (pg *Pages) withEarlierDraft(user, slug, content, base string) (string, error) {
	d, ok := pg.DraftLeft(user, slug)
	if !ok || d.Content == base || d.Content == content {
		return content, nil
	}
	var merged string
	var err error
	if d.Base == base {
		merged, _, err = pg.MergeText(base, d.Content, content, "earlier draft")
	} else {
		// Made from another text: merged from either base, the lines changed
		// between the two would read as one draft changing them back,
		// unmarked. Both whole instead, every line they don't share marked.
		merged, _, err = textmerge.Mark2(content, d.Content, "earlier draft")
	}
	if err != nil {
		return "", fmt.Errorf("the earlier draft won't merge, kept: %v", err)
	}
	return merged, nil
}

// DraftLeft: user's draft of the page slug, if there is one and it isn't
// too old. A read alone, without the page lock: an expired draft isn't
// offered but stays, until the page lock's next DropDraft or LeaveDraft
// of the page, or CleanLeftDrafts at start, takes it out. One that doesn't
// parse isn't offered either, but stays and the log says so: the text it
// holds may be saved by hand, until a new draft left for the page
// replaces it or CleanLeftDrafts, by its file's age, takes it out.
func (pg *Pages) DraftLeft(user, slug string) (*LeftDraft, bool) {
	if user == store.Visitor {
		return nil, false // none are kept (LeaveDraft)
	}
	p, ok := pg.leftDraftPath(user, slug)
	if !ok {
		return nil, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var d LeftDraft
	if err := json.Unmarshal(b, &d); err != nil {
		oplog.Logf("the draft left in %s doesn't parse, kept: %v", p, err)
		return nil, false
	}
	if d.expired() {
		return nil, false
	}
	return &d, true
}

// expired: the draft is older than leftDraftDays; it isn't offered, and
// goes at the next DropDraft or LeaveDraft of its page, or at start.
func (d LeftDraft) expired() bool { return d.expiredAt(time.Now()) }

// expiredAt: the draft is older than leftDraftDays at now (expired).
func (d LeftDraft) expiredAt(now time.Time) bool { return now.Sub(d.At) > leftDraftDays*24*time.Hour }

// DropDraft: user saved the page slug; their draft left is done where
// the page now holds its text (held) or it is the draft their editor was
// offered (offered: the hash of its base, as editPage handed it out; ""
// for none) and still has that base. A draft of no base (its editor's
// base unknown: a restart, an old base gone) is never named by one, as
// the empty base's hash would name any such draft: it goes only when the
// page holds it. Any other draft stays (a second
// tab's, left since: offered on the next visit), unless it is expired
// (DraftLeft no longer offers it). One that doesn't parse or can't be
// read stays: DraftLeft never offered it, so the save didn't take its
// text in. A name no page has drops nothing. Under the page lock (ph), as
// LeaveDraft is: no draft is left between its read and its removal.
func (pg *Pages) DropDraft(ph shared.PagesHeld, user, slug, held, offered string) {
	if err := pg.CheckHeld(ph, "DropDraft"); err != nil {
		panic(err)
	}
	p, ok := pg.leftDraftPath(user, slug)
	if !ok {
		return
	}
	var d LeftDraft
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, &d) != nil {
		return
	}
	if d.expired() || d.Content == held || offered != "" && d.Base != "" && mdtext.ContentHash(d.Base) == offered {
		os.Remove(p)
	}
}

// CleanLeftDrafts takes out the drafts older than LeftDraftDays (at start).
func (pg *Pages) CleanLeftDrafts() {
	_ = filepath.WalkDir(pg.LeftDraftsDir(), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > leftDraftDays*24*time.Hour {
				os.Remove(p)
			}
		}
		return nil
	})
}

// ConflictBlocks: the conflict markers' blocks of a merged text, nothing
// around them, separated by "…".
// Open to the doors as a pure function of a text.
//
//zone:door
func ConflictBlocks(text string) string {
	var blocks []string
	var block []string
	for _, line := range strings.SplitAfter(text, "\n") {
		switch {
		case strings.HasPrefix(line, "<<<<<<< "):
			block = []string{line}
		case block != nil:
			block = append(block, line)
			if strings.HasPrefix(line, ">>>>>>> ") {
				blocks = append(blocks, strings.Join(block, ""))
				block = nil
			}
		}
	}
	return strings.Join(blocks, "…\n")
}
