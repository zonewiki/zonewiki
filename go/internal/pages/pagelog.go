// A page's log as its history view lists it, read from the history
// (storage.History, B6.4b1b2): the versions of one file at one name,
// each with all of the version's files and moves, from one log a name
// (pageVersions, store.FileLog's git and its CommitsChanges and
// CommitsRenames moved onto the history's Log). GitLog follows the file
// back through renames by them; PageLog gives a page's versions as their
// reader may see them, each commit's words as CommitSaid says them to
// them (also for Changes, changes.go).

package pages

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// pageVersion: a version of a page's file as its log reads it: the row
// (GitEntry, as store.FileLog gave it), every file of the version (a move
// a removal and an addition, as CommitsChanges gave them), what it moved
// (old -> new, as CommitsRenames gave it), the file the row's file was
// moved from (from) and whether the row's file was moved away (away).
type pageVersion struct {
	history.GitEntry
	files   []history.FileChange
	renames map[string]string
	from    string
	away    bool
}

// pageVersions: the versions of the file rel, newest first (a version
// never before its children), from the newest (before "") or from those
// before the version before on, at most max (0: all), each as
// pageVersionOf reads it, the lines of a move to or from rel counted as
// FileLog counted them where it isn't the rename GitLog follows
// (renameCut). An error where the history couldn't give them, a missing
// .git too; a wiki with no version yet has none.
func pageVersions(ctx context.Context, h storage.History, before, rel string, max int, zone *time.Location, author func(string) string) ([]pageVersion, error) {
	ask := storage.LogAsk{Rel: rel, Before: storage.Version(before), Max: max, Files: true, Moves: true, Lines: true}
	var out []pageVersion
	now := time.Now()
	err := h.Log(ctx, ask, func(c storage.Change) bool {
		out = append(out, pageVersionOf(c, rel, now, zone, author))
		return true
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// pageVersionOf: the version c of the file rel as a page's log reads it:
// when its author wrote it, on the author's own day (git's %as), how long
// before now (%ar) and in the wiki's zone (%ad format-local, git run
// with the wiki's TZ: Store.ZoneEnv), its
// subject, who (author: CommitAuthor), its trailers' mark; whether it
// made the file (added it, or moved it there) or took it away, and the lines it added and
// deleted in it. A merge made nothing and counted nothing, as git's log
// without -m showed it, and moved nothing (CommitsRenames); its files are
// those against each parent, each once.
func pageVersionOf(c storage.Change, rel string, now time.Time, zone *time.Location, author func(string) string) pageVersion {
	v := pageVersion{GitEntry: history.GitEntry{Sha: storage.VersionAt{ID: c.ID}, Date: c.AuthorAt.Format("2006-01-02"),
		Rel: history.RelativeAge(c.AuthorAt, now), Time: c.AuthorAt.In(zone).Format("2006-01-02 15:04"),
		Msg: history.Subject(c.Message), Author: author(c.Author), Email: c.Email,
		CommitMark: history.CommitMarkOfMessage(c.Message), Path: rel}, files: pageFiles(c)}
	if len(c.Parents) > 1 {
		return v
	}
	for _, f := range c.Files {
		switch {
		case f.Rel == rel:
			v.Created = f.How == storage.Added || f.How == storage.Moved
			v.Gone = v.Gone || f.How == storage.Removed
			v.Added, v.Deleted = max(f.Added, 0), max(f.Deleted, 0)
			if f.How == storage.Moved {
				v.from = f.From
			}
		case f.How == storage.Moved && f.From == rel:
			v.away, v.Gone = true, true
		}
		if f.How == storage.Moved {
			if v.renames == nil {
				v.renames = map[string]string{}
			}
			v.renames[f.From] = f.Rel
		}
	}
	return v
}

// pageFiles: the files of the version c (none for one that changed no
// file), a move as the removal of its old name and the addition of its
// new one, each file once, sorted by path but a merge's (in the order its
// parents gave them), as store.CommitsChanges gave them.
func pageFiles(c storage.Change) []history.FileChange {
	var out []history.FileChange
	listed := map[string]bool{}
	add := func(rel string, how storage.How) {
		if !listed[rel] {
			listed[rel] = true
			out = append(out, history.FileChange{Path: rel, Kind: byte(how)})
		}
	}
	for _, f := range c.Files {
		if f.How == storage.Moved {
			add(f.From, storage.Removed)
			f.How = storage.Added
		}
		add(f.Rel, f.How)
	}
	if len(c.Parents) < 2 {
		slices.SortStableFunc(out, func(a, b history.FileChange) int { return strings.Compare(a.Path, b.Path) })
	}
	return out
}

// relLines: the lines the version sha added and deleted in the file rel
// as a log of rel alone counts them (a move to it all added, one from it
// all deleted; 0 where binary), as store.FileLog counted them; an error
// where the history couldn't say.
func relLines(ctx context.Context, h storage.History, sha, rel string) (added, deleted int, err error) {
	err = h.Log(ctx, storage.LogAsk{Rel: rel, Upto: storage.Version(sha), Max: 1, Lines: true}, func(c storage.Change) bool {
		for _, f := range c.Files {
			if f.Rel == rel && string(c.ID) == sha {
				added, deleted = max(f.Added, 0), max(f.Deleted, 0)
			}
		}
		return false
	})
	return added, deleted, err
}

// CommitSaid: what the commit v (of its store), its files split by what user sees of
// them (split), and whose message is msg, says to user (What a commit
// says to whom in docs/spec/rendering.md). One made by hand, to who reads
// its store whole, is as written, its Source too (split.AsWritten). Of any
// other, who sees every file of it reads it as written, the names in it they may not see taken out all
// the same (HideCommitNames: with them those of unlisted, the files a list of
// the watched pages leaves out; the folders of the files they see read
// whole; of its Source trailer, m.Source, HideSourceNames). Anyone else, and anyone of a commit
// whose files aren't known, reads Zonewiki's words alone, never its
// committer's: no subject, body, source or assistant (m is cleared),
// worked out from the files they see alone (partSaid; rn: what the
// commits of the list renamed), so what they read doesn't depend on the
// commit's shape or on what it holds where they don't see, tasks' files
// as much as pages. Every door that shows a commit's words asks it
// (WikiChanges, PageLog).
// A part of a move across stores (its pairing: movePartOf) names the
// other side's name only to a reader the door shows it to there (shown:
// ShownAt, of the door's reader and mode): they read
// "Moved to “dev/a”" in the row of the store the page left, "Moved from
// “main/a”" in the one it came to, the mark's Across the link to the
// other side; anyone else the part's own words, of their side alone (as
// written, or partSaid's "Moved “a” out of this space", "Moved in from
// another space").
// In sharing mode a message or source that names a list hidden there, or
// a page the door doesn't show now (unsaid: ListsUnsaid), isn't told: a
// list's own commit reads "A list changed", any other Zonewiki's words,
// the source "a private page".
// What decides an undo of the commit (its mark's Move, Step and
// SequenceUnreadable, read from its message) is kept whatever is
// cleared for the reader.
func (pg *Pages) CommitSaid(user access.Asker, shown func(sha, path string) bool, v storage.VersionAt, msg string, m *history.CommitMark, split history.CommitSplit, unlisted []string, rn *Renames, unsaid access.Unsaid) string {
	if split.AsWritten && !split.Told() {
		return msg
	}
	seen := make([]string, len(split.Seen))
	for i, c := range split.Seen {
		seen[i] = c.Path
	}
	mv := pg.movePartOf(shown, v, *m)
	across := mv.acrossSeen(split.Seen)
	rest, ownWords := commitwords.MovedAcrossRest(msg)
	namesPage := false
	if !split.Told() {
		now := func(rel string) bool { return shown("", rel) }
		namesPage = unsaid.Page(msg, split.Seen, now)
		if unsaid.Source(m.Source, split.Seen, now) {
			m.Source = place.HiddenAs("")
		} else {
			m.Source = pg.HideSourceNames(user, m.Source, seen...)
		}
		if !ownWords || len(across) == 0 {
			said := pg.HideCommitNames(user, v, msg, unlisted, seen...)
			switch {
			case !namesPage && !unsaid.Text(said):
				return said
			case commitwords.SaysList(msg):
				return access.MsgListChangedHidden.With().String()
			}
		}
	}
	said := pg.partSaid(v, split.Seen, rn, mv)
	if split.Told() {
		*m = untold(*m)
	} else if !namesPage && !unsaid.Text(msg) { // sees all of it, and where it went or came from
		said += pg.HideCommitNames(user, v, rest, unlisted, seen...)
	}
	m.Across = mv.link(across)
	return said
}

// untold: of a commit's mark what decides its undo alone: nothing of who
// or what its text is from.
func untold(m history.CommitMark) history.CommitMark {
	return history.CommitMark{Move: m.Move, Step: m.Step, SequenceUnreadable: m.SequenceUnreadable}
}

// movePart: what a commit that is a part of a move across stores moved,
// as a reader sees it (movePartOf); the zero value of a commit that is
// none, or whose pairing isn't found.
type movePart struct {
	moves map[string]string // old rel → new rel, of every pair
	away  bool              // the part took the old names away (else it made the new)
	other map[string]bool   // the other side's rels the reader sees there, at its version
}

// movePartOf: the move whose part the commit v is, by its mark's id
// (m.Move) and its pairing (store.MovePairingOf, for either side), with
// the other side's names the door shows there at its version (shown:
// ShownAt); none where the other side has no version.
func (pg *Pages) movePartOf(shown func(sha, path string) bool, v storage.VersionAt, m history.CommitMark) movePart {
	p, ok := pg.MovePairingOf(v.Store, v.ID, m.Move)
	if !ok {
		return movePart{}
	}
	mv := movePart{moves: map[string]string{}, away: p.From.Store == v.Store, other: map[string]bool{}}
	otherVersion := p.From.Version
	if mv.away {
		otherVersion = p.To.Version
	}
	for _, pair := range p.Pairs {
		mv.moves[pair[0]] = pair[1]
		otherRel := pair[0]
		if mv.away {
			otherRel = pair[1]
		}
		if otherVersion != "" && shown(string(otherVersion), otherRel) {
			mv.other[otherRel] = true
		}
	}
	return mv
}

// PartUnshown: the commit v (its words msg, its mark m) made or took away
// one of files (what v did to those asked about) as its part of a move
// across stores whose other side the door doesn't show there (shown:
// ShownAt; movePartOf). Also a page made in the words of such a part
// (PageMovedHere, FolderMovedHere) whose pairing isn't found, can't be
// read or doesn't name it: where it came from isn't known to be shown. A
// later commit carrying the move's id that edits a page is no part of it.
// For sharing mode alone: a page's history and Changes (content's
// changesKept).
func (pg *Pages) PartUnshown(shown func(sha, path string) bool, v storage.VersionAt, msg string, m history.CommitMark, files []history.FileChange) bool {
	mv := pg.movePartOf(shown, v, m)
	paired := map[string]bool{} // the new names
	for from, to := range mv.moves {
		paired[to] = true
		own, other := history.FileChange{Path: to, Kind: 'A'}, from
		if mv.away {
			own, other = history.FileChange{Path: from, Kind: 'D'}, to
		}
		if !mv.other[other] && slices.Contains(files, own) {
			return true
		}
	}
	return (commitwords.PageMovedHere.StartsLike(msg) || commitwords.FolderMovedHere.StartsLike(msg)) &&
		slices.ContainsFunc(files, func(c history.FileChange) bool {
			return c.Kind == 'A' && strings.HasSuffix(c.Path, ".md") && !paired[c.Path]
		})
}

// acrossSeen: of the files seen, those the part moved, each as its kind
// in the move (taken away where it took the old names away, else made:
// a later commit carrying the move's id that edits a name is no part of
// it), whose other side's name the reader sees there, own rel → other.
func (mv movePart) acrossSeen(seen []history.FileChange) map[string]string {
	kind := byte('A')
	if mv.away {
		kind = 'D'
	}
	across := map[string]string{}
	for _, c := range seen {
		if rel, ok := mv.otherOf(c.Path); ok && c.Kind == kind && mv.other[rel] {
			across[c.Path] = rel
		}
	}
	return across
}

// link: the other side of a page's move (across: acrossSeen) the row
// links to; none for none, nor for more than one name (a folder's).
func (mv movePart) link(across map[string]string) history.MovedAcross {
	if len(across) != 1 {
		return history.MovedAcross{}
	}
	for _, other := range across {
		if slug, isPage := strings.CutSuffix(other, ".md"); isPage {
			return history.MovedAcross{Slug: slug, Away: mv.away}
		}
	}
	return history.MovedAcross{}
}

// otherOf: the other side's name of rel, one of this side's names.
func (mv movePart) otherOf(rel string) (string, bool) {
	if mv.away {
		n, ok := mv.moves[rel]
		return n, ok
	}
	for o, n := range mv.moves {
		if n == rel {
			return o, true
		}
	}
	return "", false
}

// joined: a commit's renames (moves, as its store found them), taken
// away (gone) and made (added) with the move mv's part in it, and the
// phrases of the part's names whose other side the reader sees (across:
// acrossSeen): "Moved to “dev/a”" from the side that took the old names
// away, "Moved from “main/a”" from the one that made the new, more than
// one a number ("Move 3 pages"); these are taken out of gone and added.
// Each other seen name of the part is paired with the other side's,
// which the reader doesn't see, so that partSaid tells a move out or in.
// moves, gone and added are copied, never changed.
func (mv movePart) joined(moves map[string]string, gone, added []string, across map[string]string) (map[string]string, []string, []string, []string) {
	if len(mv.moves) == 0 {
		return moves, gone, added, nil
	}
	moves = maps.Clone(moves)
	if moves == nil {
		moves = map[string]string{}
	}
	for o, n := range mv.moves {
		own := n
		if mv.away {
			own = o
		}
		if _, ok := across[own]; !ok {
			moves[o] = n
		}
	}
	unsaid := func(rel string) bool { _, ok := across[rel]; return ok }
	gone, added = slices.DeleteFunc(slices.Clone(gone), unsaid), slices.DeleteFunc(slices.Clone(added), unsaid)
	var said []string
	pages := 0
	for own, other := range across {
		if strings.HasSuffix(own, ".md") {
			pages++
		}
		said = append(said, strings.TrimSuffix(other, ".md"))
	}
	switch {
	case len(said) > 1:
		return moves, gone, added, []string{commitwords.PagesMoved.Words(history.MovedSaid(pages, len(said)-pages))}
	case len(said) == 1 && mv.away:
		return moves, gone, added, []string{commitwords.PageMovedTo.Words(history.OnOneLine(said[0], len(said[0])))}
	case len(said) == 1:
		return moves, gone, added, []string{commitwords.PageMovedFrom.Words(history.OnOneLine(said[0], len(said[0])))}
	}
	return moves, gone, added, nil
}

// ShownAt: whether a door shows the reader of past the file at path in
// a commit, any alike: one they see there (CanSeeInHistory), in sharing mode
// no page that isn't shared (as the page is now) and no other file that
// isn't (an upload, a task's file, one put there by hand: by its folder,
// a .md file by its tags now too),
// both asked of one set of settings (ShownFileTo). But the tasks and lists
// themselves (taskfiles.TaskRel), whose names tell nothing: noshare hides
// no task, and Changes leaves out a commit with a file not shown.
func (pg *Pages) ShownAt(past *access.PastSeer, sharing bool) func(sha, path string) bool {
	return func(_, path string) bool {
		judged := sharing && (strings.HasSuffix(path, ".md") || !taskfiles.TaskRel(path, pg.TaskFiles.FolderOwner))
		seen, hidden := pg.ShownFileTo(past.Seer, judged, path, func() bool { return past.At(path) })
		return seen && !hidden
	}
}

// AsWritten: the reader of past reads the commit of the store key, by
// author at email (as an entry of its log has them), as written: made by
// hand, in a store they read whole (ReadsStore), not in sharing mode. Not
// by hand is what Zonewiki made for a user or a visitor (WrittenFor), and
// what has no author: Zonewiki's own, or one not read; nor what is at
// Zonewiki's own address, whatever the name (its commits took git's
// user.name before they named their author). The one place that decides
// it, for a page's history, Changes and its filters.
// Open to content, which builds its changes on it.
//
//zone:door content
func AsWritten(past *access.PastSeer, sharing bool, key storage.StoreKey, author, email string) bool {
	return !sharing && author != "" && email != history.OwnEmail && !history.WrittenFor(author, author, email) && past.ReadsStore(key)
}

// SplitSeen: the commit sha's files (changes) as the door shows them to
// its reader (shows: CanSeeInHistory, or ShownAt in sharing mode), but
// where known says already. No files at all: unknown, as no commit a
// door lists changed none. asWritten: AsWritten of it.
// Open to content, which builds its changes on it.
//
//zone:door content
func SplitSeen(shows func(sha, path string) bool, sha string, changes []history.FileChange, known map[string]bool, asWritten bool) history.CommitSplit {
	s := history.CommitSplit{Unknown: len(changes) == 0, AsWritten: asWritten}
	for _, c := range changes {
		sees, ok := known[c.Path]
		if !ok {
			sees = shows(sha, c.Path)
		}
		if sees {
			s.Seen = append(s.Seen, c)
		} else {
			s.Hidden = append(s.Hidden, c)
		}
	}
	return s
}

// partSaid: Zonewiki's words for the part of the commit v its reader
// sees (seen), beside files they don't, a phrase for each kind
// of change, "; " between them, as git pairs a deleted file with an added
// one in the commit (a rename: rn, which Zonewiki's own moves are). A
// page renamed where they see, from and to, "Rename a to b" (more than
// one: "Move N pages and M files", pages and other files apart). A page renamed from where they see to where they
// don't, "Moved “a” out of this space"; one renamed the other way,
// "Moved in from another space"; a delete or an add git pairs with
// nothing is "Delete a", "Create b", so nothing is told of a file out of
// their sight. "Update c" of one changed; other files alike by their
// paths; "Change tasks" for tasks' files. A phrase of more than one
// names their number ("Update 3 pages"), a folder's pages moved out the
// folder. Nothing they see (a commit whose files aren't known): "Change
// files you don't see". The words are entries of Zonewiki's own commit
// wordings (go/internal/commitwords: "Update p" reads Edited in a page's
// history; a rename's reader of one end alone is told
// commitwords.PageMovedIn or commitwords.PageMovedOut; a part of a move
// across stores, mv, likewise: joined),
// each name on one line.
func (pg *Pages) partSaid(v storage.VersionAt, seen []history.FileChange, rn *Renames, mv movePart) string {
	seenPaths := make(map[string]bool, len(seen))
	for _, c := range seen {
		seenPaths[c.Path] = true
	}
	gone, added, changed, tasks := history.SortSeen(seen)
	var moves map[string]string // old → new, as git finds them
	if len(gone) > 0 || len(added) > 0 {
		moves = rn.of(v)
	}
	moves, gone, added, phrases := mv.joined(moves, gone, added, mv.acrossSeen(seen))
	m := history.SortMoves(gone, added, moves, seenPaths)
	phrases = append(phrases, m.Said()...)
	phrases = append(phrases, history.SomeSaid(commitwords.PageDeleted, commitwords.SomeDeleted, m.Deleted)...)
	phrases = append(phrases, history.SomeSaid(commitwords.PageCreated, commitwords.SomeCreated, m.Created)...)
	phrases = append(phrases, history.SomeSaid(commitwords.PageUpdated, commitwords.SomeUpdated, changed)...)
	if tasks {
		phrases = append(phrases, commitwords.TasksChanged.Words())
	}
	if len(phrases) == 0 {
		return commitwords.NoneSeen.Words()
	}
	return strings.Join(phrases, "; ")
}

// Renames: the files each of a list's commits renamed, old → new name,
// as each one's store's history finds moves (of a merge none), asked of
// each store once for all its commits among Versions, the first time one
// is asked of (of).
// Open to content, which builds its changes on it.
//
//zone:door content
type Renames struct {
	Cn       *Pages
	Versions []storage.VersionAt
	got      map[storage.VersionAt]map[string]string
}

// of: what the commit v renamed: none for one Renames wasn't given, one
// its store didn't answer for, and every one where a store couldn't say
// (its moves read as a removal and an addition).
func (r *Renames) of(v storage.VersionAt) map[string]string {
	if r.got == nil {
		r.got = r.Cn.commitsRenames(r.Versions)
	}
	return r.got[v]
}

// commitsRenames: what each of the commits vs renamed, by version, read
// of each one's store together; none at all where a store couldn't say.
func (pg *Pages) commitsRenames(vs []storage.VersionAt) map[storage.VersionAt]map[string]string {
	got := map[storage.VersionAt]map[string]string{}
	byStore := map[storage.StoreKey][]storage.Version{}
	for _, v := range vs {
		byStore[v.Store] = append(byStore[v.Store], v.ID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), history.GitTimeout)
	defer cancel()
	for key, ids := range byStore {
		h, err := pg.HistoryIn(key)
		if err != nil {
			return map[storage.VersionAt]map[string]string{}
		}
		ids = slices.DeleteFunc(ids, func(id storage.Version) bool { return !storage.VersionForm(h, string(id)) })
		err = h.Changes(ctx, ids, storage.ChangesAsk{Moves: true}, func(c storage.Change) bool {
			renamesOfChange(got, storage.VersionAt{Store: key, ID: c.ID}, c)
			return true
		})
		if err != nil {
			return map[storage.VersionAt]map[string]string{}
		}
	}
	return got
}

// renamesOfChange: c's moves (v's) put in got, old → new; a merge's none.
func renamesOfChange(got map[storage.VersionAt]map[string]string, v storage.VersionAt, c storage.Change) {
	if len(c.Parents) > 1 {
		return
	}
	for _, f := range c.Files {
		if f.How != storage.Moved {
			continue
		}
		if got[v] == nil {
			got[v] = map[string]string{}
		}
		got[v][f.From] = f.Rel
	}
}

// PageLog: a page's versions (GitLog) user may see (CanSeeInHistory):
// those since it came into its space (a page's history doesn't cross
// spaces), each saying what CommitSaid says to user (in Zonewiki's words
// where they don't see all of its commit: a move's entry "Moved in from
// another space", or out of this space at the old name). An error where
// git couldn't give the log (GitLog).
// In sharing mode (the browser's) a row names no page that isn't shared
// (ShownAt), and a version from where the page wasn't shared, or that
// moved it out of there, is an edit like any other, and so is every
// older one (hiddenFrom).
func (pg *Pages) PageLog(user access.Asker, sharing bool, path string) ([]history.GitEntry, error) {
	return pg.PageLogSeen(pg.PastSeer(user), sharing, path)
}

// PageLogSeen: PageLog, of the reader of past.
func (pg *Pages) PageLogSeen(past *access.PastSeer, sharing bool, path string) ([]history.GitEntry, error) {
	return pg.pageLogShown(past, sharing, path, pg.ShownAt(past, sharing))
}

// pageLogShown: PageLogSeen, shown its ShownAt (a test's swaps the
// settings between two files): the whole log of one set of settings
// (UnderOneSet), else a commit that each of two sets hides a file of could
// be told with its message.
func (pg *Pages) pageLogShown(past *access.PastSeer, sharing bool, path string, shown func(sha, path string) bool) (log []history.GitEntry, err error) {
	pg.UnderOneSet(past.Seer, func(*people.Settings) { log, err = pg.pageLogOnce(past, sharing, path, shown) })
	return log, err
}

// pageLogOnce: pageLogShown, worked out once. In sharing mode none of a
// page that is hidden now: the door asked that before, maybe of settings
// since replaced, and the page's own file is known as seen below.
func (pg *Pages) pageLogOnce(past *access.PastSeer, sharing bool, path string, shown func(sha, path string) bool) ([]history.GitEntry, error) {
	user := past.Seer
	shown = AskedOnce(shown)
	rel, ok := pg.WikiRel(path)
	if ok && sharing && !shown("", rel) {
		return nil, nil
	}
	log, err := pg.pageLog(path, 0)
	if err != nil {
		return nil, err
	}
	var seen []pageVersion
	for _, v := range log {
		if past.At(v.Path) {
			seen = append(seen, v)
		}
	}
	hidden := pg.hiddenFrom(sharing, rel, shown, seen) // the versions from it on read Edited
	// Every other version's files and moves, from the log that listed it,
	// for what each says to user.
	splits := make([]history.CommitSplit, len(seen))
	rn := &Renames{got: map[storage.VersionAt]map[string]string{}}
	for i, v := range seen[:hidden] {
		written := AsWritten(past, sharing, v.Sha.Store, v.Author, v.Email)
		splits[i] = SplitSeen(shown, string(v.Sha.ID), v.files, map[string]bool{v.Path: true}, written)
		rn.got[v.Sha] = v.renames
	}
	out := make([]history.GitEntry, len(seen))
	unsaid := pg.ListsUnsaid(user, sharing)
	for i := range seen {
		e := &seen[i].GitEntry
		e.Created = e.Created && i < hidden && seen[i].from == ""
		if i >= hidden {
			e.Msg, e.MovedFrom, e.Gone = commitwords.PageUpdated.Words(history.OnOneLine(strings.TrimSuffix(rel, ".md"), len(rel))), "", false
			e.CommitMark = untold(e.CommitMark)
		} else {
			e.Msg = pg.CommitSaid(user, shown, e.Sha, e.Msg, &e.CommitMark, splits[i], nil, rn, unsaid)
		}
		if user.Name == store.Visitor && !history.WrittenFor(people.VisitorAuthor, e.Author, e.Email) {
			e.Author = "" // a public wiki's visitor learns no user's name
		}
		if user.Name == store.Visitor {
			e.With = visitorsWith(e.With) // nor a co-writer's
		}
		out[i] = *e
	}
	return out, nil
}

// hiddenFrom: in seen, the log (newest first) of the page rel a door
// shows in sharing mode, the first version that is of a name the door
// doesn't show (shown: ShownAt), or moved the page here from one, within
// its store or from another (PartUnshown); len(seen) for none, and out of
// that mode. The words
// of it, or that it is a move, would tell of that name, and those of any
// older one of where the page was before, so nothing is asked of them. A
// name shown is not asked again while the versions stay at it: past has
// said that each is seen, and what is not for sharing goes by the name.
// The part that took the page away is none of them: it reads the
// one-sided words, and the versions before it were here.
func (pg *Pages) hiddenFrom(sharing bool, rel string, shown func(sha, path string) bool, seen []pageVersion) int {
	if !sharing {
		return len(seen)
	}
	for i, v := range seen {
		sha := string(v.Sha.ID)
		if v.Path != rel && !shown(sha, v.Path) || v.from != "" && !shown(sha, v.from) {
			return i
		}
		rel = v.Path
		for _, c := range v.files {
			if c.Path == rel && c.Kind == 'A' && pg.PartUnshown(shown, v.Sha, v.Msg, v.CommitMark, []history.FileChange{c}) {
				return i
			}
		}
	}
	return len(seen)
}

// AskedOnce: shown, asked once of each file at a commit: a log's own, or
// a list of Changes' (its messages name the same pages).
// Open to content, whose changes ask by it.
//
//zone:door content
func AskedOnce(shown func(sha, path string) bool) func(sha, path string) bool {
	known := map[[2]string]bool{}
	return func(sha, path string) bool {
		at := [2]string{sha, path}
		is, ok := known[at]
		if !ok {
			is = shown(sha, path)
			known[at] = is
		}
		return is
	}
}

// GitLog: the commits of a file, newest first, across renames; max 0: all.
// As git log --follow has them, but without it: --follow walks the whole
// history and compares every commit's files (2 s for a page at 200,000
// commits), where a log of one path asks the commit-graph's filters which
// commits touched it (0.1 s; WriteGraph in package gitrepo). So the path's
// own log is read (pageVersions: the history's Log of one name, moves
// found), and where a commit created the file by a rename (a move to it)
// the newest such commit ends what is the file's, and its history goes on under the
// old name from the commit before. A creation that is no rename (a page
// deleted and made again) goes on under the same name, as --follow does,
// and so does a rename from another place (OnePast): a page's history
// doesn't cross spaces, so in the one it entered it starts with the move
// (marked movedFrom), and what it was before is the old name's, read
// there. A page moved away and back reads its stretches in this place.
// A log the history couldn't give is an error, a missing .git too, not a
// file without commits: that is a repository with none yet.
func (pg *Pages) GitLog(path string, max int) ([]history.GitEntry, error) {
	log, err := pg.pageLog(path, max)
	entries := make([]history.GitEntry, len(log))
	for i, v := range log {
		entries[i] = v.GitEntry
	}
	return entries, err
}

// pageLog: GitLog, each version with its files and moves (pageVersion).
func (pg *Pages) pageLog(path string, max int) ([]pageVersion, error) {
	if !pg.Cfg.Caps.History {
		return nil, nil
	}
	rel, ok := pg.WikiRel(path)
	if !ok {
		return nil, nil
	}
	key, h, err := pg.HistoryOfRel(rel) // its store's: a move never leaves it
	if errors.Is(err, storage.ErrNotExist) {
		return nil, nil // a file in no store: no version has it
	} else if err != nil {
		return nil, err
	}
	ctx := context.Background()
	var log []pageVersion
	before, name := "", rel
	for hops := 0; ; hops++ {
		n := 0
		if max > 0 {
			n = max - len(log)
		}
		got, err := pageVersions(ctx, h, before, name, n, pg.Zone(), pg.CommitAuthor)
		if err != nil {
			return nil, err
		}
		for i := range got {
			got[i].Sha.Store = key // the store whose log has it, the page's
		}
		cut, err := pg.renameCut(ctx, h, got, name)
		if err != nil {
			return nil, err
		}
		if cut < 0 {
			return append(log, got...), nil
		}
		log = append(log, got[:cut+1]...)
		if (max > 0 && len(log) >= max) || hops == history.FollowMost {
			return log, nil
		}
		before, name = string(got[cut].Sha.ID), got[cut].from
	}
}

// renameCut: of got, GitLog's versions of the file name, the newest that
// renamed another file of this place to it (cut, -1: none), its lines as
// the rename counts them, marking those that moved it in from another
// place (movedFrom); the lines of a move to name from another place or
// from name away counted as a log of name alone counts them (relLines),
// as before; an error where the history couldn't count them.
func (pg *Pages) renameCut(ctx context.Context, h storage.History, got []pageVersion, name string) (cut int, err error) {
	for i := range got {
		v := &got[i]
		switch {
		case v.Created && v.from != "" && pg.OnePast(v.from, name):
			return i, nil
		case v.Created && v.from != "":
			v.MovedFrom = v.from
		case !v.away:
			continue
		}
		if v.Added, v.Deleted, err = relLines(ctx, h, string(v.Sha.ID), name); err != nil {
			return -1, err
		}
	}
	return -1, nil
}

// visitorsWith: of a version's co-writers (CommitMark.With), those a
// public wiki's visitor is told: a visitor's (people.VisitorAuthor)
// alone, whoever its author is, as no user's name is shown to them
// (PageLog, changedBy).
func visitorsWith(with []string) []string {
	if !slices.Contains(with, people.VisitorAuthor) {
		return nil
	}
	return []string{people.VisitorAuthor}
}
