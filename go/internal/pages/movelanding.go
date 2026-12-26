// A move's own landing (MoveWithLinks): the pages it moves, their texts,
// the links beside them it re-points (pages and task files), and the
// copies of the uploads they take along, in one landing of the mover's;
// and the links of every other place re-pointed after it, each place in
// Zonewiki's landing of one place (LandPlace, placelanding.go).

package pages

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/embeds"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// MoveWithLinks moves the pages of pairs (their files, from, to; moves:
// old → new slug; paths: new slug → its file) in one landing of user's
// with message (all or none): each page that keeps its text moved as it
// is (storage.Write.From), one whose text changes (its links re-based,
// its lists kept, its links at the copies of the uploads it takes along:
// planUploads, takenText) moved with that text (From and Text), or, where
// it leaves its store, written at its new name and taken away at its
// old; the copies, streamed from their files (Write.Body), asking for
// room as any add; the pages and task files beside the moved pages whose
// links user writes (RepointedApart; PlanLocked). Each new name expects
// nothing there and each file written over or taken away the stamp it
// was read at, so a page or a file made or changed meanwhile refuses the
// move, nothing moved (msgMoveChangedMeanwhile). A move one of whose
// pages goes where another of its pages is (a chain, a swap) is refused
// as a page there already: a new name is never a page there.
//
// GuidePullsRefused is asked once of everything the move writes, here
// and in the other places, before anything; then first and the other
// users' drafts of what it writes (othersFirst). Once the landing holds,
// the links of every other place are re-pointed (where every reader sees
// where the pages went: LinksInto), one landing of Zonewiki's a place,
// "Re-point links to repointTo", or where repointTo lies in another
// space than the place, words that name nothing (landTheirs,
// repointedSaid): who reads a place learns nothing of another.
// Where the move's files lie in several stores (its old names in one,
// its new in another), across says each store's part (store.Sequence's
// Say: movedAcross) and the mover's landing is a sequence (landMove);
// across nil: refused across stores, nothing written, as before.
// yes: the digest of the move's question (moveAsk) as the door put it;
// the question is put again of what movedFiles read, the links its pages
// make plain with it, and where it is another (a link, a file, a list
// changed since), it is the error, nothing written.
// changed: every file whose links changed; linkErr: what failed of those (linkErrors, a place's landing that failed
// where user sees it), and an old name a move across stores left
// (oldCopiesKept), the move made. err: a refusal or a failure with
// nothing moved, or (pagefiles.WrittenAnyway) moved and not committed,
// the other places then left as they were.
func (pg *Pages) MoveWithLinks(ph shared.PagesHeld, user access.Asker, pairs [][2]string, moves, paths map[string]string, message commitwords.Subject, repointTo, yes string, first func() error, across *movedAcross) (changed []string, linkErr, err error) {
	if err := pg.CheckHeld(ph, "MoveWithLinks"); err != nil {
		return nil, nil, err
	}
	plan, err := pg.PlanUploads(moves)
	if err != nil {
		return nil, nil, err // the uploads the pages show can't go along: nothing is written
	}
	if err := movesChained(pairs, paths); err != nil {
		return nil, nil, err
	}
	into, to := pg.linksInto(user, moves), pg.placesOf(slices.Collect(maps.Values(moves))...)
	m, errs, err := pg.movedFiles(user, pairs, moves, paths, into, to, plan)
	if err != nil {
		return nil, nil, err
	}
	// Asked of what these reads write: a link put since asks again.
	ask, err := pg.MoveQuestion(user, moves, plan.copied(), m.plain)
	if err != nil {
		return nil, nil, err
	}
	if err := pg.LeavesAsked(ask, yes); err != nil {
		return nil, nil, err
	}
	rewrite := pg.taskRewrite(user, moves, into)
	own, links := m.written()
	links = append(links, pg.TaskFilesRewritten(into, rewrite)...)
	over := m.over()
	if err := pg.GuidePullsRefused(user, over); err != nil {
		return nil, nil, err
	}
	defer func() { pg.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	var unasked []string
	others, firstErr := pg.othersFirst(ph, user, first, own, links, &unasked), error(nil)
	mine, failed, old, err := pg.landMove(ph, user, m, plan, to, rewrite, message, func() error { firstErr = others(); return firstErr }, pg.moveSequence(pairs, across), across.oldName())
	errs = append(errs, failed)
	if err != nil {
		if pagefiles.WrittenAnyway(err) {
			return mine, pg.linkErrors(user, errs), err
		}
		if pg.ChangedMeanwhile(err) {
			oplog.Logf("a move by %s: %v", user.Name, err)
			return nil, nil, ErrMoveChangedMeanwhile
		}
		if waits := moveWaits(err); waits != nil {
			oplog.Logf("a move by %s: %v", user.Name, err)
			return nil, nil, waits
		}
		if _, ok := refusal.RefusalOf(err); ok || err == firstErr { // what first said, as it said it
			return nil, nil, err
		}
		oplog.Logf("a move by %s, nothing moved: %v", user.Name, err)
		return nil, nil, moveNotWritten(moves)
	}
	repointed, _, theirErr := pg.landTheirs(ph, user, theirLinks{pages: m.theirs, at: m.at, rewrite: rewrite, unasked: unasked,
		mine: pg.notTheirs(user, into, to)}, repointTo)
	return append(mine, repointed...), moreLinksLeft(pg.linkErrors(user, errs), theirErr, old), nil
}

// ErrMoveChangedMeanwhile: a move refused at its landing, nothing moved,
// as a page or a file it writes was made or changed after its reads
// (MoveWithLinks): a refusal its dialog can't put again from the names
// alone, which a door tells apart with errors.Is.
//
//zone:door
var ErrMoveChangedMeanwhile = refusal.RefuseAs(refusal.RefusedConflict, msgMoveChangedMeanwhile)

// ErrMoveWaitsForStart, ErrMoveCopiesLeft, ErrMoveCopiesTakenBack,
// ErrMoveCopiesNotWhole: a move refused, nothing moved, as it takes
// pages from a store, or moves an old copy, an earlier move's loss still
// names: to land at the next start, or left (as changed, as taking it
// away failed, or
// behind a new copy not landed whole; moveWaits): refusals a door tells
// apart with errors.Is, said here without the copy's name.
var (
	// ErrMoveWaitsForStart: a move that waits for the next start to finish an
	// earlier one. Open to the doors, which send
	// its code, not its words, back to the dialog.
	//
	//zone:door
	ErrMoveWaitsForStart = refusal.RefuseAs(refusal.RefusedConflict, msgMoveWaitsForStart)
	// ErrMoveCopiesLeft: a move held by the old copies an earlier one left, as
	// they had changed. Open to the doors, which send
	// its code, not its words, back to the dialog.
	//
	//zone:door
	ErrMoveCopiesLeft = refusal.RefuseAs(refusal.RefusedConflict, msgMoveCopiesLeft, "")
	// ErrMoveCopiesTakenBack: a move held by the old copies an earlier one
	// left, as taking them away failed. Open to the doors, which send
	// its code, not its words, back to the dialog.
	//
	//zone:door
	ErrMoveCopiesTakenBack = refusal.RefuseAs(refusal.RefusedConflict, msgMoveCopiesTakenBack, "")
	// ErrMoveCopiesNotWhole: a move held by the old copies an earlier one left
	// behind a new copy not landed whole. Open to the doors, which send
	// its code, not its words, back to the dialog.
	//
	//zone:door
	ErrMoveCopiesNotWhole = refusal.RefuseAs(refusal.RefusedConflict, msgMoveCopiesNotWhole, "")
)

// copyLeftRefusal: ErrMoveCopiesLeft, ErrMoveCopiesTakenBack or
// ErrMoveCopiesNotWhole (kind),
// said with the old copy's name (said): errors.Is finds kind, RefusalOf
// the words.
type copyLeftRefusal struct{ said, kind error }

// Error: the words with the copy's name.
func (e *copyLeftRefusal) Error() string { return e.said.Error() }

// Unwrap: the refusal said, for refusal.RefusalOf.
func (e *copyLeftRefusal) Unwrap() error { return e.said }

// Is: target is kind, for a door's errors.Is.
func (e *copyLeftRefusal) Is(target error) bool { return target == e.kind }

// moveWaits: the refusal of a move whose landing answered err, where
// the store refused it as a store it takes pages from waits for the
// next start (storage.ErrSequencePending), or as it
// moves an old copy left (storage.LeftCopyError: named, as it is one of
// the move's own files, which its mover sees); nil for any other.
func moveWaits(err error) error {
	c := (*storage.LeftCopyError)(nil)
	switch {
	case errors.Is(err, storage.ErrSequencePending):
		return ErrMoveWaitsForStart
	case errors.As(err, &c):
		at := msgMoveCopyAt.With(strings.TrimSuffix(c.Rel, ".md")).String()
		switch {
		case c.NotWhole:
			return &copyLeftRefusal{said: refusal.RefuseAs(refusal.RefusedConflict, msgMoveCopiesNotWhole, at), kind: ErrMoveCopiesNotWhole}
		case c.TakenBack:
			return &copyLeftRefusal{said: refusal.RefuseAs(refusal.RefusedConflict, msgMoveCopiesTakenBack, at), kind: ErrMoveCopiesTakenBack}
		}
		return &copyLeftRefusal{said: refusal.RefuseAs(refusal.RefusedConflict, msgMoveCopiesLeft, at), kind: ErrMoveCopiesLeft}
	}
	return nil
}

// moveSequence: the sequence a move of pairs (its files, from, to) is
// landed as where they lie in several stores, its parts said by across
// (nil: none, the move refused across stores): a move's, its pairs the
// files' rels. A part across doesn't say (movedAcross.says) is said
// nothing, which refuses the move whole, nothing written (LandSequence).
func (pg *Pages) moveSequence(pairs [][2]string, across *movedAcross) *store.Sequence {
	if across == nil {
		return nil
	}
	seq := &store.Sequence{Kind: store.SequenceMove, Say: func(p store.SequencePart) commitwords.Subject {
		if !across.says(p) {
			return ""
		}
		return across.movedPartSaid(p)
	}}
	for _, pr := range pairs {
		from, _ := pg.WikiRel(pr[0])
		to, _ := pg.WikiRel(pr[1])
		seq.Pairs = append(seq.Pairs, [2]string{filepath.ToSlash(from), filepath.ToSlash(to)})
	}
	return seq
}

// movedAcross: the words of a move's parts where its old names and its
// new lie in different stores (store.Sequence's Say): the part that
// takes the old files away (in oldKey's store) says lossMessage, the
// one that gains the new (in newKey's) gainMessage: each names a name of
// its own store alone. oldOK, newOK: the store keeps the name at all (a
// name in no store is never in one store with another, though its key
// "" is SQLite's one store's: historyAcrossRefused refuses it).
// On git a store is a space, so no commit in one space's history names
// a rel of another. SQLite keeps every space in its one store: a move
// between spaces lands as one commit in its own words, which name both,
// the store landing them with every space's name taken out (store's
// otherStoresNamed); what a reader is shown of it is the doors'
// (CommitSaid, partSaid, HideCommitNames).
type movedAcross struct {
	old                      string // the old name (a page's slug, a folder's)
	lossMessage, gainMessage commitwords.Subject
	oldKey, newKey           storage.StoreKey
	oldOK, newOK             bool
}

// movedAcross: the words of a move of old (a page's slug, or a folder's
// where folder) to new: PageMovedAway of old and PageMovedHere of new
// (a folder's: FolderMovedAway, FolderMovedHere), Zonewiki's words
// alone: the mover's summary and source stay in the landing's message,
// which a part never carries (store.Sequence's Say).
func (pg *Pages) movedAcross(folder bool, old, new string) *movedAcross {
	away, here := commitwords.PageMovedAway.Say(old), commitwords.PageMovedHere.Say(new)
	if folder {
		away, here = commitwords.FolderMovedAway.Say(old), commitwords.FolderMovedHere.Say(new)
	}
	return pg.movedAcrossSaid(old, new, away, here)
}

// movedAcrossSaid: the words of a move of old (a page's slug, a
// folder's) to new whose parts say away and here, its stores asked of
// the store (StoreOf: on SQLite both the one store "", a move between
// spaces one commit there: movedAcross).
func (pg *Pages) movedAcrossSaid(old, new string, away, here commitwords.Subject) *movedAcross {
	oldKey, _, oldOK := pg.StoreOf(old + "/.")
	newKey, _, newOK := pg.StoreOf(new + "/.")
	return &movedAcross{old: old, lossMessage: away, gainMessage: here, oldKey: oldKey, newKey: newKey, oldOK: oldOK, newOK: newOK}
}

// says: p is a part a's words are for: the one that only takes files
// away, in the old names' store, or the one that only gains, in the new
// names'; not a part in a third store, nor one that moves a file
// within its store.
func (a *movedAcross) says(p store.SequencePart) bool {
	if p.Moves || p.Puts == p.Removes {
		return false
	}
	return p.Removes && p.Key == a.oldKey || p.Puts && p.Key == a.newKey
}

// movedPartSaid: the message of the part p, one a says (says): the
// loss's or the gain's.
func (a *movedAcross) movedPartSaid(p store.SequencePart) commitwords.Subject {
	if p.Removes {
		return a.lossMessage
	}
	return a.gainMessage
}

// oldName: the old name a's move leaves (a page's slug, a folder's),
// as the mover's answer names it where an old copy stays (oldCopiesKept);
// "" for a nil a (a move in one store).
func (a *movedAcross) oldName() string {
	if a == nil {
		return ""
	}
	return a.old
}

// moveNotWritten: the failure of a move's landing with nothing moved,
// told by where its first page (by slug) goes; by none where it moved no
// page (a landing of an empty move that failed).
func moveNotWritten(moves map[string]string) error {
	said := msgMoveNotWrittenNoPage.With().String()
	if keys := slices.Sorted(maps.Keys(moves)); len(keys) > 0 {
		said = msgMoveNotWritten.With(moves[keys[0]]).String()
	}
	return pagefiles.WriteFailed(said, errors.New("see Zonewiki's log"))
}

// movesChained: a refusal where a page of the move goes where another of
// its pages is (a chain: a/b/b/x to a/b/x while a/b/x goes to a/x; a
// swap), as a page there already, as the checks of a move say of a new
// name taken (CheckTarget, checkFolderPages); nil otherwise. Never one
// page moved onto another.
func movesChained(pairs [][2]string, paths map[string]string) error {
	from := map[string]bool{}
	for _, pr := range pairs {
		from[pr[0]] = true
	}
	var taken []string
	for _, slug := range slices.Sorted(maps.Keys(paths)) {
		if from[paths[slug]] {
			taken = append(taken, slug)
		}
	}
	if len(taken) > 0 {
		return refusal.RefuseAs(refusal.RefusedExists, msgFolderMovePagesExist, strings.Join(taken, ", "))
	}
	return nil
}

// moveFiles: what a move writes of the pages (movedFiles): the moved
// pages that keep their text (kept: from, to), moved as they are, each
// with the stamp its file was read at (at, by path); the texts of the
// mover's landing (texts: the moved pages' new texts, their old files
// taken away, the re-pointed pages the mover writes beside where the
// pages went, MayFail); and the re-pointed pages of the other places
// (theirs), written after it; dests: every moved page's old file by its
// new one, each new one expected absent (its zero stamp), never at a
// stamp of at; plain: the
// links each moved page's text makes plain (rebaseLinks), by its slug,
// which the move's question lists (shared.MoveQuestion).
type moveFiles struct {
	plain         map[string][]string
	kept          [][2]string
	keptText      map[string]*string // a page moved as it is: its text as read, by its new file
	texts, theirs []pagefiles.FileWrite
	at            map[string]storage.Stamp
	dests         map[string]string
}

// over: the texts the files of m hold once the move is made, nil for one
// taken away (a moved page's old file), for the guide's pulls: a page
// moved as it is holds the text its read found (movedText), read once.
func (m moveFiles) over() map[string]*string {
	over := map[string]*string{}
	for _, k := range m.kept {
		over[k[0]], over[k[1]] = nil, m.keptText[k[1]]
	}
	for _, f := range slices.Concat(m.texts, m.theirs) {
		over[f.Path] = f.Text
	}
	return over
}

// written: the files a move writes of the pages, for othersFirst: those of
// the mover's landing (own) and of the other places (links).
func (m moveFiles) written() (own, links []string) {
	for _, k := range m.kept {
		own = append(own, k[0])
	}
	return append(own, pathsOf(m.texts)...), pathsOf(m.theirs)
}

// movedFiles: what a move writes of every page (moveFiles), each read
// once, before anything moves (movedText). A moved page that can't be
// read refuses the move (err): what it shows of uploads and links is not
// known. Another page that can't be read keeps its links (errs:
// linkErrors).
func (pg *Pages) movedFiles(user access.Asker, pairs [][2]string, moves, paths map[string]string, into func(place.Place) bool, to []place.Place, plan UploadPlan) (moveFiles, []error, error) {
	m := moveFiles{at: map[string]storage.Stamp{}, dests: map[string]string{}, keptText: map[string]*string{}, plain: map[string][]string{}}
	texts := map[string]pagefiles.FileWrite{} // a moved page's new text by its new file
	var repointed []pagefiles.FileWrite
	pages, errs := pg.relinkPages(into, slices.Sorted(maps.Keys(moves)))
	for _, p := range pages {
		f, at, ok, plain, err := pg.movedText(user, p, moves, paths, into, plan)
		_, moving := moves[p.Slug]
		if len(plain) > 0 {
			m.plain[p.Slug] = plain
		}
		switch {
		case err != nil && moving:
			return m, nil, err
		case err != nil:
			errs = append(errs, err)
		case moving:
			m.at[p.Path] = at
			if ok {
				texts[f.Path] = f
			} else {
				m.keptText[f.Path] = f.Text
			}
		case ok:
			m.at[p.Path] = at
			repointed = append(repointed, f)
		}
	}
	for _, pr := range pairs {
		m.dests[pr[1]] = pr[0]
		if _, read := m.at[pr[0]]; !read {
			return m, nil, &pagefiles.FileErr{Path: pr[0], Err: errPagesUnlisted}
		}
		if f, ok := texts[pr[1]]; ok {
			m.texts = append(m.texts, f, pagefiles.FileWrite{Path: pr[0]})
		} else {
			m.kept = append(m.kept, pr)
		}
	}
	var files []string
	for _, f := range repointed {
		files = append(files, f.Path)
	}
	mine, _ := pg.RepointedApart(user, to, nil, files)
	for _, f := range repointed {
		if slices.Contains(mine, f.Path) {
			m.texts = append(m.texts, f)
		} else {
			m.theirs = append(m.theirs, f)
		}
	}
	return m, errs, nil
}

// landMove: the mover's landing of m (MoveWithLinks), first done before
// it: m's moves and texts, each with its Expect, the copies of plan not
// there yet (Body; one there expected as it was found), the task files
// the mover writes beside the moved pages (moverTasks, under the task
// files' lock, their view held while placed). With seq, where its
// files lie in several stores, landed as that sequence (FileWrites'
// Sequence): a page kept as it is whose new name lies in another store
// than its old is written there with its text as read and taken away
// at its old name, expecting the stamp of that read (a move From
// another store is refused). mine: the files whose links it changed;
// failed: the MayFail texts that failed and the task files that
// couldn't be planned (their links left); old: the old copies it left
// (oldCopiesKept, naming oldAt, the move's old name), the move made.
func (pg *Pages) landMove(ph shared.PagesHeld, user access.Asker, m moveFiles, plan UploadPlan, to []place.Place, rewrite func(access.Owner, string) string, message commitwords.Subject, first func() error, seq *store.Sequence, oldAt string) (mine []string, failed, old, err error) {
	files, expect, there := pg.moveLands(m, plan, seq != nil)
	l := store.Landing{User: user.Name, Message: message, Expect: expect, Also: there}
	pg.TaskFiles.Lock()
	defer pg.TaskFiles.Unlock()
	tasks, taskErr := pg.moverTasks(user, to, rewrite)
	written, landed, err := pg.LandFiles(ph, user, files, shared.FileWrites{First: first, Asked: true, Tasks: tasks, Sequence: seq}, l)
	if tasks.Settle != nil {
		tasks.Settle(landed.D, err)
	}
	if old = oldCopiesKept(landed.Sequence, oldAt); old != nil && !errors.Is(err, storage.ErrNotCommitted) {
		oplog.Logf("a move by %s, made: %v", user.Name, err)
		err = nil
	}
	for _, f := range m.texts {
		if f.Text != nil && slices.Contains(written, f.Path) {
			mine = append(mine, f.Path)
		}
	}
	for _, w := range tasks.Writes {
		if p := filepath.Join(pg.WikiRoot(), filepath.FromSlash(w.Rel)); slices.Contains(written, p) {
			mine = append(mine, p)
		}
	}
	return mine, errors.Join(taskErr, landed.Failed), old, err
}

// moveLands: the files the mover's landing of m writes (landMove), and
// the uploads' copies there already it expects as found (there: their
// paths, copyLands): m's kept pages
// moved as they are, its moved pages with a new text moved with it (one
// write, so the store's history has the move: SQLite's knows no other),
// m's other texts, each expecting its read's stamp, and the copies of
// plan not there yet. Where across, it moves across stores, and a page's
// two stores differ, it is written at its new name (expected absent) and
// taken away at its old.
func (pg *Pages) moveLands(m moveFiles, plan UploadPlan, across bool) (files []shared.FileLand, expect []storage.Expect, there []string) {
	apart := func(from, to string) bool { return across && pg.storeOfFile(from) != pg.storeOfFile(to) }
	for _, k := range m.kept {
		if apart(k[0], k[1]) {
			files = append(files, shared.FileLand{Path: k[1], Text: m.keptText[k[1]]}, shared.FileLand{Path: k[0], At: m.at[k[0]]})
			continue
		}
		files = append(files, shared.FileLand{Path: k[1], From: k[0], FromAt: m.at[k[0]]})
	}
	gone := map[string]bool{} // the old files their moves take away
	for _, f := range m.texts {
		land := shared.FileLand{Path: f.Path, Text: f.Text, At: m.at[f.Path], MayFail: f.MayFail}
		if from, moved := m.dests[f.Path]; moved {
			land.At = storage.Stamp{} // a moved page's new file: expected absent
			if !apart(from, f.Path) {
				land.From, land.FromAt, gone[from] = from, m.at[from], true
			}
		} else if f.Text == nil && gone[f.Path] {
			continue
		}
		files = append(files, land)
	}
	copies, expect, there := pg.copyLands(plan)
	return append(files, copies...), expect, there
}

// copyLands: the files a landing writes for plan's copies of uploads
// (moveLands, AppendQuicknote), those not there yet, and the ones there
// already it expects as found: there, their paths, for the landing's Also,
// as one that a move cut off before left (the same bytes: UploadPlan)
// may be in no version yet.
func (pg *Pages) copyLands(plan UploadPlan) (files []shared.FileLand, expect []storage.Expect, there []string) {
	for _, c := range plan.Copies {
		path := filepath.Join(pg.WikiRoot(), filepath.FromSlash(c.Rel))
		if c.There {
			expect, there = append(expect, storage.Expect{Rel: c.Rel, At: c.at}), append(there, path)
			continue
		}
		files = append(files, shared.FileLand{Path: path, Body: pg.FileBody(c.Src), Size: c.size})
	}
	return files, expect, there
}

// storeOfFile: the store the file path lies in, as the store says
// (StoreOf); "" too where none can be told.
func (pg *Pages) storeOfFile(path string) storage.StoreKey {
	rel, _ := pg.WikiRel(path)
	key, _, _ := pg.StoreOf(filepath.ToSlash(rel))
	return key
}

// oldCopiesKept: what the move landed as s left at its old names, its
// new ones in place: a LinksLeft saying an old copy was kept at at, the
// move's old name (one that changed meanwhile, refused as such, one whose
// removal was taken back in part, or one not taken away as a write beside the new ones failed: Stopped; either
// for good, its intent kept for an admin, left to the mover to remove)
// or is taken away at the next start (Pending), or can't be told
// (Unknown: unnoted); nil where every old
// name is taken away, or the move wasn't landed as a sequence.
func oldCopiesKept(s store.SequenceLanded, at string) error {
	left, pending, unknown := len(s.Left) > 0 || s.Stopped, len(s.Pending) > 0, len(s.Unknown) > 0
	if !left && !pending && !unknown {
		return nil
	}
	err := fmt.Errorf("a move %s kept old copies: left in %q (stopped %t), pending in %q, unknown in %q", s.ID, s.Left, s.Stopped, s.Pending, s.Unknown)
	return &LinksLeft{err: err, oldLeft: left, oldNotWhole: s.Stopped, oldPending: pending, oldUnknown: unknown, oldAt: at}
}

// moverWritesTasks: owner's task files are the mover's to re-point in
// their landing: they see and write them (TaskFiles.Owners,
// MayWriteTasksAt), where the pages went (a place of to), as
// RepointedApart has a page beside them.
func (pg *Pages) moverWritesTasks(user access.Asker, owner access.Owner, to []place.Place) bool {
	p := pg.OwnerPlace(owner)
	return slices.Contains(to, p) && slices.Contains(pg.TaskFiles.Owners(user), owner) && pg.MayWriteTasksAt(user, p) == nil
}

// notTheirs: theirLinks' mine of a move or an append: the owners whose task
// files the mover's landing writes (moverWritesTasks), and those whose
// links stay, as into refuses their readers.
func (pg *Pages) notTheirs(user access.Asker, into func(place.Place) bool, to []place.Place) func(access.Owner) bool {
	return func(o access.Owner) bool { return !into(pg.TaskReaders(o)) || pg.moverWritesTasks(user, o, to) }
}

// moverTasks: the write of the tasks whose links rewrite changes, of
// the owners whose files the mover re-points in their landing
// (moverWritesTasks), read for it and planned for the landing
// (PlanLocked: those owners' files alone, so the landing writes no task
// file outside where the pages went, and only files whose tasks change
// are written); none where no task changes. Under the task files' lock.
// An error (a file of those owners' that can't be read) plans none: the
// move goes on, their links left (linkErrors).
func (pg *Pages) moverTasks(user access.Asker, to []place.Place, rewrite func(access.Owner, string) string) (taskfiles.TaskLanding, error) {
	var owners []access.Owner
	for _, o := range pg.TaskFiles.Owners(user) {
		if pg.moverWritesTasks(user, o, to) {
			owners = append(owners, o)
		}
	}
	if len(owners) == 0 {
		return taskfiles.TaskLanding{}, nil
	}
	return pg.TaskFiles.PlanLocked(user, owners, func(t *taskfiles.Task) bool { return rewriteTask(rewrite, t.Owner, t) })
}

// rewriteTask: the task t of owner's files with its title's and
// description's links as rewrite gives them; whether it changed it.
func rewriteTask(rewrite func(access.Owner, string) string, owner access.Owner, t *taskfiles.Task) bool {
	changes := false
	for _, field := range []*string{&t.Title, &t.Description} {
		if n := rewrite(owner, *field); *field != "" && n != *field {
			*field, changes = n, true
		}
	}
	return changes
}

// taskRewrite: what a move does to a task's text, given its files'
// owner: its links to the pages moved pointed at their new slugs, where
// every reader of those files sees where they went (into); else as it
// is.
func (pg *Pages) taskRewrite(user access.Asker, moves map[string]string, into func(place.Place) bool) func(access.Owner, string) string {
	return func(owner access.Owner, text string) string {
		readers := pg.TaskReaders(owner)
		if !into(readers) {
			return text
		}
		for _, o := range slices.Sorted(maps.Keys(moves)) {
			text = pg.rewriteLinksSeenBy(pg.SettingsUnder(user), text, o, moves[o], pg.taskLinksFrom(owner), "", readers, true)
		}
		return text
	}
}

// theirLinks: what a move or an append re-points outside the mover's
// landing (landTheirs): the pages (each read at at) and the task files
// of every owner but those mine names (whose files that landing writes,
// or that stay as they are, as not every reader of them sees where the
// links go: never listed, read or told of), the tasks' texts by rewrite.
// unasked: the parts of the wiki whose others' drafts couldn't be told
// (CommitOthersDrafts): no file in them is written.
type theirLinks struct {
	unasked []string
	pages   []pagefiles.FileWrite
	at      map[string]storage.Stamp
	mine    func(access.Owner) bool
	rewrite func(access.Owner, string) string
}

// theirPlace: what landTheirs lands in one place, and the rel of its first
// file ("": its store not told, nothing named).
type theirPlace struct {
	shared.TheirPlace
	rel string
}

// theirPlaces: the files of t by place (landTheirs), in the order they
// come, those of the parts unasked left out; unlisted: the owners a task
// folder of whom couldn't be listed, and why. Under the task files' lock.
func (pg *Pages) theirPlaces(t theirLinks) (order []place.Place, places map[place.Place]*theirPlace, unlisted map[access.Owner]error) {
	places = map[place.Place]*theirPlace{}
	in := func(p place.Place, path string) *theirPlace {
		if places[p] == nil {
			rel, _ := pg.WikiRel(path)
			order, places[p] = append(order, p), &theirPlace{rel: filepath.ToSlash(rel)}
		}
		return places[p]
	}
	unasked := func(path string) bool {
		part, _ := pg.PartOf(path)
		return slices.Contains(t.unasked, part)
	}
	for _, f := range t.pages {
		if !unasked(f.Path) {
			rel, _ := pg.WikiRel(f.Path)
			p, _ := pg.PlaceOfFile(filepath.ToSlash(rel))
			tp := in(p, f.Path)
			tp.Pages = append(tp.Pages, f)
		}
	}
	files, unlisted := pg.EveryTaskFile(func(o access.Owner) bool { return !t.mine(o) })
	for _, f := range files {
		if !unasked(f.Path) {
			tp := in(pg.OwnerPlace(f.Owner), f.Path)
			tp.Tasks = append(tp.Tasks, f)
		}
	}
	return order, places, unlisted
}

// landTheirs re-points the links of t, one landing a place (the place
// whose readers see the file: PlaceOfFile, OwnerPlace), as Zonewiki's
// (User "", Quiet), said by repointedSaid: it names only where the pages
// went (to: LinksInto), and that only where to lies in the place's own
// store: so no commit holds files of a place only some of its readers
// see, no reader learns from one of Zonewiki's that another place's pages
// linked too, and no commit names a rel of another store. Each place
// all or none: every file there expects the stamp it was read at, so a hand edit after the read
// refuses it, never overwritten. A task file there that can't be read
// keeps its links, as a page that couldn't be (the caller's linkErrors),
// and doesn't stop the others (PlanFilesLocked): never read as nothing
// to re-point, it is told. written: the files placed. err: a LinksLeft
// of the places whose landing failed, or one of whose task files
// couldn't be read or listed, that user sees (each logged; of one they don't,
// being told would say that a page or a task there linked), nil for
// none. left: whether any of that happened, in a place user sees or not
// (what a caller that must finish the job asks, never what it tells).
// Under the task files' lock.
func (pg *Pages) landTheirs(ph shared.PagesHeld, user access.Asker, t theirLinks, to string) (written []string, left bool, err error) {
	if err := pg.CheckHeld(ph, "landTheirs"); err != nil {
		return nil, true, err
	}
	pg.TaskFiles.Lock()
	defer pg.TaskFiles.Unlock()
	order, places, unlisted := pg.theirPlaces(t)
	left = len(t.unasked) > 0 || len(unlisted) > 0
	said := &LinksLeft{}
	var told []error // never of unasked: places user doesn't see
	for o, err := range unlisted {
		oplog.Logf("re-pointing links: %v", err)
		if pg.Sees(pg.OwnerPlace(o), user) {
			told, said.left = append(told, err), true
		}
	}
	for _, p := range order {
		// The place's words by the store of its first file, right for
		// every file it lands: LandPlace lands no sequence, so a place
		// whose files lie in two stores is refused whole
		// (ErrAcrossStores, nothing written), never landed in the
		// other store with words of the first's.
		message := repointedSaid(places[p].rel, to)
		w, unread, err := pg.LandPlace(ph, &places[p].TheirPlace, t.at, message, func(o access.Owner, task *taskfiles.Task) bool { return rewriteTask(t.rewrite, o, task) })
		written = append(written, w...)
		for _, e := range []error{unread, err} {
			if e == nil {
				continue
			}
			oplog.Logf("%s: %v", message, e)
			left = true
			if pg.Sees(p, user) {
				told = append(told, e)
				placed := pagefiles.WrittenAnyway(e) && !errors.Is(e, storage.ErrPutBack)
				said.uncommitted = said.uncommitted || placed
				said.left = said.left || !placed
			}
		}
	}
	if said.err = errors.Join(told...); said.err == nil {
		return written, left, nil
	}
	return written, left, said
}

// repointedSaid: the subject of Zonewiki's landing that re-points the
// links of the file rel to pages that went to to (a page's slug, a
// folder's with its "/"): LinksRepointed, which names to, where to lies
// in rel's space (place.StoreOf under the wiki's layout: who reads
// rel's history); else MovedLinksPointed, which names nothing: a commit
// that re-points names only rels of the space it lands in, and where
// either's space can't be told, nothing. A question of spaces, not of
// where bytes are kept: never the store's StoreOf, whose one SQLite
// store holds every space. (The move's own commit there is one for both
// spaces: movedAcross.)
func repointedSaid(rel, to string) commitwords.Subject {
	key, _, ok := place.StoreOf(rel)
	toKey, _, toOK := place.StoreOf(strings.TrimSuffix(to, "/") + "/.")
	if ok && toOK && key == toKey {
		return commitwords.LinksRepointed.Say(to)
	}
	return commitwords.MovedLinksPointed.Say()
}

// movedText: what a move (MoveWithLinks) writes of the page p, and the
// stamp of its read: its links to the pages moved re-based, where every
// reader of where it is now sees where they went (into; a guide the
// mover doesn't write keeps its own), and for a page that moves, its
// embeds as the move leaves them (Kinds.Rewrite: the tasks' lists kept,
// listsKept) and its links to the uploads it shows re-pointed for where
// it goes, at the copies it takes along (plan, TakenText); a moved page
// is read always (its stamp, which its move expects). ok false: it stays
// as it is. plain: the links its text makes plain (rebaseLinks).
func (pg *Pages) movedText(user access.Asker, p pagefiles.PageFile, moves, paths map[string]string, into func(place.Place) bool, plan UploadPlan) (_ pagefiles.FileWrite, _ storage.Stamp, _ bool, plain []string, _ error) {
	newSlug, path := p.Slug, p.Path
	n, moving := moves[p.Slug]
	if moving {
		newSlug, path = n, paths[n]
	}
	rebase := into(pg.PlaceOf(newSlug)) && (moving || !pg.GuideRefused(user, p.Slug))
	if !rebase && !moving {
		return pagefiles.FileWrite{}, storage.Stamp{}, false, nil, nil
	}
	content, at, err := pg.PageStore().Read(context.Background(), p.Slug)
	if err != nil {
		return pagefiles.FileWrite{}, at, false, nil, &pagefiles.FileErr{Path: p.Path, Err: err}
	}
	text := content
	if rebase {
		text, plain = pg.rebaseLinks(pg.SettingsUnder(user), content, p.Slug, newSlug, moves)
	}
	if moving {
		from, to := pg.PlaceOf(p.Slug), pg.PlaceOf(newSlug)
		text, err = TakenText(plan, p.Slug, newSlug, from, to, pg.SettingsUnder(user).WithinIn(to, uploadsPlace(from)), pg.Kinds.Rewrite(text, embeds.Move{Slug: p.Slug, NewSlug: newSlug, Moves: moves, Follows: rebase}))
		if err != nil {
			return pagefiles.FileWrite{}, at, false, nil, &pagefiles.FileErr{Path: p.Path, Err: err}
		}
	}
	return pagefiles.FileWrite{Path: path, Text: &text, MayFail: !moving}, at, text != content, plain, nil
}
