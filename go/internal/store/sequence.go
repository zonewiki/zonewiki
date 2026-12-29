// A change that reaches several of the wiki's stores, landed as a
// sequence (LandSequence): one landing per store and round, cut so that
// a stop between two of them never loses anything (gains before losses),
// each with its own words and a trailer naming the sequence; a landing in
// one store landed as LandWrites lands it.

package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// The kinds of a Sequence: a move of pages, folders, lists or spaces
// (SequenceMove) and of tasks between owners (SequenceTasks), whose parts
// are marked Zone-Move; a tag's rename (SequenceTag), marked Zone-Step; and an
// undo of changes in several stores (SequenceUndo), in 0.10's records alone
// (DropSequences).
const (
	SequenceMove  = "move"
	SequenceTasks = "tasks"
	SequenceTag   = "tag"
	SequenceUndo  = "undo" // LandSequence lands none
)

// Sequence: how a landing across stores is said, part by part.
// For the wiki's layers alone: a door that cut one itself would land a
// change in part.
type Sequence struct {
	Kind string // one of the kinds above; another refuses the landing
	// Say: the words of part p, Zonewiki's own on one line, of p.Key's
	// files alone: no summary, no source, no other store's name or rel
	// (the landing's message says the whole change: LandSequence keeps
	// only its assistant mark). Not called for a landing in one store,
	// which keeps the landing's message.
	Say func(p SequencePart) commitwords.Subject
	// Tasks: the ids of the tasks a part changes, of its writes' rels,
	// named in its trailers (history.TaskTrailers); nil: none.
	Tasks func(rels []string) []string
	// Pairs: a move's old and new rels (the pairing: pairSequence); nil for
	// any other.
	Pairs [][2]string
}

// SequencePart: a part of a sequence, as Say is told it: its store, its
// round, and what its writes do (any of the three).
type SequencePart struct {
	Key storage.StoreKey
	// Round: 0 for the first; a part of a later one lands after every
	// write of the rounds before, in every store (a task landing's
	// losses after its gains: sequenceRounds).
	Round   int
	Puts    bool // a write puts a text or bytes: a new file or a rewrite
	Removes bool // a write takes a file away
	Moves   bool // a write moves a file within the store (From)
}

// Loses: p takes a file away (Removes). It may put too, where no other
// store puts in its round (joinRemovals), and no part of a later round
// that puts lands after one that loses. A rewrite is
// no loss, in whatever round: a task landing's rewrite that drops a
// task lands in a round after the one its new file gains it in, so a
// stop between them leaves it in two files, never in none.
func (p SequencePart) Loses() bool { return p.Removes }

// LeftWhy: why a sequence stopped before its last part (SequenceLanded.Why).
type LeftWhy string

// The reasons of a LeftWhy; "" where the sequence didn't stop.
const (
	// LeftUncommitted: the part before isn't committed: its files are in
	// place, in no version.
	LeftUncommitted LeftWhy = "uncommitted"
	// LeftNewChanged: a file put by a part before isn't as that put it, or
	// can't be read.
	LeftNewChanged LeftWhy = "new changed"
	// LeftOldChanged: a file the first part of Left was to take away or
	// write over isn't as it was read (storage.ErrChanged), or was put back
	// before its commit (storage.ErrPutBack).
	LeftOldChanged LeftWhy = "old changed"
	// LeftFailed: a write failed: a MayFail one of the part before, or the
	// first part of Left, which didn't land or was taken back in part.
	LeftFailed LeftWhy = "failed"
)

// SequenceLanded: what LandSequence did: the sequence's id ("" where it
// landed as one) and each part's storage.Landed in the order landed, one
// that failed last. Stopped: it stopped for good with some of its files in
// place and a part not landed: what it moves is in both places. Left: the
// stores of the parts not landed (the first of them may be so in part, where
// its taking back failed), each once, in their order, and Why. Stopped is
// false where every part is in place, the last without a version too
// (storage.ErrNotCommitted, as one store answers it), and where nothing is.
type SequenceLanded struct {
	ID      string
	Parts   []storage.Landed
	Stopped bool
	Left    []storage.StoreKey
	Why     LeftWhy
}

// Merged: the parts' Landed as one: the first part's Version and
// Parent, every part's Changed and Written (each rel once, where it
// first came), Failed and At (a rel's last stamp), Tells where any
// tells; a single part's as it is.
func (s SequenceLanded) Merged() storage.Landed {
	switch len(s.Parts) {
	case 0:
		return storage.Landed{}
	case 1:
		return s.Parts[0]
	}
	m := storage.Landed{Version: s.Parts[0].Version, Parent: s.Parts[0].Parent, At: map[string]storage.Stamp{}}
	for _, d := range s.Parts {
		m.Changed = appendNew(m.Changed, d.Changed)
		m.Written = appendNew(m.Written, d.Written)
		m.Failed = append(m.Failed, d.Failed...)
		m.Tells = m.Tells || d.Tells
		maps.Copy(m.At, d.At)
	}
	return m
}

// appendNew: to with each of rels it doesn't hold yet added.
func appendNew(to, rels []string) []string {
	for _, rel := range rels {
		if !slices.Contains(to, rel) {
			to = append(to, rel)
		}
	}
	return to
}

// LandSequence: l landed, where its rels lie in one store, as LandWrites lands it, l as handed, seq unasked; where
// they lie in several, cut into parts (cutSequence), each landed by
// LandWrites in its order with seq.Say's words, l's assistant mark
// (history.PartMark: never its summary or source, which say the whole
// change) and the trailers Zone-Move or Zone-Step: <id> (a new id, 16
// hex digits naming nothing) and its tasks' (seq.Tasks), before its
// co-writers'. Refused before anything is written: an unknown kind, no
// Say or a part it says nothing for or more than a line, a draft, what cutSequence refuses, a landing the wiki
// has no room for (CheckRoom of all its parts, unless it AsksNoRoom),
// a part whose message doesn't read back as marked with the id
// (CommitMarkOfMessage: another mark in Say's words, the mark after a
// cut line), a part whose co-writers can't be named (coWriterLines), and what
// partChecked refuses. When a later part lands, and what a stop answers:
// landParts. Nothing of it is kept on disk: a kill between two parts leaves
// the original beside the new copy, and no start goes on with it. While it
// runs, the stores it touches are known (sequenceLanding), noted before
// anything is asked, so no space of theirs is deleted meanwhile, nor closed,
// but where Close asked (SequenceRunning) before this was noted and closes the
// space after: what it puts is then committed in the closed space, and Reopen
// shows it.
// One held back by an open space's
// deletion is refused before all that (spaceWaits: across stores, naming
// its key at any stage), and one with a file in a store that isn't there,
// closed or not made yet, when it is cut (storeFor), no part landed.
func (st *Store) LandSequence(ctx context.Context, l Landing, seq Sequence) (SequenceLanded, error) {
	s, across := SequenceLanded{}, st.acrossStores(l)
	if across {
		s.ID = newSequenceID()
		defer st.sequenceLanding(s.ID, st.sequenceStores(l))()
	}
	if err := st.spaceWaits(l); err != nil {
		return SequenceLanded{}, err
	}
	if !across {
		d, err := st.LandWrites(ctx, l)
		return SequenceLanded{Parts: []storage.Landed{d}}, err
	}
	key, err := sequenceTrailerKey(seq.Kind)
	switch {
	case err != nil:
		return SequenceLanded{}, err
	case seq.Say == nil:
		return SequenceLanded{}, errors.New("a sequence with no words for its parts: refused, nothing written")
	case l.Draft:
		return SequenceLanded{}, errors.New("a draft across stores: refused, nothing written")
	}
	parts, err := st.cutSequence(l)
	if err != nil {
		return SequenceLanded{}, err
	}
	if err := sayParts(seq, key, s.ID, l.Message, parts); err != nil {
		return SequenceLanded{}, err
	}
	if err := st.sequenceAsked(l, parts); err != nil {
		return SequenceLanded{}, awayRefused(err)
	}
	pages, err := st.openPagesNow()
	if err != nil {
		return SequenceLanded{}, err
	}
	for i := range parts {
		if err := st.partChecked(ctx, pages, &parts[i]); err != nil {
			return SequenceLanded{}, err
		}
	}
	move := MovePairing{ID: s.ID, At: st.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00"), User: l.User, Pairs: seq.Pairs}
	if err := st.landStep(StepIntent, parts[0].l); err != nil {
		return s, err
	}
	return s, st.landParts(ctx, &s, move, parts)
}

// sayParts: each part's message: seq.Say's words (one line), the
// assistant's mark of message, the whole landing's (history.PartMark),
// and the trailers key: id and its tasks' (seq.Tasks). Refused,
// nothing written: words that are empty or more than a line, or a
// message git wouldn't read back as marked id.
func sayParts(seq Sequence, key, id string, message commitwords.Subject, parts []seqPart) error {
	mark := history.PartMark(message)
	for i := range parts {
		say := seq.Say(parts[i].SequencePart)
		switch {
		case strings.TrimSpace(string(say)) == "":
			return fmt.Errorf("a sequence's part in the store %q without a message: refused, nothing written", parts[i].Key)
		case strings.ContainsAny(string(say), "\r\n"):
			return fmt.Errorf("a sequence's part in the store %q said in more than a line: refused, nothing written", parts[i].Key)
		}
		lines := []string{key + ": " + id}
		if seq.Tasks != nil {
			lines = append(lines, history.TaskTrailers(seq.Tasks(partRels(parts[i].l.Writes)))...)
		}
		parts[i].l.Message = history.WithTrailers(say+mark, lines)
		m := history.CommitMarkOfMessage(string(parts[i].l.Message))
		if read := map[string]string{history.MoveTrailerKey: m.Move, history.StepTrailerKey: m.Step}[key]; read != id {
			return fmt.Errorf("a sequence's part in the store %q whose message git wouldn't read as marked %s: refused, nothing written", parts[i].Key, id)
		}
	}
	return nil
}

// landParts: parts landed in their order into s: each after the first only
// where every part before it is committed whole (committed) and every file
// they put is still as they put it (asPut). Else the sequence stops there
// for good (stop): what it was to take away stays. Where part 1 places
// nothing it has failed whole, answered as
// LandWrites says it. The last part in place without a version
// (storage.ErrNotCommitted) is in place all the same: the answer is that
// error, as one store's. After each part the step StepPart, where a test
// stops it as a kill would. After the last its pairing (move) is written; a
// move whose pairing fails is made all the same, logged.
func (st *Store) landParts(ctx context.Context, s *SequenceLanded, move MovePairing, parts []seqPart) error {
	put := map[string]storage.Stamp{} // each file the parts before put, as the last put left it
	for i, p := range parts {
		d, placed, err := st.landNext(ctx, s, parts, i, put)
		if !placed {
			return err
		}
		last := i == len(parts)-1
		if !last {
			if why, err := st.committed(p, d, err); err != nil {
				return s.stop(parts[i+1:], why, err)
			}
		}
		if serr := st.landStep(StepPart, p.l); serr != nil {
			return serr
		}
		if last {
			if perr := st.pairSequence(move, parts, s.Parts); perr != nil {
				oplog.Logf("a move %s landed, its pairing isn't written, so Changes won't say where it went: %v", s.ID, perr)
			}
			return err
		}
		putBy(put, p.l.Writes, d.At)
	}
	return nil
}

// landNext: parts[i] landed into s, a later one only where put is as put
// (asPut): what its landing answered, true where it is in place (inPlace);
// else the sequence stopped or, where part 1 placed nothing, failed whole,
// and the error is landParts' answer.
func (st *Store) landNext(ctx context.Context, s *SequenceLanded, parts []seqPart, i int, put map[string]storage.Stamp) (storage.Landed, bool, error) {
	if i > 0 {
		if err := st.asPut(ctx, put); err != nil {
			return storage.Landed{}, false, s.stop(parts[i:], LeftNewChanged, err)
		}
	}
	d, err := st.landPart(ctx, i, parts[i], put)
	s.Parts = append(s.Parts, d)
	switch {
	case inPlace(err):
		return d, true, err
	case i > 0:
		return d, false, s.stop(parts[i:], notLanded(err), laterRefused(err))
	case len(d.Written) > 0: // a part of its new files lies there, as of one store's landing
		_ = s.stop(parts, notLanded(err), err)
	}
	return d, false, pagefiles.StoreAway(err)
}

// landPart: p, part i, landed, each file of put that it writes over or
// moves expected as put: a change after asPut looked refuses it, under the
// store's lock.
func (st *Store) landPart(ctx context.Context, i int, p seqPart, put map[string]storage.Stamp) (storage.Landed, error) {
	if i > 0 {
		if err := st.landStep(StepLand, p.l); err != nil {
			return storage.Landed{}, err
		}
	}
	l := p.l
	l.Expect = slices.Clone(l.Expect)
	for _, rel := range slices.Sorted(maps.Keys(put)) {
		if slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == rel || w.From == rel }) {
			l.Expect = append(l.Expect, storage.Expect{Rel: rel, At: put[rel]})
		}
	}
	return st.landWrites(ctx, l)
}

// putBy: put with what ws, landed, left: each file they put or moved at its
// stamp in at, none of those they took away. One at has no stamp of keeps
// the zero one, which asPut never takes for in place.
func putBy(put map[string]storage.Stamp, ws []storage.Write, at map[string]storage.Stamp) {
	for _, w := range ws {
		delete(put, w.From)
		if w.Removes() {
			delete(put, w.Rel)
			continue
		}
		put[w.Rel] = at[w.Rel]
	}
}

// asPut: nil where every file of put can be read and has the stamp its
// landing gave it; else an error, a storage.ErrChanged where one was
// changed or is gone.
func (st *Store) asPut(ctx context.Context, put map[string]storage.Stamp) error {
	pages, err := st.openPagesNow()
	if err != nil {
		return err
	}
	for _, rel := range slices.Sorted(maps.Keys(put)) {
		now, err := sequenceStamp(ctx, pages, rel)
		switch {
		case err != nil:
			return fmt.Errorf("a sequence's %q, put by a part before, can't be read: %w", rel, err)
		case now.IsZero() || now != put[rel]:
			return fmt.Errorf("a sequence's %q, put by a part before: %w", rel, storage.ErrChanged)
		}
	}
	return nil
}

// committed: nil where p, landed as d with err and in place (inPlace),
// is in a version whole: no error, no MayFail write that failed, and each
// file it put that the version didn't change (the same bytes) one git
// doesn't ignore, asked now: a .gitignore made since the first look
// (ignoredRefused) leaves a file out of its commit without an error. Else
// why the sequence stops, and the error it is answered with.
func (st *Store) committed(p seqPart, d storage.Landed, err error) (LeftWhy, error) {
	switch {
	case err != nil:
		return LeftUncommitted, err
	case len(d.Failed) > 0:
		return LeftFailed, fmt.Errorf("a sequence's part in the store %q landed without %v", p.Key, d.Failed)
	}
	same := slices.DeleteFunc(putRels(p.l.Writes), func(rel string) bool { return slices.Contains(d.Changed, rel) })
	if ignored, err := st.ignoredOf(p.Key, same); err != nil || len(ignored) > 0 {
		return LeftUncommitted, fmt.Errorf("a sequence's part in the store %q: %w: git ignores %q (%v)", p.Key, storage.ErrNotCommitted, ignored, err)
	}
	return "", nil
}

// stop: the sequence s stopped before left, its parts not landed, for
// good: noted in s (Stopped, Left, Why). Its answer: made
// in part (pagefiles.MadeInPart), err why.
func (s *SequenceLanded) stop(left []seqPart, why LeftWhy, err error) error {
	s.Stopped, s.Why = true, why
	for _, p := range left {
		if !slices.Contains(s.Left, p.Key) {
			s.Left = append(s.Left, p.Key)
		}
	}
	oplog.Logf("a sequence %s stopped, its parts in the stores %q not landed (%s): %v", s.ID, s.Left, why, err)
	return pagefiles.MadeInPart("a change across stores made in part: it stopped before its end", err)
}

// inPlace: whether a part whose landing answered err has all its files in
// place, in a version or without one (storage.ErrNotCommitted, ErrUnsure among
// them); not where it was refused, failed, or was taken back in part
// (storage.ErrTakeBack) or put back by another's git before its commit
// (storage.ErrPutBack), each an ErrNotCommitted too.
func inPlace(err error) bool {
	return err == nil || errors.Is(err, storage.ErrNotCommitted) && !errors.Is(err, storage.ErrTakeBack) && !errors.Is(err, storage.ErrPutBack)
}

// notLanded: why a part that answered err, and isn't in place, stopped its
// sequence.
func notLanded(err error) LeftWhy {
	if errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrPutBack) {
		return LeftOldChanged
	}
	return LeftFailed
}

// laterRefused: err, a later part's, where that was taken back in part
// (storage.ErrTakeBack) or put back (storage.ErrPutBack), as one refused as
// changed (storage.ErrChanged), what failed only as text: no caller may take
// the sequence for uncommitted or for taken back itself. Any other err as it is.
func laterRefused(err error) error {
	if errors.Is(err, storage.ErrTakeBack) || errors.Is(err, storage.ErrPutBack) {
		return fmt.Errorf("%w: %v", storage.ErrChanged, err)
	}
	return err
}

// sequenceAsked: nil where every part of l may land as far as can be
// asked before the first does: room for all of l's adds (CheckRoom,
// unless it AsksNoRoom), each part's co-writers named (coWriterLines),
// each part's message, with those co-writers' lines, naming no rel of
// another store than the part's where the wiki refuses that
// (otherStoresRefused; elsewhere LandWrites replaces such a name as it
// lands), so a later part's refusal lands no part before it.
func (st *Store) sequenceAsked(l Landing, parts []seqPart) error {
	if !l.AsksNoRoom {
		if err := st.CheckRoom(addedBytes(l)); err != nil {
			return err
		}
	}
	for _, p := range parts {
		lines, err := st.coWriterLines(p.l)
		if err != nil {
			return err
		}
		if err := st.otherStoresRefused(history.WithTrailers(p.l.Message, lines), p.Key); err != nil {
			return err
		}
	}
	return nil
}

// acrossStores: l's rels (its Writes', Expects', Paths' and Also's) lie
// in more than one store; false for anything LandWrites answers for
// itself (files on disk alone, a path outside the wiki, a rel in no
// store).
func (st *Store) acrossStores(l Landing) bool {
	if !l.places() {
		return false
	}
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return false
	}
	_, err = st.storeFor(storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also})
	return errors.Is(err, storage.ErrAcrossStores)
}

// sequenceTrailerKey: the trailer key of kind's parts; an error for a
// kind LandSequence lands none of.
func sequenceTrailerKey(kind string) (string, error) {
	switch kind {
	case SequenceMove, SequenceTasks:
		return history.MoveTrailerKey, nil
	case SequenceTag:
		return history.StepTrailerKey, nil
	}
	return "", fmt.Errorf("a sequence of the kind %q: refused, nothing written", kind)
}

// newSequenceID: 16 hex digits from crypto/rand.
func newSequenceID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// seqPart: one landing of a sequence, and what Say is told of it.
type seqPart struct {
	SequencePart
	l Landing
}

// cutSequence: l cut into its parts, in the order they land, by the
// store of each rel (storeFor). The Writes are cut into rounds
// (sequenceRounds), and each round into parts (roundParts): per store,
// one of its writes, its removals in one of their own only where another
// store puts in that round, each in their
// order, Durable flags kept, and one set at the end of each part but the
// last, whose files are so on disk before the next lands, whatever ZONE_SYNC
// says (and at the last's in a round that ends at a barrier). An
// Expect goes to the first part of its store naming its rel (as a
// write's Rel or From), else to its store's first; Paths and Also to
// their store's first part. User, Quiet, AsksNoRoom and Placing go to
// every part (each part places under storage's contract: Placing is
// never held across two). Refused, nothing written: a write moved From
// another store (ErrAcrossStores: the caller hands its text), what
// roundParts refuses, a removal in an earlier round than a put, an Expect, Path
// or Also of a store with no write.
func (st *Store) cutSequence(l Landing) ([]seqPart, error) {
	keys, err := st.writeKeys(l.Writes)
	if err != nil {
		return nil, err
	}
	var parts []seqPart
	for r, round := range sequenceRounds(l.Writes, keys) {
		rp, err := roundParts(l, keys, r, round)
		if err != nil {
			return nil, err
		}
		parts = append(parts, rp...)
	}
	if loss := slices.IndexFunc(parts, func(p seqPart) bool { return p.Loses() }); loss >= 0 &&
		slices.ContainsFunc(parts, func(p seqPart) bool { return p.Puts && p.Round > parts[loss].Round }) {
		return nil, fmt.Errorf("a sequence whose removal in the store %q would land before a later round's gains: refused, nothing written", parts[loss].Key)
	}
	for _, p := range parts[:max(len(parts)-1, 0)] {
		p.endAtBarrier()
	}
	for _, e := range l.Expect {
		p, err := st.partOf(parts, e.Rel, e.Rel)
		if err != nil {
			return nil, err
		}
		p.l.Expect = append(p.l.Expect, e)
	}
	for _, path := range l.Paths {
		p, err := st.pathPart(parts, l.Message, path)
		if err != nil {
			return nil, err
		}
		p.l.Paths = append(p.l.Paths, path)
	}
	for _, path := range l.Also {
		p, err := st.pathPart(parts, l.Message, path)
		if err != nil {
			return nil, err
		}
		p.l.Also = append(p.l.Also, path)
	}
	return parts, nil
}

// keyOf: the store rel lies in (storeFor of rel alone).
func (st *Store) keyOf(rel string) (storage.StoreKey, error) {
	key, err := st.storeFor(storage.Landing{Also: []string{rel}})
	return key, awayRefused(awayNow(err))
}

// writeKeys: the store of each of ws; refused, the wiki's refusal
// across stores (ErrAcrossStores), where one moves From another store.
func (st *Store) writeKeys(ws []storage.Write) ([]storage.StoreKey, error) {
	keys := make([]storage.StoreKey, len(ws))
	for i, w := range ws {
		k, err := st.keyOf(w.Rel)
		if err != nil {
			return nil, err
		}
		if w.From != "" {
			from, err := st.keyOf(w.From)
			if err != nil {
				return nil, err
			}
			if from != k {
				return nil, pagefiles.AcrossStores(fmt.Errorf("%q moved from %q of the store %q: %w", w.Rel, w.From, from, storage.ErrAcrossStores))
			}
		}
		keys[i] = k
	}
	return keys, nil
}

// pathPart: the part of path's store (partOf, naming no rel), path one
// of a Landing with message.
func (st *Store) pathPart(parts []seqPart, message commitwords.Subject, path string) (*seqPart, error) {
	rels, err := st.pathRels(message, []string{path})
	if err != nil {
		return nil, err
	}
	return st.partOf(parts, rels[0], "")
}

// partOf: the first of parts in the store of of that writes rel (as a
// write's Rel or From), else the first of that store; an error where
// the store has none.
func (st *Store) partOf(parts []seqPart, of, rel string) (*seqPart, error) {
	key, err := st.keyOf(of)
	if err != nil {
		return nil, err
	}
	names := func(w storage.Write) bool { return rel != "" && (w.Rel == rel || w.From == rel) }
	var p *seqPart
	for i := range parts {
		switch {
		case parts[i].Key != key:
		case slices.ContainsFunc(parts[i].l.Writes, names):
			return &parts[i], nil
		case p == nil:
			p = &parts[i]
		}
	}
	if p == nil {
		return nil, fmt.Errorf("%q is of the store %q, which the sequence writes nothing in: refused, nothing written", of, key)
	}
	return p, nil
}

// sequenceRounds: ws, each of the store keys[i], cut into rounds, as
// [from, to) of ws: at every barrier (storage.Write.Durable: the writes
// up to it on disk before any after it is placed), but that a run of
// segments all of one store stays one round, whose part keeps the
// barriers within it. So every write of a round is in place, in every
// store, before a write of the next is placed: a task landing's gains
// in all stores before its losses in any.
func sequenceRounds(ws []storage.Write, keys []storage.StoreKey) [][2]int {
	oneStore := func(r [2]int) bool {
		return !slices.ContainsFunc(keys[r[0]:r[1]], func(k storage.StoreKey) bool { return k != keys[r[0]] })
	}
	var rounds [][2]int
	from := 0
	for i, w := range ws {
		if !w.Durable && i < len(ws)-1 {
			continue
		}
		seg := [2]int{from, i + 1}
		from = i + 1
		if n := len(rounds); n > 0 && oneStore(rounds[n-1]) && oneStore(seg) && keys[rounds[n-1][0]] == keys[seg[0]] {
			rounds[n-1][1] = seg[1]
			continue
		}
		rounds = append(rounds, seg)
	}
	return rounds
}

// roundParts: the parts of round r, l.Writes[round[0]:round[1]]: per
// store, its removals in a part of their own and its other writes (puts,
// moves) in another, each in their order, but the two as one where no other
// store puts in the round (joinRemovals); those that put first, in the
// order of their first write, then those that only move, then those
// that remove. So no removal lands before another store's put of the round.
// Of a round that ends at a
// barrier each part does (endAtBarrier). Refused: a rel removed
// and then put again in one store's round (the cut would swap them).
func roundParts(l Landing, keys []storage.StoreKey, r int, round [2]int) ([]seqPart, error) {
	var parts []seqPart
	for i := round[0]; i < round[1]; i++ {
		w := l.Writes[i]
		at := slices.IndexFunc(parts, func(p seqPart) bool { return p.Key == keys[i] && p.Removes == w.Removes() })
		if at < 0 {
			at = len(parts)
			parts = append(parts, seqPart{SequencePart: SequencePart{Key: keys[i], Round: r}, l: Landing{User: l.User, Quiet: l.Quiet, AsksNoRoom: l.AsksNoRoom, Keep: l.Keep, Placing: l.Placing}})
		}
		if !w.Removes() && slices.ContainsFunc(parts, func(p seqPart) bool {
			return p.Key == keys[i] && p.Removes && slices.ContainsFunc(p.l.Writes, func(x storage.Write) bool { return x.Rel == w.Rel || x.Rel == w.From })
		}) {
			return nil, fmt.Errorf("%q removed and then written again in one round of a sequence: refused, nothing written", w.Rel)
		}
		p := &parts[at]
		p.l.Writes = append(p.l.Writes, w)
		p.Puts, p.Removes, p.Moves = p.Puts || w.Puts(), p.Removes || w.Removes(), p.Moves || w.From != ""
	}
	parts = joinRemovals(parts)
	if l.Writes[round[1]-1].Durable {
		for _, p := range parts {
			p.endAtBarrier()
		}
	}
	slices.SortStableFunc(parts, func(a, b seqPart) int { return a.rank() - b.rank() })
	return parts, nil
}

// joinRemovals: parts, one round's, with each store's removals put at the
// end of its other writes' part, where no other store puts in the round: a
// list's entry, its task files and their uploads go in one commit, all or
// none.
func joinRemovals(parts []seqPart) []seqPart {
	var out []seqPart
	for _, p := range parts {
		at := slices.IndexFunc(out, func(o seqPart) bool { return o.Key == p.Key })
		if at < 0 || slices.ContainsFunc(parts, func(o seqPart) bool { return o.Key != p.Key && o.Puts }) {
			out = append(out, p)
			continue
		}
		others, removals := out[at], p
		if others.Removes {
			others, removals = p, others
		}
		others.l.Writes, others.Removes = append(others.l.Writes, removals.l.Writes...), true
		out[at] = others
	}
	return out
}

// rank: p's place among its round's parts (roundParts): those that put
// before those that only move, then one that puts or moves and removes, those
// that only remove last.
func (p seqPart) rank() int {
	switch {
	case p.Removes && !p.Puts && !p.Moves:
		return 3
	case p.Removes:
		return 2
	case p.Puts:
		return 0
	}
	return 1
}

// endAtBarrier: p's last write a barrier (storage.Write.Durable): all p
// writes is on disk before the part after it lands, whatever ZONE_SYNC
// says.
func (p seqPart) endAtBarrier() { p.l.Writes[len(p.l.Writes)-1].Durable = true }

// putRels: the rels ws put or move a file to, each once.
func putRels(ws []storage.Write) []string {
	return partRels(slices.DeleteFunc(slices.Clone(ws), storage.Write.Removes))
}

// partRels: the rels ws write, each once, in their order.
func partRels(ws []storage.Write) []string {
	var rels []string
	for _, w := range ws {
		if !slices.Contains(rels, w.Rel) {
			rels = append(rels, w.Rel)
		}
	}
	return rels
}
